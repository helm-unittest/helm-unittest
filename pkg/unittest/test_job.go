package unittest

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"helm.sh/helm/v3/pkg/postrender"

	"helm.sh/helm/v4/pkg/cli"
	"helm.sh/helm/v4/pkg/postrenderer"

	"github.com/helm-unittest/helm-unittest/internal/common"
	"github.com/helm-unittest/helm-unittest/pkg/unittest/coverage"
	"github.com/helm-unittest/helm-unittest/pkg/unittest/results"
	"github.com/helm-unittest/helm-unittest/pkg/unittest/snapshot"
	"github.com/helm-unittest/helm-unittest/pkg/unittest/valueutils"
	log "github.com/sirupsen/logrus"

	chartcommon "helm.sh/helm/v4/pkg/chart/common"
	chartcommonutil "helm.sh/helm/v4/pkg/chart/common/util"
	v2chart "helm.sh/helm/v4/pkg/chart/v2"
	v2chartutil "helm.sh/helm/v4/pkg/chart/v2/util"
	v4engine "helm.sh/helm/v4/pkg/engine"
)

const LOG_TEST_JOB = "test-job"

// Split the error into several groups.
// those groups are required to parse the correct value.
// ^.+( |\()(.+):\d+:\d+\)?:(.+:)* (.+)$
// (?mU)^.+(?: |\\()(.+):\\d+:\\d+\\)?:(?:.+:)* (.+)$
// (?mU)^(?:.+: |.+ \()(?:(.+):\d+:\d+).+(?:.+>)*: (.+)$
// (?msU)
//
//	--- m: Multi-line mode. ^ and $ match the start and end of each line.
//	--- s: Dot-all mode. . matches any character, including newline.
//	--- U: Ungreedy mode. Makes quantifiers lazy by default.
const regexPattern string = "(?msU)^(?:.+: |.+ \\()(?:(.+):\\d+:\\d+).+(?:.+>)*: (.+)$"
const regexPathLinePattern string = "^(.+):\\d+:\\d+$"
const fileKeyPrefix = "#### file:"
const yamlFileSeparator = "---\n" + fileKeyPrefix

var (
	regexPostRenderPattern = regexp.MustCompile(fileKeyPrefix + ` (.*)`)
	regexErrorPattern      = regexp.MustCompile(regexPattern)
	regexPathLine          = regexp.MustCompile(regexPathLinePattern)
)

type PostRendererConfig struct {
	Plugin   string   `yaml:"plugin"`
	Cmd      string   `yaml:"cmd"` // Deprecated: use Plugin.
	ArgSlice []string `yaml:"args"`
}

func spliteChartRoutes(routePath string) []string {
	splited := strings.Split(routePath, string(filepath.Separator))
	routes := make([]string, len(splited)/2+1)
	for r := range routes {
		routes[r] = splited[r*2]
	}
	return routes
}

func scopeValuesWithRoutes(routes []string, values map[string]any) map[string]any {
	if len(routes) > 1 {
		newvalues := make(map[string]any)
		if v, ok := values["global"]; ok {
			newvalues["global"] = v
		}
		newvalues[routes[len(routes)-1]] = values
		return scopeValuesWithRoutes(
			routes[:len(routes)-1],
			newvalues,
		)
	}
	return values
}

func parseRenderError(errorMessage string) (string, map[string]string) {
	filePath := ""
	content := map[string]string{
		common.RAW: "",
	}

	result := regexErrorPattern.FindStringSubmatch(errorMessage)

	if len(result) == 3 {
		filePath = result[1]
		// check where or not errorMessage is a multiline error message
		lines := strings.SplitN(errorMessage, "\n", 2)
		if len(lines) > 1 {
			content[common.RAW] = lines[1]
		} else {
			// return error unparsed message
			content[common.RAW] = result[2]
		}
	}

	// Helm v4 can emit multiline template errors where the first line is:
	// "<chart>/<template>.yaml:<line>:<column>"
	if filePath == "" {
		lines := strings.Split(errorMessage, "\n")
		if len(lines) > 0 {
			pathMatch := regexPathLine.FindStringSubmatch(strings.TrimSpace(lines[0]))
			if len(pathMatch) == 2 {
				filePath = pathMatch[1]
				relevantLines := make([]string, 0, len(lines)-1)
				for _, line := range lines[1:] {
					trimmed := strings.TrimSpace(line)
					if trimmed == "" {
						continue
					}
					if strings.HasPrefix(trimmed, "executing \"") {
						continue
					}
					relevantLines = append(relevantLines, trimmed)
				}
				if len(relevantLines) > 0 {
					content[common.RAW] = strings.Join(relevantLines, " ")
				}
			}
		}
	}

	return filePath, content
}

func parseYamlFile(rendered string) ([]common.K8sManifest, error) {
	// Replace --- with ---\n to ensure yaml rendering is parsed correctly/
	rendered = splitterPattern.ReplaceAllString(rendered, "\n---\n")
	decoder := common.YamlNewDecoder(strings.NewReader(rendered))
	parsedYamls := make([]common.K8sManifest, 0)

	for {
		parsedYaml := common.K8sManifest{}
		if err := decoder.Decode(parsedYaml); err != nil {
			if err == io.EOF {
				break
			} else {
				return nil, err
			}
		}

		if len(parsedYaml) > 0 {
			parsedYamls = append(parsedYamls, parsedYaml)
		}
	}

	return parsedYamls, nil
}

func parseTextFile(rendered string) []common.K8sManifest {
	manifests := make([]common.K8sManifest, 0)
	manifest := make(common.K8sManifest)
	manifest[common.RAW] = rendered

	if len(manifest) > 0 {
		manifests = append(manifests, manifest)
	}
	return manifests
}

func writeRenderedOutput(renderPath string, outputOfFiles map[string]string) error {
	if renderPath != "" {
		for file, rendered := range outputOfFiles {
			filePath := filepath.Join(renderPath, file)
			directory := filepath.Dir(filePath)
			if _, dirErr := os.Stat(directory); errors.Is(dirErr, os.ErrNotExist) {
				if createDirErr := os.MkdirAll(directory, 0755); createDirErr != nil {
					return createDirErr
				}
			}
			if createFileErr := os.WriteFile(filePath, []byte(rendered), 0644); createFileErr != nil {
				return createFileErr
			}
		}
	}
	return nil
}

// snapshotComparison is implemented by snapshot.Cache, which stores a comparison
// right away, and by snapshot.Recorder, which buffers it until it is committed.
type snapshotComparison interface {
	Compare(test string, idx uint, content any, optFns ...func(options *snapshot.CacheOptions) error) *snapshot.CompareResult
}

type orderedSnapshotComparer struct {
	target  snapshotComparison
	test    string
	counter uint
}

func (s *orderedSnapshotComparer) CompareToSnapshot(content any, optFns ...func(options *snapshot.CacheOptions) error) *snapshot.CompareResult {
	s.counter++
	return s.target.Compare(s.test, s.counter, content, optFns...)
}

type Capabilities struct {
	MajorVersion string   `yaml:"majorVersion"`
	MinorVersion string   `yaml:"minorVersion"`
	APIVersions  []string `yaml:"apiVersions"`
}

// CapabilitiesFields required to identify where or not the filed is provided, and the value is unset or not
type CapabilitiesFields map[string]any

// TestJob definition of a test, including values and assertions
type TestJob struct {
	Name             string `yaml:"it"`
	Values           []string
	Set              map[string]any
	Template         string
	Templates        []string
	DocumentIndex    *int `yaml:"documentIndex"`
	DocumentIndices  map[string][]int
	DocumentSelector *valueutils.DocumentSelector `yaml:"documentSelector"`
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
	Capabilities       Capabilities       `yaml:"-"`
	CapabilitiesFields CapabilitiesFields `yaml:"capabilities"`
	Assertions         []*Assertion       `yaml:"asserts"`
	Skip               struct {
		Reason string `yaml:"reason"`
	} `yaml:"skip"`
	KubernetesProvider KubernetesFakeClientProvider `yaml:"kubernetesProvider"`
	PostRendererConfig PostRendererConfig           `yaml:"postRenderer"`
	Debug              bool                         `yaml:"debug"`

	// global set values
	globalSet map[string]any
	// route indicate which chart in the dependency hierarchy
	// like "parant-chart", "parent-charts/charts/child-chart"
	chartRoute string
	// where the test suite file located
	definitionFile string
	// list of templates assertion should assert if not specified
	defaultTemplatesToAssert []string
	// list of templates assertion should skip assert
	defaultTemplatesToSkip []string
	// requireSuccess
	requireRenderSuccess bool
	config               TestConfig
}

func (t *TestJob) WithConfig(config TestConfig) {
	t.config = config
}

func (t *TestJob) configOrDefault() TestConfig {
	if t.config.targetChart == nil {
		t.config.targetChart = &v2chart.Chart{
			Metadata: &v2chart.Metadata{},
		}
	}
	if t.config.cache == nil {
		t.config.cache = &snapshot.Cache{}
	}
	return t.config
}

// debugOutput renders the manifests into the text to show when debug is enabled
// on either this test job or its suite, and returns an empty string when it is
// not. The stage argument labels output which is not the final post-rendered
// result; pass "" when it is.
func (t *TestJob) debugOutput(manifestsOfFiles map[string]string, stage string) string {
	if !t.Debug && !t.configOrDefault().debug {
		return ""
	}

	// sort the keys so debug output is stable across runs
	files := make([]string, 0, len(manifestsOfFiles))
	for file := range manifestsOfFiles {
		files = append(files, file)
	}
	sort.Strings(files)

	label := "file"
	if stage != "" {
		label = fmt.Sprintf("file (%s)", stage)
	}
	var output strings.Builder
	for _, file := range files {
		fmt.Fprintf(&output, "#### %s: %s\n", label, file)
		fmt.Fprintln(&output, manifestsOfFiles[file])
	}
	return output.String()
}

// RunV4 render the chart and validate it with assertions in TestJob.
func (t *TestJob) RunV4(
	result *results.TestJobResult,
) *results.TestJobResult {
	startTestRun := time.Now()
	log.WithField(LOG_TEST_JOB, "run-v4").Debug("job name ", t.Name)
	t.determineRenderSuccess()
	result.DisplayName = t.Name
	userValues, err := t.getUserValues()
	if err != nil {
		result.ExecError = err
		return result
	}

	outputOfFiles, renderSucceed, renderError := t.renderv2chart([]byte(userValues))
	writeError := writeRenderedOutput(t.configOrDefault().renderPath, outputOfFiles)
	if writeError != nil {
		result.ExecError = writeError
		return result
	}

	if renderError != nil {
		result.ExecError = renderError
		// Continue to enable matching error via failedTemplate assert
	}

	postRenderedManifestsOfFiles, didPostRender, err := t.postRender(outputOfFiles)
	if err != nil {
		// the chart itself rendered, so still show that output when debugging
		result.DebugOutput = t.debugOutput(outputOfFiles, "pre-post-render")
		result.ExecError = err
		return result
	}

	result.DebugOutput = t.debugOutput(postRenderedManifestsOfFiles, "")

	manifestsOfFiles, err := t.parseManifestsFromOutputOfFiles(postRenderedManifestsOfFiles, renderSucceed)
	if err != nil {
		result.ExecError = err
		return result
	}
	t.polishAssertionsTemplate(t.configOrDefault().targetChart.Name(), outputOfFiles)

	if t.Skip.Reason != "" {
		result.Duration = time.Since(startTestRun)
		result.Skipped = true
		return result
	}

	var snapshotTarget snapshotComparison = t.configOrDefault().cache
	if recorder := t.configOrDefault().snapshotRecorder; recorder != nil {
		snapshotTarget = recorder
	}
	snapshotComparer := &orderedSnapshotComparer{target: snapshotTarget, test: t.Name}

	assertionsConfig := AssertionConfig{
		templatesResult:        manifestsOfFiles,
		snapshotComparer:       snapshotComparer,
		renderSucceed:          renderSucceed,
		failFast:               t.configOrDefault().failFast,
		didPostRender:          didPostRender,
		renderError:            renderError,
		isSkipEmptyTemplate:    t.configOrDefault().isSkipEmptyTemplate,
		isSkipSchemaValidation: t.configOrDefault().isSkipSchemaValidation,
	}

	result.Passed, result.AssertsResult = t.runAssertions(assertionsConfig)

	// When all assertions are skipped, we consider the test job as skipped.
	if len(result.AssertsResult) > 0 {
		result.Skipped = true
		for _, assertResult := range result.AssertsResult {
			if !assertResult.Skipped {
				result.Skipped = false
				break
			}
		}
	}

	// Coverage is a side activity: failures are logged, never fail the user's test.
	if tracker := t.configOrDefault().coverageTracker; tracker != nil {
		if covOutput, covErr := t.renderForCoverage([]byte(userValues), tracker); covErr != nil {
			log.WithField(LOG_TEST_JOB, "coverage-render").Warnf("coverage render failed for job %q: %v", t.Name, covErr)
		} else {
			tracker.Absorb(covOutput)
		}
	}

	result.Duration = time.Since(startTestRun)
	return result
}

// renderForCoverage re-renders the job through the instrumented chart so covprobe calls fire. The returned map is only scanned for the Rendered flag and is otherwise discarded.
func (t *TestJob) renderForCoverage(userValues []byte, tracker *coverage.Tracker) (map[string]string, error) {
	if tracker == nil {
		return nil, nil
	}
	sharedInstrumented := tracker.InstrumentedChart()
	if sharedInstrumented == nil {
		return nil, nil
	}
	// Deep-copy first: prepareRender's mutations (ProcessDependencies subchart pruning, ModifyChartMetadata) would otherwise corrupt the tracker's shared instrumented chart for later jobs.
	instrumented := FullCopyV2Chart(t.chartRoute, sharedInstrumented.Name(), sharedInstrumented)

	vals, filtered, err := t.prepareRender(userValues, instrumented)
	if err != nil {
		return nil, err
	}

	funcs := tracker.ProbeFuncMap()
	if len(t.KubernetesProvider.Objects) > 0 {
		funcs["lookup"] = coverageLookupFunc(&t.KubernetesProvider)
	}

	return v4engine.Engine{CustomTemplateFuncs: funcs}.RenderWithContext(context.Background(), filtered, vals)
}

// prepareRender resolves values and dependencies and returns the chart
// filtered down to the templates this job renders. Shared by the primary
// and coverage render paths; only the engine invocation differs.
func (t *TestJob) prepareRender(userValues []byte, chart *v2chart.Chart) (chartcommon.Values, *v2chart.Chart, error) {
	values, err := chartcommon.ReadValues(userValues)
	if err != nil {
		return nil, nil, err
	}
	options := *t.releaseV4Option()
	if t.Release.Name != "" {
		if err := v2chartutil.ValidateReleaseName(t.Release.Name); err != nil {
			return nil, nil, err
		}
	}

	if err := v2chartutil.ProcessDependencies(chart, values); err != nil {
		return nil, nil, err
	}

	vals, err := chartcommonutil.ToRenderValuesWithSchemaValidation(chart, values.AsMap(), options, t.capabilitiesV4(), t.configOrDefault().isSkipSchemaValidation)
	if err != nil {
		return nil, nil, err
	}

	// When defaultTemplatesToAssert is empty, ensure all templates will be validated.
	if len(t.defaultTemplatesToAssert) == 0 {
		t.defaultTemplatesToAssert = []string{multiWildcard}
	}

	t.ModifyChartMetadata(chart)
	filtered := CopyV2Chart(t.chartRoute, chart.Name(), t.defaultTemplatesToAssert, t.defaultTemplatesToSkip, chart)
	return vals, filtered, nil
}

// liberally borrows from helm-template
func (t *TestJob) getUserValues() (string, error) {
	base := map[string]any{}
	routes := spliteChartRoutes(t.chartRoute)

	// Load and merge values files.
	for _, specifiedPath := range t.Values {
		value := map[string]any{}
		var valueFilePath string
		if filepath.IsAbs(specifiedPath) {
			valueFilePath = specifiedPath
		} else {
			valueFilePath = filepath.Join(filepath.Dir(t.definitionFile), specifiedPath)
		}

		byteArray, err := os.ReadFile(valueFilePath)
		if err != nil {
			return "", err
		}

		if err := common.YmlUnmarshalValues(string(byteArray), &value); err != nil {
			return "", fmt.Errorf("failed to parse %s: %s", specifiedPath, err)
		}

		base = chartcommonutil.MergeTables(scopeValuesWithRoutes(routes, value), base)
	}

	// Merge global set values before merging the other set values
	for path, values := range t.globalSet {
		setMap, err := valueutils.BuildValueOfSetPath(values, path)
		if err != nil {
			return "", err
		}

		base = chartcommonutil.MergeTables(scopeValuesWithRoutes(routes, setMap), base)
	}

	for path, values := range t.Set {
		setMap, err := valueutils.BuildValueOfSetPath(values, path)
		if err != nil {
			return "", err
		}

		base = chartcommonutil.MergeTables(scopeValuesWithRoutes(routes, setMap), base)
	}
	log.WithField(LOG_TEST_JOB, "get-user-values").Debug("values ", base)
	return common.YmlMarshall(base)
}

// render the chart and return result map
func (t *TestJob) renderv2chart(userValues []byte) (map[string]string, bool, error) {
	vals, filteredChart, err := t.prepareRender(userValues, t.configOrDefault().targetChart)
	if err != nil {
		return nil, false, err
	}

	var outputOfFiles map[string]string
	if len(t.KubernetesProvider.Objects) > 0 {
		outputOfFiles, err = v4engine.RenderWithClientProvider(filteredChart, vals, &t.KubernetesProvider)
	} else {
		outputOfFiles, err = v4engine.Render(filteredChart, vals)
	}

	var renderSucceed bool
	outputOfFiles, renderSucceed, err = t.translateErrorToOutputFiles(err, outputOfFiles)
	log.WithField(LOG_TEST_JOB, "render-v2-chart").Debug("outputOfFiles:", outputOfFiles, "renderSucceed:", renderSucceed, "err:", err)
	if err != nil {
		return nil, false, err
	}
	return outputOfFiles, renderSucceed, nil
}

// MergeAndPostRenderUsingPlugin merge the map into a single file, post-render it using the helm 4 plugin, and split it out again
func MergeAndPostRenderUsingPlugin(renderedManifestsMap map[string]string, postRenderer postrenderer.PostRenderer) (*bytes.Buffer, error) {
	renderedManifests := orderAndStringifyRenderedManifests(renderedManifestsMap)
	var modifiedManifests *bytes.Buffer

	modifiedManifests, err := postRenderer.Run(&renderedManifests)
	if err != nil {
		return nil, fmt.Errorf("post-render failed: %w", err)
	}
	renderedManifests = *modifiedManifests

	return &renderedManifests, nil
}

// MergeAndPostRenderUsingExec merge the map into a single file, post-render it using the helm 3 external command, and split it out again
func MergeAndPostRenderUsingExec(renderedManifestsMap map[string]string, postRenderer postrender.PostRenderer) (*bytes.Buffer, error) {
	renderedManifests := orderAndStringifyRenderedManifests(renderedManifestsMap)
	var modifiedManifests *bytes.Buffer

	modifiedManifests, err := postRenderer.Run(&renderedManifests)
	if err != nil {
		return nil, fmt.Errorf("post-render failed: %w", err)
	}
	renderedManifests = *modifiedManifests

	return &renderedManifests, nil
}

func SplitManifests(renderedManifests *bytes.Buffer) map[string]string {
	postRenderedManifestsString := renderedManifests.String()

	postRenderedManifestsMap := make(map[string]string)

	fileBlocks := common.SplitBefore(postRenderedManifestsString, yamlFileSeparator)

	var foundMatch = false
	for _, block := range fileBlocks {

		if block == "" {
			continue
		}

		match := regexPostRenderPattern.FindStringSubmatch(block)

		// if match is nil, len(match) is zero
		if len(match) < 2 {
			continue
		}

		key := match[1]
		manifest := strings.TrimPrefix(block, fmt.Sprintf("---\n%s\n", match[0]))
		postRenderedManifestsMap[key] = manifest

		foundMatch = true
	}

	if !foundMatch {
		// if we can't do our silly comment identification (like if the post processor doesn't retain the comments)
		// we do our best by reading the whole file as one object.  should be referenceable by DocumentIndex, etc.
		// not our job to keep the order consistent, though.  the post-renderer should.
		postRenderedManifestsMap["manifest.yaml"] = postRenderedManifestsString

		// TODO:  what if the post renderer contains *some* net new manifests but not all?  the new manifests would get
		// gobbled into whichever file is currently open on stdin.  this'll be an edge case we will need to be aware of
		// but it should at least be consistent enough to assert on if our post-renderer returns consistent values.
		// I'm not sure we can do much better with the information at hand.
	}

	return postRenderedManifestsMap
}

func orderAndStringifyRenderedManifests(renderedManifestsMap map[string]string) bytes.Buffer {
	var renderedManifests bytes.Buffer

	// stable iteration order
	orderedManifests := make([]string, 0, len(renderedManifestsMap))
	for k := range renderedManifestsMap {
		orderedManifests = append(orderedManifests, k)
	}
	sort.Strings(orderedManifests)

	for _, key := range orderedManifests {
		manifest := renderedManifestsMap[key]
		renderedManifests.WriteString(yamlFileSeparator + " " + key + "\n")
		renderedManifests.WriteString(strings.TrimSpace(manifest) + "\n")
	}
	return renderedManifests
}

func (t *TestJob) postRender(renderedManifestsMap map[string]string) (map[string]string, bool, error) {
	var cfg PostRendererConfig
	var renderedManifests *bytes.Buffer

	// use job-level post-renderer if it exists; else try suite; else return what we were passed as input
	if t.PostRendererConfig.Plugin != "" || t.PostRendererConfig.Cmd != "" {
		cfg = t.PostRendererConfig
	} else if t.configOrDefault().postRenderer.Plugin != "" || t.configOrDefault().postRenderer.Cmd != "" {
		cfg = t.configOrDefault().postRenderer
	} else {
		return renderedManifestsMap, false, nil
	}

	if cfg.Cmd != "" && cfg.Plugin != "" {
		return nil, true, fmt.Errorf("postRenderer.cmd and postRenderer.plugin are mutually exclusive")
	}

	if cfg.Cmd != "" {
		postRenderer, err := postrender.NewExec(cfg.Cmd, cfg.ArgSlice...)
		if err != nil {
			return nil, true, err
		}

		renderedManifests, err = MergeAndPostRenderUsingExec(renderedManifestsMap, postRenderer)
		if err != nil {
			return nil, true, err
		}
	}

	if cfg.Plugin != "" {
		postRenderer, err := postrenderer.NewPostRendererPlugin(cli.New(), cfg.Plugin, cfg.ArgSlice...)
		if err != nil {
			return nil, true, err
		}

		renderedManifests, err = MergeAndPostRenderUsingPlugin(renderedManifestsMap, postRenderer)
		if err != nil {
			return nil, true, err
		}
	}

	postRenderedManifestsMap := SplitManifests(renderedManifests)
	return postRenderedManifestsMap, true, nil
}

// When rendering failed, due to fail or required,
// make sure to translate the error to outputOfFiles.
func (t *TestJob) translateErrorToOutputFiles(err error, outputOfFiles map[string]string) (map[string]string, bool, error) {
	renderSucceed := true
	if err != nil {
		renderSucceed = false
		// When no failed assertion is set, the error can be send directly as a failure.
		if t.requireRenderSuccess {
			return nil, renderSucceed, err
		}

		// Parse the error and create an outputFile
		filePath, content := parseRenderError(err.Error())
		// If error not parsed well, rethrow as normal.
		if filePath == "" && len(content[common.RAW]) == 0 {
			return nil, renderSucceed, err
		}

		// If error, validate if template error occurred
		if strings.HasPrefix(filepath.Base(filePath), "_") {
			for _, fileName := range t.defaultTemplatesToAssert {
				selectedTemplateName := filepath.ToSlash(filepath.Join(t.chartRoute, getTemplateFileName(fileName)))
				outputOfFiles[selectedTemplateName] = common.TrustedMarshalYAML(content)
			}
		} else {
			outputOfFiles[filePath] = common.TrustedMarshalYAML(content)
		}
	}

	return outputOfFiles, renderSucceed, nil
}

// get chartutil.ReleaseOptions ready for render
func (t *TestJob) releaseV4Option() *chartcommon.ReleaseOptions {
	options := chartcommon.ReleaseOptions{
		Name:      "RELEASE-NAME",
		Namespace: "NAMESPACE",
		Revision:  t.Release.Revision,
		IsInstall: !t.Release.IsUpgrade,
		IsUpgrade: t.Release.IsUpgrade,
	}
	if t.Release.Name != "" {
		options.Name = t.Release.Name
	}
	if t.Release.Namespace != "" {
		options.Namespace = t.Release.Namespace
	}
	return &options
}

// capabilitiesV4 chartutil.Capabilities ready for render
// function returns a chartcommon.Capabilities struct based on the TestJob's capabilities.
// It overrides the KubeVersion field if majorVersion or minorVersion are set
func (t *TestJob) capabilitiesV4() *chartcommon.Capabilities {
	// Copy the shared global so we never mutate chartcommon.DefaultCapabilities
	// (a data race under parallel runs). APIVersions is fully replaced below,
	// so the shallow copy of that slice is never observed.
	capabilities := chartcommon.DefaultCapabilities.Copy()

	majorVersion := cmp.Or(t.Capabilities.MajorVersion, capabilities.KubeVersion.Major)
	minorVersion := cmp.Or(t.Capabilities.MinorVersion, capabilities.KubeVersion.Minor)

	capabilities.KubeVersion = chartcommon.KubeVersion{
		Version: fmt.Sprintf("v%s.%s.0", majorVersion, minorVersion),
		Major:   majorVersion,
		Minor:   minorVersion,
	}

	capabilities.APIVersions = chartcommon.VersionSet(t.Capabilities.APIVersions)

	return capabilities
}

// parse rendered manifest if it's yaml
func (t *TestJob) parseManifestsFromOutputOfFiles(outputOfFiles map[string]string, renderSucceed bool) (
	map[string][]common.K8sManifest,
	error,
) {
	manifestsOfFiles := make(map[string][]common.K8sManifest)

	// Include CRDs if configured (mirrors helm template --include-crds behavior)
	if t.configOrDefault().includeCrds {
		for _, crd := range t.configOrDefault().targetChart.CRDObjects() {
			// crd.Filename already includes the chart name prefix (e.g., "chart/crds/mycrd.yaml")
			file := filepath.ToSlash(crd.Filename)
			manifest, err := parseYamlFile(string(crd.File.Data))
			if err != nil {
				return nil, err
			}
			manifestsOfFiles[file] = manifest
		}
	}

	for file, rendered := range outputOfFiles {
		if !strings.HasPrefix(file, t.configOrDefault().targetChart.Name()) {
			file = filepath.ToSlash(filepath.Join(t.configOrDefault().targetChart.Name(), file))
		}

		fileExtension := filepath.Ext(file)

		if !renderSucceed {
			// RenderSucceed is false, the manifest is already yaml parsed.
			// so we ensure the extension is .yaml
			fileExtension = ".yaml"
		}

		switch fileExtension {
		case ".yaml", ".yml", ".tpl":
			manifest, err := parseYamlFile(rendered)
			if err != nil {
				return nil, err
			}
			manifestsOfFiles[file] = manifest
		case ".txt":
			manifestsOfFiles[file] = parseTextFile(rendered)
		}
	}

	return manifestsOfFiles, nil
}

// run Assert of all assertions of test
func (t *TestJob) runAssertions(
	cfg AssertionConfig,
) (bool, []*results.AssertionResult) {
	testPass := false
	assertsResult := make([]*results.AssertionResult, 0)

	for idx, assertion := range t.Assertions {
		if assertion == nil {
			continue
		}

		assertion.WithConfig(cfg)
		result := assertion.Assert(
			&results.AssertionResult{Index: idx},
		)

		if result.Skipped {
			testPass = true
		}

		assertsResult = append(assertsResult, result)

		if idx == 0 {
			testPass = result.Passed
		}

		testPass = testPass && result.Passed

		if !testPass && cfg.failFast {
			break
		}
	}
	return testPass, assertsResult
}

// determine if the success for rendering is required,
// to return an errorCode direct.
func (t *TestJob) determineRenderSuccess() {
	t.requireRenderSuccess = true

	for _, assertion := range t.Assertions {
		if assertion != nil {
			t.requireRenderSuccess = t.requireRenderSuccess && assertion.requireRenderSuccess
		}
	}
}

// add prefix to Assertion.Template
func (t *TestJob) polishAssertionsTemplate(targetChartName string, outputOfFiles map[string]string) {
	if t.chartRoute == "" {
		t.chartRoute = targetChartName
	}

	for _, assertion := range t.Assertions {
		if assertion == nil {
			continue
		}

		t.updateAssertionDocumentFilters(assertion)
		templatesToAssert, prefixedChartsNameFiles := t.determineTemplatesToAssert(assertion, outputOfFiles)
		assertion.defaultTemplates = t.prefixTemplatesToAssert(templatesToAssert, prefixedChartsNameFiles)
	}
}

func (t *TestJob) updateAssertionDocumentFilters(assertion *Assertion) {
	if t.DocumentIndex != nil {
		assertion.DocumentIndex = *t.DocumentIndex
	}
	if assertion.DocumentSelector == nil {
		assertion.DocumentSelector = t.DocumentSelector
	}
}

func (t *TestJob) determineTemplatesToAssert(assertion *Assertion, outputOfFiles map[string]string) ([]string, bool) {
	if assertion.Template != "" {
		return []string{assertion.Template}, false
	}

	if len(t.Templates) > 0 {
		return t.Templates, false
	}

	if t.Template == "" {
		return t.resolveDefaultTemplatesToAssert(outputOfFiles)
	}

	return []string{t.Template}, false
}

func (t *TestJob) resolveDefaultTemplatesToAssert(outputOfFiles map[string]string) ([]string, bool) {
	defaultTemplatesPath := make([]string, 0)
	resetAsserts := false

	for _, template := range t.defaultTemplatesToAssert {
		if strings.Contains(template, "*") {
			resetAsserts = true
			break
		}
	}

	if resetAsserts {
		for template := range outputOfFiles {
			defaultTemplatesPath = append(defaultTemplatesPath, template)
		}
		// Include CRD files when includeCrds is enabled
		if t.configOrDefault().includeCrds {
			for _, crd := range t.configOrDefault().targetChart.CRDObjects() {
				defaultTemplatesPath = append(defaultTemplatesPath, filepath.ToSlash(crd.Filename))
			}
		}
	} else {
		defaultTemplatesPath = t.defaultTemplatesToAssert
	}

	return defaultTemplatesPath, resetAsserts
}

func (t *TestJob) prefixTemplatesToAssert(templatesToAssert []string, prefixedChartsNameFiles bool) []string {
	templatesPath := make([]string, 0)

	if !prefixedChartsNameFiles {
		for _, template := range templatesToAssert {
			templatePath := filepath.ToSlash(filepath.Join(t.chartRoute, getTemplateFileName(template)))
			templatesPath = append(templatesPath, templatePath)
		}
	} else {
		templatesPath = templatesToAssert
	}

	return templatesPath
}

// ModifyChartMetadata overrides the metadata of a Helm chart based on the values
// provided in the TestJob. If a chart version is set in the TestJob (t.Chart.Version),
// it updates the target chart's version and also propagates the same version to all
// chart dependencies. Similarly, if an appVersion is set (t.Chart.AppVersion),
// it updates the target chart's appVersion and also propagates it to all dependencies.
func (t *TestJob) ModifyChartMetadata(targetChart *v2chart.Chart) {
	targetChart.Metadata.Version = cmp.Or(t.Chart.Version, targetChart.Metadata.Version)
	targetChart.Metadata.AppVersion = cmp.Or(t.Chart.AppVersion, targetChart.Metadata.AppVersion)

	updateMetadata := func(version, appVersion string) {
		for _, dependency := range targetChart.Dependencies() {
			dependency.Metadata.Version = cmp.Or(version, dependency.Metadata.Version)
			dependency.Metadata.AppVersion = cmp.Or(appVersion, dependency.Metadata.AppVersion)
		}
	}
	updateMetadata(t.Chart.Version, t.Chart.AppVersion)
}

// SetCapabilities populates the Capabilities struct with values from CapabilitiesFields.
// It extracts majorVersion, minorVersion, and apiVersions fields and sets the corresponding
// fields in Capabilities. If apiVersions is nil, it sets APIVersions to nil. If it's a slice,
// it appends string values to APIVersions.
func (t *TestJob) SetCapabilities() {
	if val, ok := t.CapabilitiesFields["majorVersion"]; ok {
		t.Capabilities.MajorVersion = convertIToString(val)
	}
	if val, ok := t.CapabilitiesFields["minorVersion"]; ok {
		t.Capabilities.MinorVersion = convertIToString(val)
	}
	if val, ok := t.CapabilitiesFields["apiVersions"]; ok {
		switch v := val.(type) {
		case []any:
			t.Capabilities.APIVersions = make([]string, 0, len(v)) // optimize slice allocation
			for _, item := range v {
				if str, ok := item.(string); ok {
					t.Capabilities.APIVersions = append(t.Capabilities.APIVersions, str)
				}
			}
		case nil:
		default:
			// key capabilities.apiVersions exists but is unset
			t.Capabilities.APIVersions = nil
		}
	} else {
		// APIVersions not set on test level
		t.Capabilities.APIVersions = make([]string, 0)
	}
}

// ConvertIToString The convertToString function takes an interface{} value as input and returns a string representation of it.
// If the input value is nil, it returns an empty string.
func convertIToString(val any) string {
	if val == nil {
		return ""
	}
	switch v := val.(type) {
	case string:
		return v
	case int, int8, int16, int32, int64:
		return fmt.Sprintf("%d", val)
	default:
		return ""
	}
}
