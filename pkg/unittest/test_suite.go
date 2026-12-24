package unittest

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Masterminds/semver/v3"
	"github.com/helm-unittest/helm-unittest/internal/build"
	"github.com/helm-unittest/helm-unittest/internal/common"
	"github.com/helm-unittest/helm-unittest/pkg/unittest/coverage"
	"github.com/helm-unittest/helm-unittest/pkg/unittest/results"
	"github.com/helm-unittest/helm-unittest/pkg/unittest/snapshot"
	chartcommon "helm.sh/helm/v4/pkg/chart/common"
	chartcommonutil "helm.sh/helm/v4/pkg/chart/common/util"
	v2chart "helm.sh/helm/v4/pkg/chart/v2"
	v2loader "helm.sh/helm/v4/pkg/chart/v2/loader"
	engine "helm.sh/helm/v4/pkg/engine"

	log "github.com/sirupsen/logrus"
)

// m modifier: multi line. Causes ^ and $ to match the begin/end of each line (not only begin/end of string)
// helm https://github.com/helm/helm/blob/145d12f82fc7a2e39a17713340825686b661e0a1/pkg/releaseutil/manifest.go#L36
var splitterPattern = regexp.MustCompile("(?:^|\\s*\n)---\\s*")

// ParseTestSuiteFile parse a suite file that contain one or more suites at path and returns an array of TestSuite
func ParseTestSuiteFile(suiteFilePath, chartRoute string, strict bool, valueFilesSet []string) ([]*TestSuite, error) {
	content, err := os.ReadFile(suiteFilePath)
	if err != nil {
		return []*TestSuite{{chartRoute: chartRoute}}, err
	}

	// The pattern matches lines that contain only three hyphens (---), which is a common
	// delimiter used in various file formats (e.g., YAML, Markdown) to separate sections.
	// The -1 passed as the third argument to Split tells it to return all parts,
	// including the parts matched by the regular expression pattern.
	parts := splitterPattern.Split(string(content), -1)
	log.WithField(common.LOG_TEST_SUITE, "parse-test-suite-file").Debug("suite '", suiteFilePath, "' total parts ", len(parts))
	var testSuites []*TestSuite
	for _, part := range parts {
		if len(strings.TrimSpace(part)) > 0 {
			testSuite, suiteErr := createTestSuite(suiteFilePath, chartRoute, part, strict, valueFilesSet, false)
			if testSuite != nil {
				for _, test := range testSuite.Tests {
					if test != nil {
						testSuite.polishSkipSettings(test)
						testSuite.polishChartSettings(test)
						testSuite.polishCapabilitiesSettings(test)
					}
				}
				testSuites = append(testSuites, testSuite)
			}
			if suiteErr != nil {
				log.WithField(common.LOG_TEST_SUITE, "parse-test-suite-file").Debug("error '", suiteErr.Error(), "' strict ", strict)
				return testSuites, suiteErr
			}
		}
	}
	return testSuites, nil
}

func createTestSuite(suiteFilePath string, chartRoute string, content string, strict bool, valueFilesSet []string, fromRender bool) (*TestSuite, error) {
	suite := TestSuite{
		chartRoute: chartRoute,
		fromRender: fromRender,
	}

	var err error
	cwd, _ := os.Getwd()
	absPath, _ := filepath.Abs(suiteFilePath)
	suite.definitionFile, err = filepath.Rel(cwd, absPath)
	if err != nil {
		return &suite, err
	}

	// Use decoder to setup strict or unstrict
	yamlDecoder := common.YamlNewDecoder(strings.NewReader(content))
	yamlDecoder.KnownFields(strict)

	if err := yamlDecoder.Decode(&suite); err != nil {
		if err.Error() == "EOF" {
			// EOF error is not a real error, just return nil
			// end-of-file is a condition in a OS where no more data can be read from a data source
			return nil, nil
		} else if strings.Contains(err.Error(), "unknown escape character") {
			// We can retry if relates to unmaintained library issue https://github.com/go-yaml/yaml/pull/862
			// escape special characters only if unmarshall results in an error
			y := common.YmlEscapeHandlers{}
			escaped := y.Escape(content)
			if escaped != nil {
				if err = common.YmlUnmarshal(string(escaped), &suite); err != nil {
					return &suite, err
				}
			}
		}
		return &suite, err
	}

	err = suite.validateTestSuite()
	if err != nil {
		return &suite, err
	}
	// Append the value files from command to the test suites.
	suite.Values = append(suite.Values, valueFilesSet...)
	return &suite, nil
}

// RenderTestSuiteFiles renders a helm suite of test files and returns their TestSuites
func RenderTestSuiteFiles(helmTestSuiteDir string, chartRoute string, strict bool, valueFilesSet []string, renderValues map[string]any) ([]*TestSuite, error) {
	testChartPath := filepath.Join(helmTestSuiteDir, "Chart.yaml")
	// Ensure there's a helm file
	if _, err := os.Stat(testChartPath); err != nil {
		return nil, err
	}

	chart, err := v2loader.Load(helmTestSuiteDir)
	if err != nil {
		return nil, err
	}

	options := chartcommon.ReleaseOptions{
		Name:      "TEST-SUITE-RELEASE",
		Namespace: "NAMESPACE",
		Revision:  1,
		IsInstall: false,
		IsUpgrade: false,
	}

	values, err := chartcommonutil.ToRenderValues(chart, renderValues, options, nil)
	if err != nil {
		return nil, err
	}
	renderedFiles, err := engine.Render(chart, values)
	if err != nil {
		return nil, err
	}

	// Iterate over all keys
	// Split any multiple suites
	// Filter any empty templates
	// Set up a numerical snapshot idx if none provided
	// Check that we didn't make a bunch of empty yamls
	renderErrs, suites := iterateAllKeys(renderedFiles, chart.Name(), helmTestSuiteDir, chartRoute, strict, valueFilesSet)

	if len(renderErrs) > 0 {
		return nil, errors.Join(renderErrs...)
	}

	return suites, nil
}

func iterateAllKeys(renderedFiles map[string]string, chartName, helmTestSuiteDir, chartRoute string, strict bool, valueFilesSet []string) ([]error, []*TestSuite) {
	renderErrs := make([]error, 0)
	suites := make([]*TestSuite, 0)

	for templateName, template := range renderedFiles {
		if len(strings.TrimSpace(template)) == 0 {
			renderErrs = append(renderErrs, fmt.Errorf("test suite template (%s) file did not render a manifest", templateName))
			continue
		}

		templateFilePath := strings.Replace(templateName, chartName, "", 1)
		absPath := filepath.Join(helmTestSuiteDir, templateFilePath)

		var subYamlErrs []error
		var previousSuitesLen int
		subYamlErrs, previousSuitesLen, suites = iterateTemplates(template, suites, absPath, chartRoute, strict, valueFilesSet)
		if len(subYamlErrs) > 0 {
			renderErrs = append(renderErrs, fmt.Errorf("test suite template (%s) error: %w", templateName, errors.Join(subYamlErrs...)))
		}

		if previousSuitesLen == len(suites) {
			renderErrs = append(renderErrs, fmt.Errorf("test suite template (%s) file did not render a manifest", templateName))
		}
	}
	return renderErrs, suites
}

func iterateTemplates(template string, suites []*TestSuite, absPath string, chartRoute string, strict bool, valueFilesSet []string) ([]error, int, []*TestSuite) {
	var subYamlErrs []error
	templates := splitterPattern.Split(template, -1)
	previousSuitesLen := len(suites)
	realIdx := -1
	for idx, subYaml := range templates {
		if len(strings.TrimSpace(subYaml)) == 0 {
			continue
		}
		realIdx++

		suite, err := createTestSuite(absPath, chartRoute, subYaml, strict, valueFilesSet, true)
		if err != nil {
			subYamlErrs = append(subYamlErrs, fmt.Errorf("chart %d error: %w", idx, err))
			continue
		}

		if len(suite.SnapshotId) == 0 {
			suite.SnapshotId = fmt.Sprintf("%d", realIdx)
		}
		suites = append(suites, suite)
	}
	return subYamlErrs, previousSuitesLen, suites
}

// TestSuite defines scope and templates to render and tests to run
type TestSuite struct {
	Name             string `yaml:"suite"`
	Values           []string
	Set              map[string]any
	Templates        []string
	ExcludeTemplates []string `yaml:"excludeTemplates"`
	IncludeCrds      bool     `yaml:"includeCrds"`
	Release          struct {
		Name      string
		Namespace string
		Revision  int
		IsUpgrade bool `yaml:"upgrade"`
	}
	Chart struct {
		Version    string
		AppVersion string `yaml:"appVersion"`
	}
	Capabilities struct {
		MajorVersion string   `yaml:"majorVersion"`
		MinorVersion string   `yaml:"minorVersion"`
		APIVersions  []string `yaml:"apiVersions"`
	}
	KubernetesProvider KubernetesFakeClientProvider `yaml:"kubernetesProvider"`
	PostRendererConfig PostRendererConfig           `yaml:"postRenderer"`

	Tests []*TestJob
	// where the test suite file located
	definitionFile string
	// route indicate which chart in the dependency hierarchy
	// like "parent-chart", "parent-charts/charts/child-chart"
	chartRoute string
	// if true, indicates that this was created from a helm rendered file
	fromRender bool
	// if true, skip values.schema.json validation when rendering
	skipSchemaValidation bool
	// An identifier to append to snapshot files
	SnapshotId string `yaml:"snapshotId"`
	Skip       struct {
		// The reason for skipping the test suite
		Reason string `yaml:"reason"`
		// If the plugin version is less than the minimum version, skip the test suite
		MinimumVersion string `yaml:"minimumVersion"`
	} `yaml:"skip"`
	// coverageTracker is attached by the runner, not the YAML schema.
	coverageTracker *coverage.Tracker `yaml:"-"`
	// casePool, when set, runs the test cases concurrently: each case holds one slot
	// of this pool, shared by all suites of the run, while it executes.
	casePool chan struct{} `yaml:"-"`
	// runStopped, when set, reports that the run no longer needs this suite, such as a
	// failfast stop in an earlier suite; test cases on the case pool then do not start.
	runStopped func() bool `yaml:"-"`
	// caseStartHook is called with the suite name when a test case starts on the case
	// pool. It is nil in normal operation and exists only so tests can observe case
	// concurrency.
	caseStartHook func(suiteName string) `yaml:"-"`
}

func (s *TestSuite) WithCoverageTracker(tr *coverage.Tracker) {
	s.coverageTracker = tr
}

// RunV4 runs all the test jobs defined in TestSuite.
func (s *TestSuite) RunV4(
	chart *v2chart.Chart,
	snapshotCache *snapshot.Cache,
	failFast bool,
	renderPath string,
	result *results.TestSuiteResult,
) *results.TestSuiteResult {
	s.polishTestJobsPathInfo()

	result.DisplayName = s.Name
	result.FilePath = s.definitionFile

	r := s.runV4TestJobs(
		chart,
		snapshotCache,
		failFast,
		renderPath,
		s.coverageTracker,
	)

	result.Passed = r.Pass
	result.FailFast = r.FailFast
	result.TestsResult = r.JobResults
	result.Skipped = r.Skip

	result.CountSnapshot(snapshotCache)
	return result
}

// fill file path related info of TestJob
func (s *TestSuite) polishTestJobsPathInfo() {
	log.WithField(common.LOG_TEST_SUITE, "polish-test-jobs-path-info").Debug("suite '", s.Name, "' total tests ", len(s.Tests))
	for _, test := range s.Tests {
		if test != nil {
			test.chartRoute = s.chartRoute
			test.definitionFile = s.definitionFile

			s.polishReleaseSettings(test)
			s.polishCapabilitiesSettings(test)
			s.polishKubernetesProviderSettings(test)
			s.polishChartSettings(test)
			s.polishSkipSettings(test)

			// Make deep clone of global set
			test.globalSet = CopySet(s.Set)
			if len(s.Values) > 0 {
				test.Values = append(s.Values, test.Values...)
			}
			log.WithField(common.LOG_TEST_SUITE, "polish-test-jobs-path-info").Debug("test '", test.Name, "' with total values ", len(test.Values), " and ", test.Values)

			if len(s.Templates) > 0 {
				test.defaultTemplatesToAssert = s.Templates
			}

			if len(s.ExcludeTemplates) > 0 {
				test.defaultTemplatesToSkip = s.ExcludeTemplates
			}
		}
	}
}

// polishSkipSettings aims to determine the appropriate Skip reason for a given TestJob within a TestSuite
// if the TestSuite itself has a Skip.Reason set, it takes precedence, and this reason is applied to the individual TestJob
func (s *TestSuite) polishSkipSettings(test *TestJob) {
	if s.Skip.Reason != "" {
		test.Skip.Reason = s.Skip.Reason
	} else {
		skipped := 0
		for _, test := range s.Tests {
			if test == nil {
				continue
			}
			if test.Skip.Reason != "" {
				skipped++
			}
		}
		if skipped > 0 && skipped == len(s.Tests) {
			s.Skip.Reason = "all tests are skipped"
		}
	}
}

// override release settings in testjobs when defined in testsuite
func (s *TestSuite) polishReleaseSettings(test *TestJob) {

	test.Release.Name = cmp.Or(test.Release.Name, s.Release.Name)
	test.Release.Namespace = cmp.Or(test.Release.Namespace, s.Release.Namespace)
	test.Release.Revision = cmp.Or(test.Release.Revision, s.Release.Revision)
	test.Release.IsUpgrade = cmp.Or(test.Release.IsUpgrade, s.Release.IsUpgrade)
	log.WithField(common.LOG_TEST_SUITE, "polish-release-settings").Debug("test.release '", test.Release)
}

// override capabilities settings in testjobs when defined in testsuite
func (s *TestSuite) polishCapabilitiesSettings(test *TestJob) {

	test.SetCapabilities()

	test.Capabilities.MajorVersion = cmp.Or(test.Capabilities.MajorVersion, s.Capabilities.MajorVersion)
	test.Capabilities.MinorVersion = cmp.Or(test.Capabilities.MinorVersion, s.Capabilities.MinorVersion)

	if len(s.Capabilities.APIVersions) > 0 && test.Capabilities.APIVersions != nil {
		test.Capabilities.APIVersions = append(test.Capabilities.APIVersions, s.Capabilities.APIVersions...)
	}
	log.WithField(common.LOG_TEST_SUITE, "polish-capabilities-settings").Debug("test.capabilities '", test.Capabilities)
}

func (s *TestSuite) polishKubernetesProviderSettings(test *TestJob) {

	test.KubernetesProvider.Objects = append(test.KubernetesProvider.Objects, s.KubernetesProvider.Objects...)

	if len(s.KubernetesProvider.Scheme) > 0 {
		if test.KubernetesProvider.Scheme == nil {
			test.KubernetesProvider.Scheme = map[string]KubernetesFakeKindProps{}
		}
		maps.Copy(test.KubernetesProvider.Scheme, s.KubernetesProvider.Scheme)
	}
}

// override chart settings in testjobs when defined in testsuite
func (s *TestSuite) polishChartSettings(test *TestJob) {
	test.Chart.Version = cmp.Or(test.Chart.Version, s.Chart.Version)
	test.Chart.AppVersion = cmp.Or(test.Chart.AppVersion, s.Chart.AppVersion)
	log.WithField(common.LOG_TEST_SUITE, "polish-chart-settings").Debug("test.chart '", test.Chart)
}

type SuiteResult struct {
	Pass       bool
	FailFast   bool
	Skip       bool
	JobResults []*results.TestJobResult
}

func (s *TestSuite) runV4TestJobs(
	chart *v2chart.Chart,
	cache *snapshot.Cache,
	failFast bool,
	renderPath string,
	tracker *coverage.Tracker,
) *SuiteResult {
	if s.casePool != nil {
		return s.runV4TestJobsParallel(chart, cache, failFast, renderPath, tracker)
	}

	acc := newJobAccumulator(len(s.Tests))
	for idx, testJob := range s.Tests {
		jobResult := s.runV4TestJob(idx, testJob, chart, cache, nil, failFast, renderPath, tracker)
		keepSnapshotsOfAssertionsNotRun(cache, testJob, jobResult, failFast)
		if acc.add(idx, jobResult, testJob.Skip.Reason != "", failFast) {
			break
		}
	}
	return acc.finish()
}

// runV4TestJobsParallel runs the test cases on the case pool and then reports them in
// index order, so results and snapshots equal a sequential run. Under failfast, cases
// after the first failing one are not started once the failure is known, and are
// dropped from the report and the snapshot cache if they already ran.
func (s *TestSuite) runV4TestJobsParallel(
	chart *v2chart.Chart,
	cache *snapshot.Cache,
	failFast bool,
	renderPath string,
	tracker *coverage.Tracker,
) *SuiteResult {
	type caseOutcome struct {
		result   *results.TestJobResult
		recorder *snapshot.Recorder
	}
	outcomes := make([]caseOutcome, len(s.Tests))

	// Index of the lowest failing case under failfast; cases above it do not start.
	var stopAfter atomic.Int64
	stopAfter.Store(int64(len(s.Tests)))

	var wg sync.WaitGroup
	for idx, testJob := range s.Tests {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.casePool <- struct{}{}
			defer func() { <-s.casePool }()

			if int64(idx) > stopAfter.Load() || (s.runStopped != nil && s.runStopped()) {
				return
			}
			if s.caseStartHook != nil {
				s.caseStartHook(s.Name)
			}

			recorder := cache.NewRecorder()
			jobResult := s.runV4TestJob(idx, testJob, chart, cache, recorder, failFast, renderPath, tracker)
			outcomes[idx] = caseOutcome{result: jobResult, recorder: recorder}
			if failFast && testJob.Skip.Reason == "" && !jobResult.Passed {
				lowerAtomic(&stopAfter, int64(idx))
			}
		}()
	}
	wg.Wait()

	acc := newJobAccumulator(len(s.Tests))
	for idx, outcome := range outcomes {
		if outcome.result == nil {
			break
		}
		cache.Commit(outcome.recorder)
		keepSnapshotsOfAssertionsNotRun(cache, s.Tests[idx], outcome.result, failFast)
		if acc.add(idx, outcome.result, s.Tests[idx].Skip.Reason != "", failFast) {
			break
		}
	}
	return acc.finish()
}

// lowerAtomic stores n in v when n is lower than the current value.
func lowerAtomic(v *atomic.Int64, n int64) {
	for {
		current := v.Load()
		if n >= current || v.CompareAndSwap(current, n) {
			return
		}
	}
}

// runV4TestJob runs the test case at idx against its own deep copy of the chart. A
// case skipped by reason is not rendered. Snapshot comparisons go to the recorder
// when one is given, otherwise straight to the cache.
func (s *TestSuite) runV4TestJob(
	idx int,
	testJob *TestJob,
	chart *v2chart.Chart,
	cache *snapshot.Cache,
	recorder *snapshot.Recorder,
	failFast bool,
	renderPath string,
	tracker *coverage.Tracker,
) *results.TestJobResult {
	job := results.TestJobResult{DisplayName: testJob.Name, Index: idx}
	if testJob.Skip.Reason != "" {
		job.Skipped = true
		return &job
	}

	chartClone := FullCopyV2Chart(s.chartRoute, chart.Name(), chart)
	testJob.WithConfig(*NewTestConfig(chartClone, cache,
		WithRenderPath(renderPath),
		WithFailFast(failFast),
		WithPostRendererConfig(s.PostRendererConfig),
		WithDocumentSelector(testJob.DocumentSelector),
		WithIncludeCrds(s.IncludeCrds),
		WithSkipSchemaValidation(s.skipSchemaValidation),
		WithCoverageTracker(tracker),
		WithSnapshotRecorder(recorder),
	))
	return testJob.RunV4(&job)
}

// jobAccumulator folds test case results into a SuiteResult in index order. It holds
// the rules of the sequential loop so the parallel path reports exactly the same.
type jobAccumulator struct {
	result  SuiteResult
	skipped int
}

func newJobAccumulator(total int) *jobAccumulator {
	return &jobAccumulator{result: SuiteResult{JobResults: make([]*results.TestJobResult, total)}}
}

// add records the result of the case at idx and reports whether failfast stops the
// suite at this case.
func (a *jobAccumulator) add(idx int, jobResult *results.TestJobResult, skippedByReason, failFast bool) bool {
	a.result.JobResults[idx] = jobResult
	if skippedByReason {
		a.skipped++
		if idx == 0 {
			a.result.Pass = true
		}
	} else {
		if idx == 0 {
			a.result.Pass = jobResult.Passed
		}
		a.result.Pass = a.result.Pass && jobResult.Passed
	}

	if !a.result.Pass && failFast {
		a.result.FailFast = true
		return true
	}
	return false
}

func (a *jobAccumulator) finish() *SuiteResult {
	a.result.Skip = a.skipped == len(a.result.JobResults)
	return &a.result
}

// VersionMeetsMinimum check if currentVersion meets the minimumVersion requirement
func VersionMeetsMinimum(currentVersion, minimumVersion string) bool {
	current, err := semver.NewVersion(currentVersion)
	if err != nil {
		log.WithField(common.LOG_TEST_SUITE, "version-comparison").Debugln("failed to parse current version:", err)
		return false
	}

	minimum, err := semver.NewVersion(minimumVersion)
	if err != nil {
		log.WithField(common.LOG_TEST_SUITE, "version-comparison").Debugln("failed to parse minimum version:", err)
		return false
	}

	return current.Compare(minimum) >= 0
}

func (s *TestSuite) validateTestSuite() error {
	if len(s.Tests) == 0 {
		return fmt.Errorf("no tests found")
	}
	if s.fromRender && len(s.Name) == 0 {
		return fmt.Errorf("helm chart based test suites must include `suite` field")
	}

	// Check minimum version if specified
	if len(s.Skip.MinimumVersion) > 0 {
		pluginVersion := build.GetVersion()
		if !VersionMeetsMinimum(pluginVersion, s.Skip.MinimumVersion) {
			s.Skip.Reason = fmt.Sprintf("Test suite requires minimum unittest plugin version %s, but current version is %s",
				s.Skip.MinimumVersion, pluginVersion)
		}
	}

	for _, testJob := range s.Tests {
		if len(testJob.Assertions) == 0 {
			log.WithField(common.LOG_TEST_SUITE, "validate-test-suite").Debugln("no asserts found", testJob)
			return fmt.Errorf("no asserts found")
		}
	}

	return nil
}

func (s *TestSuite) SnapshotFileUrl() string {
	if len(s.SnapshotId) > 0 {
		// append the snapshot id
		return fmt.Sprintf("%s_%s", s.definitionFile, s.SnapshotId)
	}
	return s.definitionFile
}

// keepSnapshotsOfAssertionsNotRun keeps the stored snapshots of a test case that
// --failfast stopped before its snapshot assertions ran, so they are not removed
// from the snapshot file as vanished.
func keepSnapshotsOfAssertionsNotRun(cache *snapshot.Cache, testJob *TestJob, jobResult *results.TestJobResult, failFast bool) {
	if cache == nil || !snapshotAssertionsCutShort(testJob, jobResult, failFast) {
		return
	}
	cache.KeepUncomparedSnapshots(testJob.Name)
}

// snapshotAssertionsCutShort reports whether --failfast stopped the assertions of a
// failed test case while snapshot assertions were left that did not run.
func snapshotAssertionsCutShort(testJob *TestJob, jobResult *results.TestJobResult, failFast bool) bool {
	if !failFast || jobResult == nil || jobResult.Passed || jobResult.Skipped || len(jobResult.AssertsResult) == 0 {
		return false
	}
	ran := make(map[int]bool, len(jobResult.AssertsResult))
	for _, assertResult := range jobResult.AssertsResult {
		ran[assertResult.Index] = true
	}
	for idx, assertion := range testJob.Assertions {
		if assertion == nil || ran[idx] {
			continue
		}
		if assertion.AssertType == "matchSnapshot" || assertion.AssertType == "matchSnapshotRaw" {
			return true
		}
	}
	return false
}
