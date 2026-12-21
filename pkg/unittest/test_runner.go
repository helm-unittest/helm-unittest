package unittest

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/helm-unittest/helm-unittest/internal/common"
	"github.com/helm-unittest/helm-unittest/pkg/unittest/coverage"
	"github.com/helm-unittest/helm-unittest/pkg/unittest/formatter"
	"github.com/helm-unittest/helm-unittest/pkg/unittest/printer"
	"github.com/helm-unittest/helm-unittest/pkg/unittest/results"
	"github.com/helm-unittest/helm-unittest/pkg/unittest/snapshot"
	log "github.com/sirupsen/logrus"

	chartcommon "helm.sh/helm/v4/pkg/chart/common"
	chartcommonutil "helm.sh/helm/v4/pkg/chart/common/util"
	v2chart "helm.sh/helm/v4/pkg/chart/v2"
	v2loader "helm.sh/helm/v4/pkg/chart/v2/loader"
)

const LOG_TEST_RUNNER = "test-runner"

// Granularity of parallel execution, see TestRunner.ParallelLevel.
const (
	// ParallelLevelSuite runs test suites concurrently.
	ParallelLevelSuite = "suite"
	// ParallelLevelTest runs the test cases of all suites concurrently in one pool.
	ParallelLevelTest = "test"
)

// testUnitCounting stores counting numbers of test unit status
type testUnitCounting struct {
	passed  uint
	failed  uint
	errored uint
	skipped uint
}

// sprint returns string of counting result
func (counting testUnitCounting) sprint(printer *printer.Printer) string {
	var failedLabel string
	if counting.failed > 0 {
		failedLabel = printer.Danger("%d failed, ", counting.failed)
	}
	var erroredLabel string
	if counting.errored > 0 {
		erroredLabel = fmt.Sprintf("%d errored, ", counting.errored)
	}
	result := failedLabel + erroredLabel
	if counting.skipped > 0 {
		result += fmt.Sprintf(
			"%d passed, %d skipped, %d total",
			counting.passed,
			counting.skipped,
			counting.passed+counting.failed+counting.skipped,
		)
	} else {
		result += fmt.Sprintf(
			"%d passed, %d total",
			counting.passed,
			counting.passed+counting.failed,
		)
	}
	return result
}

// testUnitCountingWithSnapshotFailed store testUnitCounting with snapshotFailed field
type testUnitCountingWithSnapshotFailed struct {
	testUnitCounting
	snapshotFailed uint
}

// totalSnapshotCounting store testUnitCounting with snapshotFailed field
type totalSnapshotCounting struct {
	testUnitCounting
	created  uint
	vanished uint
}

// TestRunner stores basic settings and testing status for running all tests
type TestRunner struct {
	Printer              *printer.Printer
	Formatter            formatter.Formatter
	UpdateSnapshot       bool
	WithSubChart         bool
	Strict               bool
	Failfast             bool
	SkipSchemaValidation bool
	Coverage             bool
	CoverageFile         string
	CoverageFormat       string
	Parallel             bool
	MaxWorkers           int
	ParallelLevel        string
	TestFiles            []string
	ChartTestsPath       string
	ValuesFiles          []string
	OutputFile           string
	RenderPath           string
	suiteCounting        testUnitCountingWithSnapshotFailed
	testCounting         testUnitCounting
	chartCounting        testUnitCounting
	snapshotCounting     totalSnapshotCounting
	testResults          []*results.TestSuiteResult
	coverageReports      []coverage.Coverage
	// suiteStartHook is called at the start of running each suite. It is nil in
	// normal operation and exists only so tests can observe suite scheduling
	// concurrency.
	suiteStartHook func()
	// caseStartHook is passed to every suite at test level; see TestSuite.caseStartHook.
	caseStartHook func(suiteName string)
}

// RunV4 test suites in chart in ChartPaths.
func (tr *TestRunner) RunV4(ChartPaths []string) bool {
	allPassed := true
	start := time.Now()
	for _, chartPath := range ChartPaths {
		chart, err := v2loader.Load(chartPath)
		if err != nil {
			tr.printErroredChartHeader(err)
			tr.countChart(false, err)
			allPassed = false
			if tr.Failfast {
				break
			}
			continue
		}
		chartRoute := chart.Name()
		testSuites, err := tr.getV4TestSuites(chartPath, chartRoute, chart)
		if err != nil {
			tr.printErroredChartHeader(err)
			tr.countChart(false, err)
			allPassed = false
			if tr.Failfast {
				break
			}
			continue
		}

		tr.printChartHeader(chart.Name(), chartPath)

		var tracker *coverage.Tracker
		if tr.Coverage {
			// Mirror --with-subchart in coverage: when subchart tests are
			// excluded from the run, their templates also stay out of the
			// coverage report (but they're still copied into the
			// instrumented chart so the parent's include/template calls
			// continue to resolve).
			tracker = coverage.NewTracker(chart, coverage.WithSubcharts(tr.WithSubChart))
			for _, suite := range testSuites {
				suite.WithCoverageTracker(tracker)
			}
		}

		chartPassed := tr.runV4SuitesOfChart(testSuites, chart)

		if tracker != nil {
			// Chart.yaml's declared name doesn't have to match the directory
			// the chart was loaded from; report file paths need to resolve
			// against the real directory so external tools can find the source.
			reportRoot := filepath.ToSlash(filepath.Clean(chartPath))
			if reportRoot == "." {
				reportRoot = ""
			}
			tr.coverageReports = append(tr.coverageReports, coverage.RemapRoot(tracker.Snapshot(), chart.Name(), reportRoot))
		}

		tr.countChart(chartPassed, nil)
		allPassed = allPassed && chartPassed
	}
	err := tr.writeTestOutput()
	if err != nil {
		tr.printErroredChartHeader(err)
	}
	tr.printSnapshotSummary()
	tr.printSummary(time.Since(start))
	tr.renderCoverage()
	return allPassed
}

// renderCoverage prints the per-chart tables and, when CoverageFile is set, writes a report per --coverage-format.
// For multiple formats CoverageFile is treated as a path stem with each format's extension appended.
func (tr *TestRunner) renderCoverage() {
	if len(tr.coverageReports) == 0 {
		return
	}
	for _, cov := range tr.coverageReports {
		coverage.RenderConsole(tr.Printer, cov)
	}
	if tr.CoverageFile == "" {
		return
	}
	formats, err := coverage.ParseFormats(tr.CoverageFormat)
	if err != nil {
		log.WithField(LOG_TEST_RUNNER, "coverage-format").Errorf("invalid --coverage-format: %v", err)
		return
	}
	targets := coverage.ResolveOutputPaths(tr.CoverageFile, formats)

	// A multi-chart run writes one merged report per format: each file's
	// path is already unique (rooted at its own chart's directory), so
	// merging just concatenates rather than colliding on the same filename.
	merged := coverage.MergeReports(tr.coverageReports)
	for _, target := range targets {
		if err := coverage.WriteReport(target.Path, target.Format, merged); err != nil {
			log.WithField(LOG_TEST_RUNNER, "coverage-report").Errorf("failed to write %s coverage report: %v", target.Format, err)
		}
	}
}

// getTestSuites retrieves the list of test suites for the given chart.
// It parses test suite files and renders test suite files from the chart's tests path (if specified).
//
// chartPath is the file system path to the chart directory.
// chartRoute is the route/path to the chart within the chart repository.
//
// It returns a slice of _TestSuite structs and an error if any occurred during processing.
func (tr *TestRunner) getTestSuites(chartPath, chartRoute string) ([]*TestSuite, error) {
	testFilesSet, terr := GetFiles(chartPath, tr.TestFiles, false)
	if terr != nil {
		return nil, terr
	}

	valuesFilesSet, verr := GetFiles("", tr.ValuesFiles, true)
	if verr != nil {
		return nil, verr
	}

	var renderedTestSuites []*TestSuite
	if len(tr.ChartTestsPath) > 0 {
		helmTestsPath := filepath.Join(chartPath, tr.ChartTestsPath)
		// Verify that there is a tests path - in the event of mixed testing environments
		if _, err := os.Stat(helmTestsPath); errors.Is(err, nil) {
			var renderErr error
			renderedTestSuites, renderErr = RenderTestSuiteFiles(helmTestsPath, chartRoute, tr.Strict, valuesFilesSet, nil)
			if renderErr != nil {
				return nil, renderErr
			}
		}
	}

	resultSuites := make([]*TestSuite, 0, len(testFilesSet)+len(renderedTestSuites))
	for _, file := range testFilesSet {
		suites, err := ParseTestSuiteFile(file, chartRoute, tr.Strict, valuesFilesSet)
		if err != nil {
			tr.handleSuiteResult(&results.TestSuiteResult{
				FilePath:  file,
				ExecError: err,
			})
			return nil, err
		}
		resultSuites = append(resultSuites, suites...)
	}
	resultSuites = append(resultSuites, renderedTestSuites...)
	return resultSuites, nil
}

// buildMergedValuesForChart builds merged values for a chart to be used for dependency condition evaluation.
// It merges the chart's default values with user-specified values files from the TestRunner.
//
// chart is the chart object for which to build merged values.
// chartPath is the file system path to the chart directory.
//
// It returns the merged values as chartcommon.Values and an error if any occurred during processing.
func (tr *TestRunner) buildMergedValuesForChart(chart *v2chart.Chart, chartPath string) (chartcommon.Values, error) {
	base := chart.Values
	if base == nil {
		base = make(map[string]any)
	}

	for _, valuesFile := range tr.ValuesFiles {
		valuesPath := valuesFile
		if !filepath.IsAbs(valuesFile) {
			valuesPath = filepath.Join(chartPath, valuesFile)
		}

		byteArray, err := os.ReadFile(valuesPath)
		if err != nil {
			return nil, fmt.Errorf("failed to read values file %s: %w", valuesFile, err)
		}

		value := make(map[string]any)
		if err := common.YmlUnmarshalValues(string(byteArray), &value); err != nil {
			return nil, fmt.Errorf("failed to parse values file %s: %w", valuesFile, err)
		}

		base = chartcommonutil.MergeTables(value, base)
	}

	return chartcommon.Values(base), nil
}

// evaluateConditionPath evaluates a YAML path (e.g., "postgresql.enabled" or "subchart.component.enabled")
// against the provided values and returns the boolean result.
//
// conditionPath is a dot-separated path like "postgresql.enabled"
// values are the merged values to evaluate against
//
// Returns true if the path resolves to a boolean true value, or if the path doesn't exist or isn't a boolean
func evaluateConditionPath(conditionPath string, values chartcommon.Values) bool {
	if conditionPath == "" {
		return true
	}

	pathParts := strings.Split(conditionPath, ".")
	currentMap := map[string]any(values)

	for i, part := range pathParts {
		if currentMap == nil {
			return true
		}

		next, exists := currentMap[part]
		if !exists {
			return true
		}

		if i == len(pathParts)-1 {
			boolVal, ok := next.(bool)
			if !ok {
				return true
			}
			return boolVal
		}

		nextMap, ok := next.(map[string]any)
		if !ok {
			return true
		}
		currentMap = nextMap
	}

	return true
}

// evaluateTagsCondition evaluates whether a subchart is enabled based on its tags.
// According to Helm's logic, a subchart is enabled if ANY of its tags evaluate to true (OR logic).
// If no tags are specified, or if the tags field doesn't exist in values, the subchart is enabled by default.
//
// tags is the list of tag names from the dependency declaration
// values are the merged values to evaluate against
//
// Returns true if any tag is true, or if no tags are specified/found in values
func evaluateTagsCondition(tags []string, values chartcommon.Values) bool {
	if len(tags) == 0 {
		return true
	}

	// Look for the "tags" map in values
	tagsMap, exists := values["tags"]
	if !exists {
		return true
	}

	tagsValues, ok := tagsMap.(map[string]any)
	if !ok {
		return true
	}

	// OR logic: if ANY tag is true, the subchart is enabled
	for _, tag := range tags {
		tagValue, exists := tagsValues[tag]
		if !exists {
			continue
		}

		// Check if the tag value is a boolean true
		if boolVal, ok := tagValue.(bool); ok && boolVal {
			return true
		}
	}

	// All tags are either false or don't exist, subchart is disabled
	return false
}

// getDependencyMetadata finds the Dependency metadata from the parent chart's Chart.yaml
// that matches the given subchart. This is needed because the subchart Chart object doesn't
// contain the condition field - that's only in the parent's dependency declaration.
//
// parentChart is the parent chart containing the dependency declaration
// subchartName is the name of the subchart (which might be an alias)
//
// Returns the Dependency metadata if found, nil otherwise
func getDependencyMetadata(parentChart *v2chart.Chart, subchartName string) *v2chart.Dependency {
	if parentChart.Metadata == nil || parentChart.Metadata.Dependencies == nil {
		return nil
	}

	for _, dep := range parentChart.Metadata.Dependencies {
		// Match by alias if set, otherwise match by name
		matchName := dep.Alias
		if matchName == "" {
			matchName = dep.Name
		}

		if matchName == subchartName {
			return dep
		}
	}

	return nil
}

// isSubchartEnabled evaluates whether a subchart dependency is enabled based on its condition and tags fields
// declared in the parent chart's Chart.yaml dependencies section.
//
// According to Helm's logic:
// 1. If a condition is specified, it takes precedence and determines enablement
// 2. If no condition is specified, tags are evaluated (OR logic: any tag true means enabled)
// 3. If neither condition nor tags are specified, the subchart is enabled by default
//
// parentChart is the parent chart containing the dependency declaration with the condition/tags fields
// subchart is the loaded subchart Chart object
// values are the merged values to evaluate the condition/tags against
//
// It returns true if the subchart should be enabled, false otherwise.
func (tr *TestRunner) isSubchartEnabled(parentChart *v2chart.Chart, subchart *v2chart.Chart, values chartcommon.Values) bool {
	if subchart.Metadata == nil {
		return true
	}

	subchartName := subchart.Metadata.Name

	// Get the dependency metadata from parent chart's Chart.yaml
	depMetadata := getDependencyMetadata(parentChart, subchartName)
	if depMetadata == nil {
		// No dependency metadata found (shouldn't happen), default to enabled
		return true
	}

	// Priority 1: Check the condition field (takes precedence over tags)
	if depMetadata.Condition != "" {
		return evaluateConditionPath(depMetadata.Condition, values)
	}

	// Priority 2: Check tags field (only if no condition is specified)
	if len(depMetadata.Tags) > 0 {
		return evaluateTagsCondition(depMetadata.Tags, values)
	}

	// No condition or tags specified, subchart is enabled by default
	return true
}

// getV4TestSuitesWithValues retrieves the list of test suites for the given chart and its dependencies (if WithSubChart is true).
// It recursively calls itself for each subchart dependency. This function accepts pre-computed merged values to avoid
// recomputing them for each subchart, and to ensure values file paths are resolved relative to the root chart.
//
// chartPath is the file system path to the chart directory.
// chartRoute is the route/path to the chart within the chart repository.
// chart is the chart object representing the chart being processed.
// mergedValues are the pre-computed merged values (nil means compute them from chartPath).
//
// It returns a slice of TestSuite pointers and an error if any occurred during processing.
func (tr *TestRunner) getV4TestSuitesWithValues(chartPath, chartRoute string, chart *v2chart.Chart, mergedValues chartcommon.Values) ([]*TestSuite, error) {
	resultSuites, err := tr.getTestSuites(chartPath, chartRoute)
	if err != nil {
		return nil, err
	}

	if !tr.WithSubChart {
		return resultSuites, nil
	}

	// Build merged values for condition evaluation if not provided
	if mergedValues == nil {
		mergedValues, err = tr.buildMergedValuesForChart(chart, chartPath)
		if err != nil {
			log.WithField(LOG_TEST_RUNNER, "get-v4-test-suites").
				Warnf("Failed to merge values for condition evaluation: %v. All subchart tests will be included.", err)
		}
	}

	for _, subchart := range chart.Dependencies() {
		if mergedValues != nil && !tr.isSubchartEnabled(chart, subchart, mergedValues) {
			log.WithField(LOG_TEST_RUNNER, "get-v4-test-suites").
				Debugf("Skipping tests for disabled subchart: %s (from chart: %s)", subchart.Metadata.Name, chart.Name())
			continue
		}

		subchartSuites, err := tr.getV4TestSuitesWithValues(
			filepath.Join(chartPath, "charts", subchart.Metadata.Name),
			filepath.Join(chartRoute, "charts", subchart.Metadata.Name),
			subchart,
			mergedValues,
		)
		if err != nil {
			log.WithField(LOG_TEST_RUNNER, "get-v4-test-suites").
				Warnf("Failed to get test suites for subchart %s: %v", subchart.Metadata.Name, err)
			continue
		}
		resultSuites = append(resultSuites, subchartSuites...)
	}

	return resultSuites, nil
}

// getV4TestSuites retrieves test suites for the given chart and its dependencies (if WithSubChart is true).
// This is a convenience wrapper that automatically computes merged values.
//
// It returns a slice of TestSuite pointers and an error if any occurred during processing.
func (tr *TestRunner) getV4TestSuites(chartPath, chartRoute string, chart *v2chart.Chart) ([]*TestSuite, error) {
	return tr.getV4TestSuitesWithValues(chartPath, chartRoute, chart, nil)
}

// runV4SuitesOfChart runs suite files of the chart and print output.
// It dispatches to the parallel path when enabled (and not in debug render mode),
// otherwise runs sequentially with identical output to the historical behavior.
func (tr *TestRunner) runV4SuitesOfChart(suites []*TestSuite, chart *v2chart.Chart) bool {
	if tr.Parallel && tr.RenderPath == "" {
		groups := groupSuitesBySnapshotFile(suites)
		if tr.ParallelLevel == ParallelLevelTest {
			// Groups only coordinate; the test cases of all suites share one pool.
			pool := make(chan struct{}, tr.effectiveWorkers(countTestCases(suites)))
			return tr.runV4SuiteGroupsParallel(groups, chart, len(groups), pool)
		}
		return tr.runV4SuiteGroupsParallel(groups, chart, tr.effectiveWorkers(len(groups)), nil)
	}
	return tr.runV4SuitesOfChartSequential(suites, chart)
}

// countTestCases returns the number of test cases of all suites.
func countTestCases(suites []*TestSuite) int {
	total := 0
	for _, suite := range suites {
		total += len(suite.Tests)
	}
	return total
}

// suiteRunResult holds the outcome of running one suite: every result that must be
// printed and counted (toPrint), and the single suite result that should be appended
// to the formatter input (toAppend, nil for error-synthesized results). This mirrors
// the historical behavior where snapshot cache/store errors were printed and counted
// but never added to tr.testResults.
type suiteRunResult struct {
	toPrint  []*results.TestSuiteResult
	toAppend *results.TestSuiteResult
}

// failFast reports whether the primary suite result requested a fail-fast stop.
func (r suiteRunResult) failFast() bool {
	return r.toAppend != nil && r.toAppend.FailFast
}

// cutShort reports whether failfast stopped the suite before all of its test cases
// ran; the cases that did not run have no result.
func (r suiteRunResult) cutShort() bool {
	return r.toAppend != nil && slices.Contains(r.toAppend.TestsResult, nil)
}

// runV4SuitesOfChartSequential runs the suites one after another, printing as it goes.
func (tr *TestRunner) runV4SuitesOfChartSequential(suites []*TestSuite, chart *v2chart.Chart) bool {
	chartPassed := true
	for _, group := range groupSuitesBySnapshotFile(suites) {
		for _, suiteResult := range tr.runSuiteGroup(group, chart) {
			for _, result := range suiteResult.toPrint {
				chartPassed = chartPassed && result.Passed
				tr.handleSuiteResult(result)
			}
			if suiteResult.toAppend != nil {
				tr.testResults = append(tr.testResults, suiteResult.toAppend)
			}

			if !chartPassed && suiteResult.failFast() {
				return chartPassed
			}
		}
	}

	return chartPassed
}

// runSuiteGroup runs every suite that shares a snapshot file, in order, against one
// shared snapshot cache. All suites of a test file write to the same `.snap` file, so
// giving each of them its own cache would let the suite that stores last overwrite the
// snapshots of the others. The cache is stored once, after the whole group ran.
//
// The snapshot cache-creation error and the store error are synthesized as extra
// results that get printed and counted but are kept out of tr.testResults, matching the
// original sequential path. It never prints or mutates runner counters, so it is safe
// to call concurrently for groups that do not share a snapshot file.
func (tr *TestRunner) runSuiteGroup(group *suiteGroup, chart *v2chart.Chart) []suiteRunResult {
	groupResults, snapshotCache := tr.runSuiteGroupUnstored(group, chart, nil, nil)
	storeGroupSnapshots(group.snapshotFileUrl, groupResults, snapshotCache)
	return groupResults
}

// runSuiteGroupUnstored runs the suites of a group like runSuiteGroup but leaves
// storing to the caller. It returns the snapshot cache to store, nil when the group
// must be left untouched. When casePool is set, the test cases of each suite run on
// that pool and stop starting once stopped reports true.
func (tr *TestRunner) runSuiteGroupUnstored(group *suiteGroup, chart *v2chart.Chart, casePool chan struct{}, stopped func() bool) ([]suiteRunResult, *snapshot.Cache) {
	groupResults := make([]suiteRunResult, 0, len(group.suites))

	snapshotCache, err := snapshot.CreateSnapshotOfSuite(group.snapshotFileUrl, tr.UpdateSnapshot)
	if err != nil {
		for _, suite := range group.suites {
			groupResults = append(groupResults, suiteRunResult{
				toPrint: []*results.TestSuiteResult{{
					FilePath:  suite.definitionFile,
					ExecError: err,
				}},
			})
		}
		return groupResults, nil
	}

	completed := true
	for i, suite := range group.suites {
		suiteResult := tr.runSingleSuite(suite, chart, snapshotCache, casePool, stopped)
		groupResults = append(groupResults, suiteResult)
		if suiteResult.failFast() && (i < len(group.suites)-1 || suiteResult.cutShort()) {
			completed = false
			break
		}
	}

	attributeVanishedSnapshots(groupResults, snapshotCache)

	// Storing a cache that only saw part of the group would drop the snapshots of the
	// suites or test cases that never ran, so a group cut short by --failfast is left
	// untouched.
	if !completed || len(groupResults) == 0 {
		return groupResults, nil
	}
	return groupResults, snapshotCache
}

// storeGroupSnapshots stores the snapshot cache of a group, if any, and reports a
// store error as an extra result of the group's last suite.
func storeGroupSnapshots(snapshotFileURL string, groupResults []suiteRunResult, snapshotCache *snapshot.Cache) {
	if snapshotCache == nil {
		return
	}
	if _, storeErr := snapshotCache.StoreToFileIfNeeded(); storeErr != nil {
		last := &groupResults[len(groupResults)-1]
		last.toPrint = append(last.toPrint, &results.TestSuiteResult{
			FilePath:  snapshotFileURL,
			ExecError: storeErr,
		})
	}
}

// attributeVanishedSnapshots reports the vanished snapshots of the group on its last
// suite. Whether a cached snapshot vanished is a property of the whole snapshot file,
// so it is only known once every suite sharing that file has run.
func attributeVanishedSnapshots(groupResults []suiteRunResult, snapshotCache *snapshot.Cache) {
	var last *results.TestSuiteResult
	for _, suiteResult := range groupResults {
		if suiteResult.toAppend == nil {
			continue
		}
		suiteResult.toAppend.SnapshotCounting.Vanished = 0
		last = suiteResult.toAppend
	}
	if last != nil {
		last.SnapshotCounting.Vanished = snapshotCache.VanishedCount()
	}
}

// runSingleSuite runs one suite against the snapshot cache of its snapshot file and
// returns its results. A non-nil casePool runs the suite's test cases on that pool.
func (tr *TestRunner) runSingleSuite(suite *TestSuite, chart *v2chart.Chart, snapshotCache *snapshot.Cache, casePool chan struct{}, stopped func() bool) suiteRunResult {
	if tr.suiteStartHook != nil {
		tr.suiteStartHook()
	}

	snapshotCache.BeginSuite()
	suite.skipSchemaValidation = tr.SkipSchemaValidation
	suite.casePool = casePool
	suite.runStopped = stopped
	suite.caseStartHook = tr.caseStartHook
	result := suite.RunV4(chart, snapshotCache, tr.Failfast, tr.RenderPath, &results.TestSuiteResult{})

	return suiteRunResult{
		toPrint:  []*results.TestSuiteResult{result},
		toAppend: result,
	}
}

// suiteGroup is a set of suites that share a snapshot file and therefore must run
// sequentially with respect to each other; distinct groups may run concurrently.
type suiteGroup struct {
	snapshotFileUrl string
	suites          []*TestSuite
}

// groupSuitesBySnapshotFile groups suites by their SnapshotFileUrl, preserving the
// order in which each group was first seen so output stays deterministic.
func groupSuitesBySnapshotFile(suites []*TestSuite) []*suiteGroup {
	groups := make([]*suiteGroup, 0, len(suites))
	index := make(map[string]int)
	for _, suite := range suites {
		key := suite.SnapshotFileUrl()
		if i, ok := index[key]; ok {
			groups[i].suites = append(groups[i].suites, suite)
			continue
		}
		index[key] = len(groups)
		groups = append(groups, &suiteGroup{snapshotFileUrl: key, suites: []*TestSuite{suite}})
	}
	return groups
}

// effectiveWorkers returns the number of workers to use, defaulting to the CPU count
// when MaxWorkers is not set, and never exceeding the amount of work available.
func (tr *TestRunner) effectiveWorkers(groupCount int) int {
	workers := tr.MaxWorkers
	if workers <= 0 {
		workers = runtime.NumCPU()
	}
	if workers > groupCount {
		workers = groupCount
	}
	if workers < 1 {
		workers = 1
	}
	return workers
}

// runV4SuiteGroupsParallel runs snapshot-file groups concurrently, at most groupLimit
// at a time, while keeping all printing, counting and result collection on the main
// goroutine in discovery order. A non-nil casePool also runs the test cases of every
// suite on that pool; every group then starts at once, so printing stops where the
// sequential loop stops under --failfast, and the snapshot files are stored while
// printing so the groups after that stop are not stored either.
func (tr *TestRunner) runV4SuiteGroupsParallel(groups []*suiteGroup, chart *v2chart.Chart, groupLimit int, casePool chan struct{}) bool {
	if len(groups) == 0 {
		return true
	}

	// Results land in disjoint, preallocated slots so no locking is needed.
	groupCount := len(groups)
	groupResults := make([][]suiteRunResult, groupCount)
	pendingStores := make([]*snapshot.Cache, groupCount)
	snapshotFileURLs := make([]string, groupCount)
	done := make([]chan struct{}, groupCount)
	for i := range done {
		done[i] = make(chan struct{})
	}

	// Index of the lowest group whose primary result requested a failfast stop.
	var firstFailedGroup atomic.Int64
	firstFailedGroup.Store(int64(groupCount))
	semaphore := make(chan struct{}, groupLimit)
	var wg sync.WaitGroup

	for i, group := range groups {
		// Transfer ownership of the suites to the worker. The runner only needs the
		// snapshot file URL after dispatch, so clear its references to completed
		// suites instead of keeping every suite reachable for the whole run.
		snapshotFileURLs[i] = group.snapshotFileUrl
		suites := group.suites
		group.suites = nil
		wg.Add(1)
		go func(idx int, snapshotFileURL string, suites []*TestSuite) {
			defer wg.Done()
			defer close(done[idx])
			defer func() { <-semaphore }()
			semaphore <- struct{}{}

			// Failfast: skip the groups after the first failing one. Groups before it
			// always run, whatever order the goroutines are scheduled in, so the
			// printed groups match the sequential break. Leaving results nil mirrors
			// the sequential break which leaves later suites unreported.
			stopped := func() bool { return tr.Failfast && int64(idx) > firstFailedGroup.Load() }
			if stopped() {
				return
			}

			workerGroup := &suiteGroup{snapshotFileUrl: snapshotFileURL, suites: suites}
			var out []suiteRunResult
			if casePool != nil {
				out, pendingStores[idx] = tr.runSuiteGroupUnstored(workerGroup, chart, casePool, stopped)
			} else {
				out = tr.runSuiteGroup(workerGroup, chart)
			}
			for _, suiteResult := range out {
				// Trigger failfast only on the primary result, matching the
				// sequential break; synthesized snapshot errors must not stop
				// scheduling of later groups.
				if suiteResult.failFast() {
					lowerAtomic(&firstFailedGroup, int64(idx))
				}
			}
			groupResults[idx] = out
		}(i, snapshotFileURLs[i], suites)
	}
	// Drop the group pointers from the caller's slice as well. Workers now own the
	// suites, and snapshotFileURLs carries everything needed for storing/reporting.
	clear(groups)

	// Stream output deterministically: wait on each group in order, then print.
	stopOnFailfast := casePool != nil && tr.Failfast
	chartPassed := true
printing:
	for i := 0; i < groupCount; i++ {
		<-done[i]
		storeGroupSnapshots(snapshotFileURLs[i], groupResults[i], pendingStores[i])
		for _, suiteResult := range groupResults[i] {
			for _, result := range suiteResult.toPrint {
				chartPassed = chartPassed && result.Passed
				tr.handleSuiteResult(result)
			}
			if suiteResult.toAppend != nil {
				tr.testResults = append(tr.testResults, suiteResult.toAppend)
			}

			if stopOnFailfast && !chartPassed && suiteResult.failFast() {
				break printing
			}
		}
		// The stored cache and printed group results are no longer needed.
		pendingStores[i] = nil
		groupResults[i] = nil
	}

	wg.Wait()
	return chartPassed
}

// handleSuiteResult print suite result and count suites and tests status
func (tr *TestRunner) handleSuiteResult(result *results.TestSuiteResult) {
	result.Print(tr.Printer, 0)
	tr.countSuite(result)
	for _, testsResult := range result.TestsResult {
		if testsResult == nil {
			if tr.Failfast {
				log.WithField("test-runner", "handle-suite-result").Debug("--failfast skip test")
			}
			continue
		}
		tr.countTest(testsResult)
	}
}

// printSummary print summary footer
func (tr *TestRunner) printSummary(elapsed time.Duration) {
	summaryFormat := `
Charts:      %s
Test Suites: %s
Tests:       %s
Snapshot:    %s
Time:        %s
`
	tr.Printer.Println(
		fmt.Sprintf(
			summaryFormat,
			tr.chartCounting.sprint(tr.Printer),
			tr.suiteCounting.sprint(tr.Printer),
			tr.testCounting.sprint(tr.Printer),
			tr.snapshotCounting.sprint(tr.Printer),
			elapsed.String(),
		),
		0,
	)

}

// printChartHeader print header before suite result of a chart
func (tr *TestRunner) printChartHeader(chartName, path string) {
	headerFormat := `
### Chart [ %s ] %s
`
	header := fmt.Sprintf(
		headerFormat,
		tr.Printer.Highlight("%s", chartName),
		tr.Printer.Faint("%s", path),
	)
	tr.Printer.Println(header, 0)
}

// printErroredChartHeader if chart has exexution error print header with error
func (tr *TestRunner) printErroredChartHeader(err error) {
	headerFormat := `
### ` + tr.Printer.Danger("%s", "Error: ") + ` %s
`
	header := fmt.Sprintf(headerFormat, err)
	tr.Printer.Println(header, 0)
}

// printSnapshotSummary print snapshot summary in footer
func (tr *TestRunner) printSnapshotSummary() {
	if tr.snapshotCounting.failed > 0 {
		snapshotFormat := `
Snapshot Summary: %s`

		summary := tr.Printer.Danger("%d snapshot failed", tr.snapshotCounting.failed) +
			fmt.Sprintf(" in %d test suite.", tr.suiteCounting.snapshotFailed) +
			tr.Printer.Faint("%s", " Check changes and use `-u` to update snapshot.")

		tr.Printer.Println(fmt.Sprintf(snapshotFormat, summary), 0)
	}
}

// countSuite count suite status and snapshot status
func (tr *TestRunner) countSuite(suite *results.TestSuiteResult) {
	if suite.Skipped {
		tr.suiteCounting.skipped++
	} else if suite.Passed {
		tr.suiteCounting.passed++
	} else {
		tr.suiteCounting.failed++
		if suite.ExecError != nil {
			tr.suiteCounting.errored++
		}
		if suite.SnapshotCounting.Failed > 0 {
			tr.suiteCounting.snapshotFailed++
		}
	}
	tr.snapshotCounting.failed += suite.SnapshotCounting.Failed
	tr.snapshotCounting.passed += suite.SnapshotCounting.Total - suite.SnapshotCounting.Failed
	tr.snapshotCounting.created += suite.SnapshotCounting.Created
	tr.snapshotCounting.vanished += suite.SnapshotCounting.Vanished
}

// countTest count test status
func (tr *TestRunner) countTest(test *results.TestJobResult) {
	if test.Passed {
		tr.testCounting.passed++
	} else if test.Skipped {
		tr.testCounting.skipped++
	} else {
		tr.testCounting.failed++
		if test.ExecError != nil {
			tr.testCounting.errored++
		}
	}
}

func (tr *TestRunner) countChart(passed bool, err error) {
	if passed {
		tr.chartCounting.passed++
	} else {
		tr.chartCounting.failed++
		if err != nil {
			tr.chartCounting.errored++
		}
	}
}

func (tr *TestRunner) writeTestOutput() error {
	// Check if formatter exits to write
	if tr.Formatter != nil {
		// Create outputfile for testsuite
		writer, ferr := os.Create(tr.OutputFile)
		if ferr != nil {
			return ferr
		}
		defer func() {
			werr := writer.Close()
			if werr != nil {
				log.WithField(LOG_TEST_RUNNER, "write-test-output").Errorf("Error closing output file: %s", werr)
			}
		}()

		//
		jerr := tr.Formatter.WriteTestOutput(tr.testResults, true, writer)
		if jerr != nil {
			return jerr
		}
	}

	return nil
}
