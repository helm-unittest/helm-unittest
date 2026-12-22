package unittest_test

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"testing"
	"time"

	"github.com/bradleyjkemp/cupaloy/v2"
	"github.com/helm-unittest/helm-unittest/internal/common"
	. "github.com/helm-unittest/helm-unittest/pkg/unittest"
	"github.com/helm-unittest/helm-unittest/pkg/unittest/results"
	"github.com/helm-unittest/helm-unittest/pkg/unittest/snapshot"
	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	v2chart "helm.sh/helm/v4/pkg/chart/v2"
	v2loader "helm.sh/helm/v4/pkg/chart/v2/loader"
)

// Most used test files
const testSuiteTests string = "_suite_tests"

const testValuesFiles = "../../test/data/services_values.yaml"
const testExternalValuesFiles = "../../test/data/external/ns_values.yaml"
const testExternalSubTestFiles = "../../test/data/external/*.yaml"
const testExternalTestFiles = "../../test/data/external/tests/*.yaml"
const testTestFiles string = "tests/*_test.yaml"
const testTestFailedFiles string = "tests_failed/*_test.yaml"

const testV4InvalidBasicChart string = "../../test/data/v3/invalidbasic"
const testV4BasicChart string = "../../test/data/v3/basic"
const testV4FullSnapshotChart string = "../../test/data/v3/full-snapshot"
const testV4WithSubChart string = "../../test/data/v3/with-subchart"
const testV4WithSubFolderChart string = "../../test/data/v3/with-subfolder"
const testV4WithSubSubFolderChart string = "../../test/data/v3/with-subsubcharts"
const testV4WithFilesChart string = "../../test/data/v3/with-files"
const testV4WithFailingTemplateChart string = "../../test/data/v3/failing-template"
const testV4WithSchemaChart string = "../../test/data/v3/with-schema"
const testV4WithPackagedChart string = "../../test/data/v3/with-packaged-0.1.0.tgz"
const testV4WithPackagedSubChart string = "../../test/data/v3/with-subchart/charts/postgresql-0.8.3.tgz"
const testV4GlobalDoubleChart string = "../../test/data/v3/global-double-setting"
const testV4WithHelmTestsChart string = "../../test/data/v3/with-helm-tests"
const testV4WitSamenameSubSubChart string = "../../test/data/v3/with-samenamesubsubcharts"
const testV4WithDocumentSelectorChart string = "../../test/data/v3/with-document-select"
const testV4WithFakeK8sClientChart string = "../../test/data/v3/with-k8s-fake-client"
const testV4WithPostRendererChart string = "../../test/data/v3/with-post-renderer"
const testV4WithDisabledSubChartOnConditionChart string = "../../test/data/v3/with-disabled-subchart-on-condition"
const testV4WithDisabledSubChartOnTagsChart string = "../../test/data/v3/with-disabled-subchart-on-tags"
const testHelmPluginsDir string = "../../test/data/helmplugins"
const testV4ParallelMultiSuiteChart string = "../../test/data/v3/parallel-multisuite"
const testV4ParseStructuredChart string = "../../test/data/v3/parse-structured"

var tmpdir, _ = os.MkdirTemp("", testSuiteTests)

func setPostRendererPluginEnv(t *testing.T) {
	t.Helper()
	t.Setenv("HELM_PLUGINS", testHelmPluginsDir)
}

func makeTestSuiteResultSnapshotable(result *results.TestSuiteResult) *results.TestSuiteResult {

	for _, test := range result.TestsResult {
		test.Duration, _ = time.ParseDuration("0s")
	}

	return result
}

func validateTestResultAndSnapshots(
	t *testing.T,
	suiteResult *results.TestSuiteResult,
	succeed bool,
	displayName string,
	testResultCount int,
	snapshotCreateCount, snapshotTotalCount, snapshotFailedCount, snapshotVanishedCount uint) {

	a := assert.New(t)
	cupaloy.SnapshotT(t, makeTestSuiteResultSnapshotable(suiteResult))

	a.Equal(succeed, suiteResult.Passed)
	a.Nil(suiteResult.ExecError)
	a.Equal(testResultCount, len(suiteResult.TestsResult))
	a.Equal(displayName, suiteResult.DisplayName)

	a.Equal(snapshotCreateCount, suiteResult.SnapshotCounting.Created)
	a.Equal(snapshotTotalCount, suiteResult.SnapshotCounting.Total)
	a.Equal(snapshotFailedCount, suiteResult.SnapshotCounting.Failed)
	a.Equal(snapshotVanishedCount, suiteResult.SnapshotCounting.Vanished)
}

// Helper metheod for the render process
func getExpectedRenderedTestSuites(customSnapshotIds bool, t *testing.T) map[string]*TestSuite {
	// multiple_suites_snapshot.yaml assertions
	createSnapshotTestYaml := func(env string) string {
		return fmt.Sprintf(`
it: manifest should match snapshot
set:
    env: %s
asserts:
    - matchSnapshot: {}`, env)
	}
	snapshotDevTest := TestJob{}
	common.YmlUnmarshalTestHelper(createSnapshotTestYaml("dev"), &snapshotDevTest, t)
	snapshotProdTest := TestJob{}
	common.YmlUnmarshalTestHelper(createSnapshotTestYaml("prod"), &snapshotProdTest, t)
	// multiple_test_suites.yaml assertions
	crateMultipleTestSuitesYaml := func(env string) string {
		return fmt.Sprintf(`
it: validate base64 encoded value
set:
    postgresql:
      postgresPassword: %s
    another-postgresql:
      postgresPassword: password
asserts:
    - isKind:
        of: Secret
    - hasDocuments:
        count: 1
    - equal:
        path: data.postgres-password
        value: %s
        decodeBase64: true`, env, env)
	}
	multipleTestSuitesDevTest := TestJob{}
	common.YmlUnmarshalTestHelper(crateMultipleTestSuitesYaml("dev"), &multipleTestSuitesDevTest, t)
	multipleTestSuitesProdTest := TestJob{}
	common.YmlUnmarshalTestHelper(crateMultipleTestSuitesYaml("prod"), &multipleTestSuitesProdTest, t)
	// multiple_tests_test.yaml assertions
	var secretNameEqualsYaml = func(env string) string {
		return fmt.Sprintf(`
it: should set tls in for %s
set:
    ingress.enabled: true
    ingress.tls:
      - secretName: %s-my-tls-secret
asserts:
    - equal:
        path: spec.tls
        value:
          - secretName: %s-my-tls-secret`, env, env, env)
	}
	multipleTestsDevTest := TestJob{}
	common.YmlUnmarshalTestHelper(secretNameEqualsYaml("dev"), &multipleTestsDevTest, t)
	multipleTestsProdTest := TestJob{}
	common.YmlUnmarshalTestHelper(secretNameEqualsYaml("prod"), &multipleTestsProdTest, t)
	const multipleTestsFirstTestYaml = `
it: should render nothing if not enabled
asserts:
    - hasDocuments:
        count: 0`
	multipleTestsFirstTest := TestJob{}
	common.YmlUnmarshalTestHelper(multipleTestsFirstTestYaml, &multipleTestsFirstTest, t)

	// Set up snapshotId values
	// Note, this is completely based on the order of the yaml in a single suite template file
	var (
		multipleTestSuiteDevSnapshotId       string
		multipleTestSuiteProdSnapshotId      string
		multipleSuiteSnapshotsDevSnapshotId  string
		multipleSuiteSnapshotsProdSnapshotId string
		multipleTestsSnapshotId              string
	)
	if customSnapshotIds {
		multipleTestSuiteDevSnapshotId = "dev"
		multipleTestSuiteProdSnapshotId = "prod"
		multipleSuiteSnapshotsDevSnapshotId = "dev"
		multipleSuiteSnapshotsProdSnapshotId = "prod"
		multipleTestsSnapshotId = "all"
	} else {
		multipleTestSuiteDevSnapshotId = "0"
		multipleTestSuiteProdSnapshotId = "1"
		multipleSuiteSnapshotsDevSnapshotId = "0"
		multipleSuiteSnapshotsProdSnapshotId = "1"
		multipleTestsSnapshotId = "0"
	}

	return map[string]*TestSuite{
		"multiple test suites dev": {
			Templates:  []string{"charts/postgresql/templates/secrets.yaml"},
			SnapshotId: multipleTestSuiteDevSnapshotId,
			Tests: []*TestJob{
				&multipleTestSuitesDevTest,
			},
		},
		"multiple test suites prod": {
			Templates:  []string{"charts/postgresql/templates/secrets.yaml"},
			SnapshotId: multipleTestSuiteProdSnapshotId,
			Tests: []*TestJob{
				&multipleTestSuitesProdTest,
			},
		},
		"multiple test suites snapshot dev": {
			Templates:  []string{"templates/service.yaml"},
			SnapshotId: multipleSuiteSnapshotsDevSnapshotId,
			Tests: []*TestJob{
				&snapshotDevTest,
			},
		},
		"multiple test suites snapshot prod": {
			Templates:  []string{"templates/service.yaml"},
			SnapshotId: multipleSuiteSnapshotsProdSnapshotId,
			Tests: []*TestJob{
				&snapshotProdTest,
			},
		},
		"multiple tests": {
			Templates:  []string{"templates/ingress.yaml"},
			SnapshotId: multipleTestsSnapshotId,
			Tests: []*TestJob{
				&multipleTestsFirstTest,
				&multipleTestsDevTest,
				&multipleTestsProdTest,
			},
		},
	}
}

func TestV4ParseTestSuite_FileNotExist(t *testing.T) {
	_, err := ParseTestSuiteFile("../../test/data/v3/invalidbasic/tests/deployment.yaml", "basic", false, []string{})
	assert.Error(t, err)
}

func TestV4ParseTestSuiteUnstrictFileOk(t *testing.T) {
	a := assert.New(t)
	suites, err := ParseTestSuiteFile("../../test/data/v3/invalidbasic/tests/deployment_test.yaml", "basic", false, []string{})

	a.NoError(err)
	a.Len(suites, 2)
	for _, suite := range suites {
		a.Equal("test deployment", suite.Name)
		a.Equal([]string{"templates/deployment.yaml"}, suite.Templates)
		a.Equal("should pass all kinds of assertion", suite.Tests[0].Name)
	}
}

func TestV4ParseTestSuiteUnstrictNoTestsFileFail(t *testing.T) {
	a := assert.New(t)
	suites, err := ParseTestSuiteFile("../../test/data/v3/invalidbasic/tests/deployment_notests_test.yaml", "basic", false, []string{})

	a.Error(err)
	a.EqualError(err, "no tests found")
	a.Len(suites, 1)
	for _, suite := range suites {
		a.Equal("test deployment", suite.Name)
		a.Equal([]string{"templates/deployment.yaml"}, suite.Templates)
	}
}

func TestV4ParseTestSuiteUnstrictNoAssertsFileFail(t *testing.T) {
	a := assert.New(t)
	suites, err := ParseTestSuiteFile("../../test/data/v3/invalidbasic/tests/deployment_noasserts_test.yaml", "basic", false, []string{})

	a.Error(err)
	a.EqualError(err, "no asserts found")
	a.Len(suites, 1)
	for _, suite := range suites {
		a.Equal("test deployment", suite.Name)
		a.Equal([]string{"templates/deployment.yaml"}, suite.Templates)
		a.Equal("should pass all kinds of assertion", suite.Tests[0].Name)
	}
}

func TestV4ParseTestSuiteStrictFileError(t *testing.T) {
	a := assert.New(t)
	suites, err := ParseTestSuiteFile("../../test/data/v3/invalidbasic/tests/deployment_test.yaml", "basic", true, []string{})

	a.Error(err)
	a.EqualError(err, "yaml: unmarshal errors:\n  line 6: field documents not found in type unittest.TestJob")
	a.Len(suites, 2)
	for _, suite := range suites {
		a.Equal("test deployment", suite.Name)
		a.Equal([]string{"templates/deployment.yaml"}, suite.Templates)
		a.Equal("should pass all kinds of assertion", suite.Tests[0].Name)
	}
}

func TestV4ParseTestSuiteFileOk(t *testing.T) {
	a := assert.New(t)
	suites, err := ParseTestSuiteFile("../../test/data/v3/basic/tests/deployment_test.yaml", "basic", true, []string{})

	a.NoError(err)
	for _, suite := range suites {
		a.Equal(suite.Name, "test deployment")
		a.Equal(suite.Templates, []string{"templates/configmap.yaml", "templates/deployment.yaml"})
		a.Equal(suite.Tests[0].Name, "should pass all kinds of assertion")
	}
}

func TestV4ParseTestSuiteFileWithOverrideValuesOk(t *testing.T) {
	a := assert.New(t)
	suites, err := ParseTestSuiteFile("../../test/data/v3/basic/tests/deployment_test.yaml", "basic", true, []string{testValuesFiles})

	a.NoError(err)
	for _, suite := range suites {
		a.Equal("test deployment", suite.Name)
		a.Equal([]string{"templates/configmap.yaml", "templates/deployment.yaml"}, suite.Templates)
		a.Equal("should pass all kinds of assertion", suite.Tests[0].Name)
		a.Equal(1, len(suite.Values)) // Expect services_values.yaml
	}
}

func TestV4RenderSuitesUnstrictFileOk(t *testing.T) {
	a := assert.New(t)
	suites, err := RenderTestSuiteFiles("../../test/data/v3/with-helm-tests/tests-chart", "basic", false, []string{}, map[string]any{
		"unexpectedField": false,
	})

	a.NoError(err)

	expectedSuites := getExpectedRenderedTestSuites(false, t)

	for _, suite := range suites {
		a.Contains(expectedSuites, suite.Name, "Unexpected test suite"+suite.Name)
		expected := expectedSuites[suite.Name]
		a.EqualValues(expected.Templates, suite.Templates, "Suite Name ("+suite.Name+") mismatched templates")
		a.Equal(expected.SnapshotId, suite.SnapshotId, "Suite Name ("+suite.Name+") unexpected Snapshot Id")
		a.EqualValues(expected.Tests, suite.Tests, "Suite Name ("+suite.Name+") mismatched tests")
	}
}

func TestV4RenderSuitesStrictFileFail(t *testing.T) {
	a := assert.New(t)
	_, err := RenderTestSuiteFiles("../../test/data/v3/with-helm-tests/tests-chart", "basic", true, []string{}, map[string]any{
		"unexpectedField": true,
	})

	a.Error(err)
	a.ErrorContains(err, "field something not found in type unittest.TestSuite")
}

func TestV4RenderSuites_InvalidDirectory(t *testing.T) {
	a := assert.New(t)
	_, err := RenderTestSuiteFiles("../../test/data/v3/with-helm-tests/tests-chart-not-exist", "basic", true, []string{}, map[string]any{
		"unexpectedField": true,
	})
	a.Error(err)
	a.ErrorIs(err, os.ErrNotExist)
}

func TestV4RenderSuites_LoadError(t *testing.T) {
	a := assert.New(t)
	tmp := t.TempDir()
	chartPath := path.Join(tmp, "basic")
	_ = os.MkdirAll(chartPath, 0755)
	chart := `
name: basic
`
	a.NoError(writeToFile(chart, path.Join(chartPath, "Chart.yaml")))
	defer func() {
		err := os.RemoveAll(chartPath)
		a.NoError(err)
	}()

	_, err := RenderTestSuiteFiles(chartPath, "basic", false, []string{}, nil)
	a.Error(err)
	a.ErrorContains(err, "validation: chart.metadata.version is required")
}

func TestV4RenderSuites_RenderError(t *testing.T) {
	a := assert.New(t)
	tmp := t.TempDir()
	chartPath := path.Join(tmp, "basic")
	_ = os.MkdirAll(chartPath, 0755)
	chart := `
name: basic
version: 1.0.0
`
	deployment := `
apiVersion: apps/v1
kind: Deployment
metadata:
  name: {{ .BreakV4engine.Render }}-basic
spec:
  replicas: 3
`

	a.NoError(writeToFile(chart, path.Join(chartPath, "Chart.yaml")))
	a.NoError(writeToFile(deployment, path.Join(chartPath, "templates/deployment.yaml")))
	defer func() {
		rerr := os.RemoveAll(chartPath)
		a.NoError(rerr)
	}()
	_, err := RenderTestSuiteFiles(chartPath, "basic", false, []string{}, nil)

	a.Error(err)
	a.ErrorContains(err, "executing \"basic/templates/deployment.yaml\" at <.BreakV4engine.Render>")
}

func TestV4RenderSuites_RenderValuesWithIterateAllKeysError(t *testing.T) {
	a := assert.New(t)
	tmp := t.TempDir()
	chartPath := path.Join(tmp, "basic")
	_ = os.MkdirAll(chartPath, 0755)
	chart := `
name: basic
version: 1.0.0
`
	empty_manifest := ``

	a.NoError(writeToFile(chart, path.Join(chartPath, "Chart.yaml")))
	a.NoError(writeToFile(empty_manifest, path.Join(chartPath, "templates/deployment.yaml")))
	defer func() {
		rerr := os.RemoveAll(chartPath)
		a.NoError(rerr)
	}()
	values := map[string]any{
		"key1": "value1",
		"key2": "value2",
	}
	_, err := RenderTestSuiteFiles(chartPath, "basic", false, []string{}, values)
	a.Error(err)
	a.ErrorContains(err, "file did not render a manifest")
}

func TestV4RenderSuitesFailNoSuiteName(t *testing.T) {
	a := assert.New(t)
	_, err := RenderTestSuiteFiles("../../test/data/v3/with-helm-tests/tests-chart", "basic", true, []string{}, map[string]any{
		"includeSuite": false,
	})
	a.Error(err)
	a.ErrorContains(err, "helm chart based test suites must include `suite` field")
}

func TestV4RenderSuitesStrictFileOk(t *testing.T) {
	a := assert.New(t)
	suites, err := RenderTestSuiteFiles("../../test/data/v3/with-helm-tests/tests-chart", "basic", true, []string{}, nil)

	a.Nil(err)

	expectedSuites := getExpectedRenderedTestSuites(false, t)

	for _, suite := range suites {
		a.Contains(expectedSuites, suite.Name, "Unexpected test suite"+suite.Name)
		expected := expectedSuites[suite.Name]
		a.EqualValues(expected.Templates, suite.Templates, "Suite Name ("+suite.Name+") mismatched templates")
		a.Equal(expected.SnapshotId, suite.SnapshotId, "Suite Name ("+suite.Name+") unexpected Snapshot Id")
		a.EqualValues(expected.Tests, suite.Tests, "Suite Name ("+suite.Name+") mismatched tests")
	}
}

func TestV4RenderSuitesCustomSnapshotIdOk(t *testing.T) {
	a := assert.New(t)
	suites, err := RenderTestSuiteFiles("../../test/data/v3/with-helm-tests/tests-chart", "basic", true, []string{}, map[string]any{
		"customSnapshotIds": true,
	})

	a.NoError(err)

	expectedSuites := getExpectedRenderedTestSuites(true, t)

	for _, suite := range suites {
		a.Contains(expectedSuites, suite.Name, "Unexpected test suite"+suite.Name)
		expected := expectedSuites[suite.Name]
		a.EqualValues(expected.Templates, suite.Templates, "Suite Name ("+suite.Name+") mismatched templates")
		a.Equal(expected.SnapshotId, suite.SnapshotId, "Suite Name ("+suite.Name+") unexpected Snapshot Id")
		a.EqualValues(expected.Tests, suite.Tests, "Suite Name ("+suite.Name+") mismatched tests")
	}
}

func TestV4RunSuiteWithNoAssertsShouldFail(t *testing.T) {
	suiteDoc := `
suite: validate empty asserts
tests:
  - it: should fail with no asserts
    asserts:
`
	testSuite := TestSuite{}
	common.YmlUnmarshalTestHelper(suiteDoc, &testSuite, t)
	chart, chartErr := v2loader.Load(testV4BasicChart)
	assert.NoError(t, chartErr)

	cache, _ := snapshot.CreateSnapshotOfSuite(path.Join(tmpdir, "v3_noasserts_template_test.yaml"), false)
	suiteResult := testSuite.RunV4(chart, cache, true, "", &results.TestSuiteResult{})

	validateTestResultAndSnapshots(t, suiteResult, false, "validate empty asserts", 1, 0, 0, 0, 0)
}

func TestV4RunSuiteWithMultipleTemplatesWhenPass(t *testing.T) {
	suiteDoc := `
suite: validate metadata
templates:
  - configmap.yaml
  - deployment.yaml
  - ingress.yaml
  - service.yaml
tests:
  - it: should pass all metadata
    set:
      ingress.enabled: true
    asserts:
      - matchRegex:
          path: metadata.name
          pattern: ^RELEASE-NAME-basic
      - equal:
          path: metadata.labels.app
          value: basic
      - matchRegex:
          path: metadata.labels.chart
          pattern: ^basic-
      - equal:
          path: metadata.labels.release
          value: RELEASE-NAME
      - equal:
          path: metadata.labels.heritage
          value: Helm
      - matchSnapshot: {}
`
	testSuite := TestSuite{}
	common.YmlUnmarshalTestHelper(suiteDoc, &testSuite, t)
	chart, chartErr := v2loader.Load(testV4BasicChart)
	assert.NoError(t, chartErr)

	cache, _ := snapshot.CreateSnapshotOfSuite(path.Join(tmpdir, "v3_multiple_template_test.yaml"), false)
	suiteResult := testSuite.RunV4(chart, cache, true, "", &results.TestSuiteResult{})

	validateTestResultAndSnapshots(t, suiteResult, true, "validate metadata", 1, 5, 5, 0, 0)
}

func TestV4RunSuiteWhenPass(t *testing.T) {
	suiteDoc := `
suite: test suite name
templates:
  - configmap.yaml
  - deployment.yaml
tests:
  - it: should pass
    template: deployment.yaml
    asserts:
      - equal:
          path: kind
          value: Deployment
      - matchSnapshot: {}
`
	testSuite := TestSuite{}
	common.YmlUnmarshalTestHelper(suiteDoc, &testSuite, t)
	chart, chartErr := v2loader.Load(testV4BasicChart)
	assert.NoError(t, chartErr)

	cache, _ := snapshot.CreateSnapshotOfSuite(path.Join(tmpdir, "v3_suite_test.yaml"), false)
	suiteResult := testSuite.RunV4(chart, cache, true, "", &results.TestSuiteResult{})

	validateTestResultAndSnapshots(t, suiteResult, true, "test suite name", 1, 2, 2, 0, 0)
}

func TestV4RunSuiteWithOverridesWhenPass(t *testing.T) {
	suiteDoc := `
suite: test suite name
templates:
  - crd_backup.yaml
release:
  name: my-release
  namespace: my-namespace
  revision: 1
  upgrade: true
capabilities:
  majorVersion: 1
  minorVersion: 10
  apiVersions:
    - br.dev.local/v2
tests:
  - it: should pass
    capabilities:
      majorVersion: 1
      minorVersion: 12
      apiVersions:
        - br.dev.local/v1
    asserts:
      - hasDocuments:
          count: 1
      - matchSnapshot: {}
`
	testSuite := TestSuite{}
	common.YmlUnmarshalTestHelper(suiteDoc, &testSuite, t)
	chart, chartErr := v2loader.Load(testV4BasicChart)
	assert.NoError(t, chartErr)

	cache, _ := snapshot.CreateSnapshotOfSuite(path.Join(tmpdir, "v3_suite_override_test.yaml"), false)
	suiteResult := testSuite.RunV4(chart, cache, true, "", &results.TestSuiteResult{})

	validateTestResultAndSnapshots(t, suiteResult, true, "test suite name", 1, 1, 1, 0, 0)
}

func TestV4RunSuiteWhenFail(t *testing.T) {
	suiteDoc := `
suite: test suite name
templates:
  - configmap.yaml
  - deployment.yaml
tests:
  - it: should fail
    template: deployment.yaml
    asserts:
      - equal:
          path: kind
          value: Pod
`
	testSuite := TestSuite{}
	common.YmlUnmarshalTestHelper(suiteDoc, &testSuite, t)
	chart, chartErr := v2loader.Load(testV4BasicChart)
	assert.NoError(t, chartErr)

	cache, _ := snapshot.CreateSnapshotOfSuite(path.Join(tmpdir, "v3_failed_suite_test.yaml"), false)
	suiteResult := testSuite.RunV4(chart, cache, true, "", &results.TestSuiteResult{})

	validateTestResultAndSnapshots(t, suiteResult, false, "test suite name", 1, 0, 0, 0, 0)
}

func TestV4RunSuiteWithSubfolderWhenPass(t *testing.T) {
	suiteDoc := `
suite: test suite name
templates:
  - db/deployment.yaml
  - webserver/deployment.yaml
tests:
  - it: should pass
    asserts:
      - equal:
          path: kind
          value: Deployment
      - matchSnapshot: {}
`
	testSuite := TestSuite{}
	common.YmlUnmarshalTestHelper(suiteDoc, &testSuite, t)
	chart, chartErr := v2loader.Load(testV4WithSubFolderChart)
	assert.NoError(t, chartErr)

	cache, _ := snapshot.CreateSnapshotOfSuite(path.Join(tmpdir, "v3_subfolder_test.yaml"), false)
	suiteResult := testSuite.RunV4(chart, cache, true, "", &results.TestSuiteResult{})

	validateTestResultAndSnapshots(t, suiteResult, true, "test suite name", 1, 2, 2, 0, 0)
}

func TestV4RunSuiteWithSubChartsWhenPass(t *testing.T) {
	suiteDoc := `
suite: test suite with subchart
templates:
  - charts/postgresql/templates/deployment.yaml
tests:
  - it: should pass
    asserts:
      - equal:
          path: kind
          value: Deployment
      - matchSnapshot: {}
`
	testSuite := TestSuite{}
	common.YmlUnmarshalTestHelper(suiteDoc, &testSuite, t)
	chart, chartErr := v2loader.Load(testV4WithSubChart)
	assert.NoError(t, chartErr)

	cache, _ := snapshot.CreateSnapshotOfSuite(path.Join(tmpdir, "v3_subchart_test.yaml"), false)
	suiteResult := testSuite.RunV4(chart, cache, true, "", &results.TestSuiteResult{})

	validateTestResultAndSnapshots(t, suiteResult, true, "test suite with subchart", 1, 1, 1, 0, 0)
}

func TestV4RunSuiteWithSubChartAliasAndVersionOverride(t *testing.T) {
	suiteDoc := `
suite: test suite with subchart and version override
chart:
  version: 1.2.3
tests:
  - it: should render subchart and alias subchart templates
    templates:
     - charts/another-postgresql/templates/deployment.yaml
     - charts/postgresql/templates/deployment.yaml
    asserts:
     - matchRegex:
        path: metadata.labels["chart"]
        pattern: "(.*-)?postgresql-1.2.3"
`
	testSuite := TestSuite{}
	common.YmlUnmarshalTestHelper(suiteDoc, &testSuite, t)
	chart, chartErr := v2loader.Load(testV4WithSubChart)
	assert.NoError(t, chartErr)

	suiteResult := testSuite.RunV4(chart, &snapshot.Cache{}, true, "", &results.TestSuiteResult{})
	assert.True(t, suiteResult.Passed)
}

func TestV4RunSuiteWithSubChartsTrimmingWhenPass(t *testing.T) {
	suiteDoc := `
suite: test cert-manager rbac with trimming
templates:
  - charts/cert-manager/templates/rbac.yaml
tests:
  - it: templates
    release:
      name: cert-manager
      namespace: cert-manager
    asserts:
      - notFailedTemplate: {}
`
	testSuite := TestSuite{}
	common.YmlUnmarshalTestHelper(suiteDoc, &testSuite, t)
	chart, chartErr := v2loader.Load(testV4WithSubChart)
	assert.NoError(t, chartErr)

	cache, _ := snapshot.CreateSnapshotOfSuite(path.Join(tmpdir, "v3_subchartwithtrimming_test.yaml"), false)
	suiteResult := testSuite.RunV4(chart, cache, true, "", &results.TestSuiteResult{})

	validateTestResultAndSnapshots(t, suiteResult, true, "test cert-manager rbac with trimming", 1, 0, 0, 0, 0)
}

func TestV4RunSuiteWithSubChartsWithAliasWhenPass(t *testing.T) {
	suiteDoc := `
suite: test suite with subchart
templates:
  - charts/postgresql/templates/pvc.yaml
  - charts/another-postgresql/templates/pvc.yaml
tests:
  - it: should both pass
    asserts:
      - equal:
          path: kind
          value: PersistentVolumeClaim
      - matchSnapshot: {}
  - it: should no pvc for alias
    set:
      another-postgresql.persistence.enabled: false
    template: charts/another-postgresql/templates/pvc.yaml
    asserts:
      - hasDocuments:
          count: 0
`
	testSuite := TestSuite{}
	common.YmlUnmarshalTestHelper(suiteDoc, &testSuite, t)
	chart, chartErr := v2loader.Load(testV4WithSubChart)
	assert.NoError(t, chartErr)

	cache, _ := snapshot.CreateSnapshotOfSuite(path.Join(tmpdir, "v3_subchartwithalias_test.yaml"), false)
	suiteResult := testSuite.RunV4(chart, cache, true, "", &results.TestSuiteResult{})

	validateTestResultAndSnapshots(t, suiteResult, true, "test suite with subchart", 2, 2, 2, 0, 0)
}

func TestV4RunSuiteWithSubChartsWithAliasWithoutChartVersionOverride(t *testing.T) {
	suiteDoc := `
suite: test suite without subchart version override
templates:
  - charts/postgresql/templates/pvc.yaml
tests:
  - it: should no pvc for alias
    set:
      postgresql.persistence.enabled: true
    asserts:
      - hasDocuments:
          count: 1
      - matchSnapshot: {}
      - equal:
          path: metadata.labels.chart
          value: postgresql-0.8.3
`
	testSuite := TestSuite{}
	common.YmlUnmarshalTestHelper(suiteDoc, &testSuite, t)
	chart, chartErr := v2loader.Load(testV4WithSubChart)
	assert.NoError(t, chartErr)

	suiteResult := testSuite.RunV4(chart, &snapshot.Cache{}, true, "", &results.TestSuiteResult{})

	assert.Empty(t, testSuite.Chart.AppVersion)
	assert.Empty(t, testSuite.Chart.Version)
	assert.True(t, suiteResult.Passed)
}

func TestV4RunSuiteWithSubChartsWithAliasWithSuiteChartVersionOverride(t *testing.T) {
	suiteDoc := `
suite: test suite with suite version override
templates:
  - charts/postgresql/templates/pvc.yaml
chart:
  version: 0.6.3
tests:
  - it: should no pvc for alias
    set:
      postgresql.persistence.enabled: true
    asserts:
      - hasDocuments:
          count: 1
      - equal:
          path: metadata.labels.chart
          value: postgresql-0.6.3
`
	testSuite := TestSuite{}
	common.YmlUnmarshalTestHelper(suiteDoc, &testSuite, t)
	chart, chartErr := v2loader.Load(testV4WithSubChart)
	assert.NoError(t, chartErr)

	suiteResult := testSuite.RunV4(chart, &snapshot.Cache{}, true, "", &results.TestSuiteResult{})

	assert.Empty(t, testSuite.Chart.AppVersion)
	assert.Equal(t, testSuite.Chart.Version, "0.6.3")
	assert.True(t, suiteResult.Passed)
}

func TestV4RunSuiteWithSubChartsWithAliasWithJobChartVersionOverride(t *testing.T) {
	suiteDoc := `
suite: test suite with suite version override
templates:
  - charts/postgresql/templates/pvc.yaml
chart:
  version: 0.6.2
tests:
  - it: should no pvc for alias
    set:
      postgresql.persistence.enabled: true
    chart:
        version: 0.7.1
    asserts:
      - hasDocuments:
          count: 1
      - equal:
          path: metadata.labels.chart
          value: postgresql-0.7.1
`
	testSuite := TestSuite{}
	common.YmlUnmarshalTestHelper(suiteDoc, &testSuite, t)
	chart, chartErr := v2loader.Load(testV4WithSubChart)
	assert.NoError(t, chartErr)

	suiteResult := testSuite.RunV4(chart, &snapshot.Cache{}, true, "", &results.TestSuiteResult{})

	assert.Empty(t, testSuite.Chart.AppVersion)
	assert.Equal(t, testSuite.Chart.Version, "0.6.2")
	assert.True(t, suiteResult.Passed)
}

func TestV4RunSuiteNameOverrideFail(t *testing.T) {
	suiteDoc := `
suite: test suite name too long
templates:
  - deployment.yaml
tests:
  - it: should fail as nameOverride is too long
    set:
      nameOverride: too-long-of-a-name-override-that-should-fail-the-template-immediately
    asserts:
      - failedTemplate:
          errorMessage: nameOverride cannot be longer than 20 characters
`
	testSuite := TestSuite{}
	common.YmlUnmarshalTestHelper(suiteDoc, &testSuite, t)
	chart, chartErr := v2loader.Load(testV4BasicChart)
	assert.NoError(t, chartErr)

	cache, _ := snapshot.CreateSnapshotOfSuite(path.Join(tmpdir, "v3_nameoverride_failed_suite_test.yaml"), false)
	suiteResult := testSuite.RunV4(chart, cache, true, "", &results.TestSuiteResult{})

	validateTestResultAndSnapshots(t, suiteResult, true, "test suite name too long", 1, 0, 0, 0, 0)
}

func TestV4ParseTestMultipleSuitesWithSingleSeparator(t *testing.T) {
	suiteDoc := `
suite: first suite without leading triple dashes
templates:
  - deployment.yaml
tests:
  - it: should fail as nameOverride is too long
    set:
      nameOverride: too-long-of-a-name-override-that-should-fail-the-template-immediately
    asserts:
      - failedTemplate:
          errorMessage: nameOverride cannot be longer than 20 characters
---
suite: second suite in same separated with triple dashes
templates:
  - deployment.yaml
tests:
  - it: should fail due to paradox
    set:
      name: first-deployment
    asserts:
      - failedTemplate: {}
`
	a := assert.New(t)
	file := path.Join("_scratch", "multiple-suites-withsingle-separator.yaml")
	a.NoError(writeToFile(suiteDoc, file))
	defer func() {
		err := os.Remove(file)
		a.NoError(err)
	}()

	suites, err := ParseTestSuiteFile(file, "basic", true, []string{})

	a.NoError(err)
	a.Len(suites, 2)
}

func TestV4ParseTestMultipleSuitesWithSeparatorsAndSetMultilineValue(t *testing.T) {
	suiteDoc := `
---
suite: first test suite for deployment
templates:
  - deployment.yaml
tests:
  - it: should render deployment
    set:
      name: first-deployment
    asserts:
      - equal:
          path: metadata.labels.chart
          value: deployment-test
---
suite: second suite in same file
templates:
  - deployment.yaml
tests:
  - it: should render second deployment in second suite
    set:
      signing.privateKey: |-
        -----BEGIN PGP PRIVATE KEY BLOCK-----
        {placeholder}
        -----END PGP PRIVATE KEY BLOCK-----
    asserts:
      - containsDocument:
          kind: Deployment
          apiVersion: v1
---
suite: third suite in same file
templates:
  - secret.yaml
tests:
  - it: should render second deployment in second suite
    set:
      signing.privateKey: |-
        -----BEGIN PGP PRIVATE KEY BLOCK-----
        {placeholder}
        -----END PGP PRIVATE KEY BLOCK-----
    asserts:
      - containsDocument:
          kind: Secret
          apiVersion: v1
`
	a := assert.New(t)
	file := path.Join("_scratch", "multiple-suites-with-multiline-value.yaml")
	a.NoError(writeToFile(suiteDoc, file))
	defer func() {
		err := os.RemoveAll(file)
		a.NoError(err)
	}()

	suites, err := ParseTestSuiteFile(file, "basic", true, []string{})

	a.NoError(err)
	a.Len(suites, 3)
}

func TestV4ParseTestSingleSuitesWithSuiteChartMetadataOverride(t *testing.T) {
	suiteDoc := `
---
suite: test suite with explicit version and appVersion
templates:
  - deployment.yaml
chart:
  appVersion: v1
  version: 1.0.0
tests:
  - it: should render deployment
    asserts:
      - equal:
          path: metadata.labels.chart
          value: deployment-test
`
	a := assert.New(t)
	file := path.Join("_scratch", "override-chart-metadata.yaml")
	a.NoError(writeToFile(suiteDoc, file))
	defer func() {
		rerr := os.RemoveAll(file)
		a.NoError(rerr)
	}()

	suites, err := ParseTestSuiteFile(file, "override", true, []string{})

	a.NoError(err)
	a.Len(suites, 1)

	for _, suite := range suites {
		a.Equal("1.0.0", suite.Chart.Version)
		a.Equal("v1", suite.Chart.AppVersion)
	}
}

func TestV4ParseTestSingleSuiteWithTestChartMetadataOverride(t *testing.T) {
	suiteDoc := `
suite: test suite with explicit version and appVersion
templates:
  - deployment.yaml
chart:
  appVersion: v1
  version: 1.0.0
tests:
  - it: should override chart.version
    chart:
      version: 1.0.1
    asserts:
      - equal:
          path: metadata.labels.chart
          value: deployment-test
`
	a := assert.New(t)
	file := path.Join("_scratch", "override-test-chart-metadata.yaml")
	a.NoError(writeToFile(suiteDoc, file))
	defer func() {
		rerr := os.RemoveAll(file)
		a.NoError(rerr)
	}()

	suites, err := ParseTestSuiteFile(file, "basic", true, []string{})

	a.NoError(err)
	a.Len(suites, 1)

	for _, suite := range suites {
		a.Equal("1.0.0", suite.Chart.Version)
		a.Equal("v1", suite.Chart.AppVersion)
		a.Len(suite.Tests, 1)
		a.Equal("1.0.1", suite.Tests[0].Chart.Version)
		a.Equal("v1", suite.Tests[0].Chart.AppVersion)
	}
}

func TestV4ParseTestSingleSuitesWithMutlipleTestChartMetadataOverride(t *testing.T) {
	suiteDoc := `
suite: test suite without chart metadata
templates:
  - deployment.yaml
tests:
  - it: should override chart metadata
    chart:
      version: 1.0.1
    asserts:
      - equal:
          path: metadata.labels.chart
          value: deployment-test
  - it: should not override chart metadata
    asserts:
      - equal:
          path: metadata.labels.chart
          value: deployment-test
`
	a := assert.New(t)
	file := path.Join("_scratch", "override-test-chart-metadata.yaml")
	a.NoError(writeToFile(suiteDoc, file))
	defer func() {
		rerr := os.RemoveAll(file)
		a.NoError(rerr)
	}()

	suites, err := ParseTestSuiteFile(file, "basic", true, []string{})

	a.NoError(err)
	a.Len(suites, 1)

	for _, suite := range suites {
		a.Equal("", suite.Chart.Version)
		a.Equal("", suite.Chart.AppVersion)
		a.Len(suite.Tests, 2)
		a.Equal("1.0.1", suite.Tests[0].Chart.Version)
		a.Equal("", suite.Tests[0].Chart.AppVersion)
		a.Equal("", suite.Tests[1].Chart.Version)
		a.Equal("", suite.Tests[1].Chart.AppVersion)
	}
}

func TestV4ParseTestSingleSuitesWithChartMetadataAndEmptyVersionOverride(t *testing.T) {
	suiteDoc := `
suite: test suite with partial chart metadata
templates:
  - deployment.yaml
chart:
  appVersion: v3
tests:
  - it: should not override with empty appVersion
    chart:
      appVersion:
    asserts:
      - equal:
          path: metadata.labels.chart
          value: deployment-test
`
	a := assert.New(t)
	file := path.Join("_scratch", "override-test-chart-metadata.yaml")
	a.NoError(writeToFile(suiteDoc, file))
	defer func() {
		rerr := os.RemoveAll(file)
		a.NoError(rerr)
	}()

	suites, err := ParseTestSuiteFile(file, "basic", true, []string{})

	a.NoError(err)
	a.Len(suites, 1)

	for _, suite := range suites {
		a.Equal("v3", suite.Chart.AppVersion)
		a.Len(suite.Tests, 1)
		a.Equal("v3", suite.Tests[0].Chart.AppVersion)
	}
}

func TestV4ParseTestSingleSuitesWithKubeCapabilitiesUnset(t *testing.T) {
	suiteDoc := `
suite: test suite with partial chart metadata
templates:
  - deployment.yaml
capabilities:
  apiVersions:
    - autoscaling/v2
tests:
  - it: should not override with empty appVersion
    capabilities:
      apiVersions:
    asserts:
      - hasDocuments:
          count: 1
`
	a := assert.New(t)
	file := path.Join("_scratch", "unset-test-apiversions.yaml")
	a.NoError(writeToFile(suiteDoc, file))
	defer func() {
		rerr := os.RemoveAll(file)
		a.NoError(rerr)
	}()

	suites, err := ParseTestSuiteFile(file, "basic", true, []string{})

	a.NoError(err)
	a.Len(suites, 1)
	a.Equal([]string{"autoscaling/v2"}, suites[0].Capabilities.APIVersions)
	a.Equal([]string(nil), suites[0].Tests[0].Capabilities.APIVersions)
}

func TestV4ParseTestSingleSuitesWithKubeCapabilitiesOverrided(t *testing.T) {
	suiteDoc := `
suite: test suite with partial chart metadata
templates:
  - deployment.yaml
capabilities:
  apiVersions:
   - autoscaling/v2
tests:
  - it: should not override with empty appVersion
    capabilities:
      apiVersions:
       - autoscaling/v1
       - monitoring.coreos.com/v1
    asserts:
      - hasDocuments:
          count: 1
`
	a := assert.New(t)
	file := path.Join("_scratch", "override-test-apiversions.yaml")
	a.NoError(writeToFile(suiteDoc, file))
	defer func() {
		rerr := os.RemoveAll(file)
		a.NoError(rerr)
	}()

	suites, err := ParseTestSuiteFile(file, "basic", true, []string{})

	a.NoError(err)
	a.Len(suites, 1)
	a.Equal([]string{"autoscaling/v2"}, suites[0].Capabilities.APIVersions)
	a.Equal([]string{"autoscaling/v1", "monitoring.coreos.com/v1", "autoscaling/v2"}, suites[0].Tests[0].Capabilities.APIVersions)
}

func TestV4ParseTestSingleSuitesShouldNotUnsetSuiteK8sVersions(t *testing.T) {
	suiteDoc := `
suite: test suite with partial chart metadata
templates:
  - deployment.yaml
capabilities:
  majorVersion: 1
  minorVersion: 15
tests:
  - it: should not override with empty appVersion
    capabilities:
      majorVersion:
      minorVersion:
    asserts:
      - hasDocuments:
          count: 1
`
	a := assert.New(t)
	file := path.Join("_scratch", "override-test-apiversions.yaml")
	a.NoError(writeToFile(suiteDoc, file))
	defer func() {
		rerr := os.RemoveAll(file)
		a.NoError(rerr)
	}()

	suites, err := ParseTestSuiteFile(file, "basic", true, []string{})

	a.NoError(err)
	a.Len(suites, 1)
	a.Equal(suites[0].Capabilities.MajorVersion, suites[0].Tests[0].Capabilities.MajorVersion)
	a.Equal(suites[0].Capabilities.MinorVersion, suites[0].Tests[0].Capabilities.MinorVersion)
}

func TestV4ParseTestSingleSuitesWithSuiteK8sVersionOverride(t *testing.T) {
	suiteDoc := `
suite: test suite with partial chart metadata
templates:
  - deployment.yaml
capabilities:
  majorVersion: 1
  minorVersion: 15
tests:
  - it: should not override with empty appVersion
    capabilities:
      majorVersion:
      minorVersion: 10
    asserts:
      - hasDocuments:
          count: 1
`
	a := assert.New(t)
	file := path.Join("_scratch", "override-test-apiversions.yaml")
	a.NoError(writeToFile(suiteDoc, file))
	defer func() {
		rerr := os.RemoveAll(file)
		a.NoError(rerr)
	}()

	suites, err := ParseTestSuiteFile(file, "basic", true, []string{})

	a.NoError(err)
	a.Len(suites, 1)
	a.Equal(suites[0].Capabilities.MajorVersion, suites[0].Tests[0].Capabilities.MajorVersion)
	a.NotEqual(suites[0].Capabilities.MinorVersion, suites[0].Tests[0].Capabilities.MinorVersion)
	a.Equal("15", suites[0].Capabilities.MinorVersion)
	a.Equal("10", suites[0].Tests[0].Capabilities.MinorVersion)
}

func TestV4ParseTestMultipleSuitesWithK8sVersionOverrides(t *testing.T) {
	suiteDoc := `
suite: test suite with partial chart metadata
templates:
  - deployment.yaml
capabilities:
  majorVersion: 1
  minorVersion: 15
  apiVersions:
   - v1
tests:
  - it: should keep majorVersion, minorVersion and keep apiVersions
    capabilities:
      majorVersion:
      minorVersion: 10
    asserts:
      - hasDocuments:
          count: 1
---
suite: second suite in same file
templates:
  - deployment.yaml
capabilities:
  majorVersion: 4
  minorVersion: 13
tests:
  - it: should keep majorVersion, unset apiVersion and override minorVersion
    capabilities:
      majorVersion:
      minorVersion: 11
      apiVersions:
    asserts:
      - hasDocuments:
          count: 1
---
suite: third suite in same file
templates:
  - deployment.yaml
capabilities:
  majorVersion: 3
  minorVersion: 11
  apiVersions:
   - v1
tests:
  - it: should override majorVersion, keep minorVersion and extend apiVersions
    capabilities:
      majorVersion: 1
      minorVersion:
      apiVersions:
       - extensions/v1beta1
    asserts:
      - hasDocuments:
          count: 1
`
	a := assert.New(t)
	file := path.Join("_scratch", "multiple-capabilities-modifications.yaml")
	a.NoError(writeToFile(suiteDoc, file))
	defer func() {
		rerr := os.RemoveAll(file)
		a.NoError(rerr)
	}()

	suites, err := ParseTestSuiteFile(file, "basic", true, []string{})

	a.NoError(err)
	a.Len(suites, 3)
	// first
	a.Equal(suites[0].Capabilities.MajorVersion, suites[0].Tests[0].Capabilities.MajorVersion)
	a.NotEqual(suites[0].Capabilities.MinorVersion, suites[0].Tests[0].Capabilities.MinorVersion)
	a.Equal(suites[0].Capabilities.APIVersions, suites[0].Tests[0].Capabilities.APIVersions)
	a.Equal("15", suites[0].Capabilities.MinorVersion)
	a.Equal("10", suites[0].Tests[0].Capabilities.MinorVersion)
	// second
	a.Equal(suites[1].Capabilities.MajorVersion, suites[1].Tests[0].Capabilities.MajorVersion)
	a.Equal("11", suites[1].Tests[0].Capabilities.MinorVersion)
	// third
	a.NotEqual(suites[2].Capabilities.MajorVersion, suites[2].Tests[0].Capabilities.MajorVersion)
	a.Equal("1", suites[2].Tests[0].Capabilities.MajorVersion)
	a.NotEqual(len(suites[2].Capabilities.APIVersions), len(suites[2].Tests[0].Capabilities.APIVersions))
}

func TestV4ParseTestMultipleSuitesWithNotSupportedAssert(t *testing.T) {
	suiteDoc := `
suite: test suite with assert that not supported
templates:
  - deployment.yaml
tests:
  - it: should error when not supported assert is found
    asserts:
      - notSupportedAssert:
          count: 1
`
	a := assert.New(t)
	file := path.Join("_scratch", "assert-not-supported.yaml")
	a.NoError(writeToFile(suiteDoc, file))
	defer func() {
		rerr := os.RemoveAll(file)
		a.NoError(rerr)
	}()

	_, err := ParseTestSuiteFile(file, "basic", true, []string{})

	a.Error(err)
	a.ErrorContains(err, "Assertion type `notSupportedAssert` is invalid")
}

func TestV4ParseTestMultipleSuitesDocumentSelectorWithPoisonInAssertIgnored(t *testing.T) {
	suiteDoc := `
suite: test suite with assert that not supported
templates:
  - "*.yaml"
tests:
  - it: should error when not supported assert is found
    documentSelector:
     skipEmptyTemplates: true # this is a poison pill
    asserts:
      - hasDocuments:
          count: 1
`
	a := assert.New(t)
	file := path.Join("_scratch", "assert-not-supported.yaml")
	a.NoError(writeToFile(suiteDoc, file))
	defer func() {
		rerr := os.RemoveAll(file)
		a.NoError(rerr)
	}()

	_, err := ParseTestSuiteFile(file, "basic", true, []string{})
	a.NoError(err)
}

func TestV4ParseTestMultipleSuitesDocumentSelectorWithPoisonInTestNotIgnored(t *testing.T) {
	suiteDoc := `
suite: test suite with assert that not supported
templates:
  - deployment.yaml
tests:
  - it: should error when not supported assert is found
    asserts:
      - hasDocuments:
          count: 1
        documentSelector:
          skipEmptyTemplates: true
`
	a := assert.New(t)
	file := path.Join("_scratch", "assert-not-supported.yaml")
	a.NoError(writeToFile(suiteDoc, file))
	defer func() {
		rerr := os.RemoveAll(file)
		a.NoError(rerr)
	}()

	_, err := ParseTestSuiteFile(file, "basic", true, []string{})
	a.Error(err)
	a.ErrorContains(err, "empty 'documentSelector.path' not supported")
}

func TestV4ParseTestMultipleSuites_With_FailFast(t *testing.T) {
	suiteDoc := `
suite: test suite with partial chart metadata
templates:
  - deployment.yaml
tests:
  - it: should execute this test
    asserts:
      - hasDocuments:
          count: 1
---
suite: second suite failed test and fail fast
templates:
  - deployment.yaml
tests:
  - it: should fail and trigger fail fast
    asserts:
      - hasDocuments:
          count: 2
---
suite: third suite in same file with fail fast triggered in previous suite
templates:
  - deployment.yaml
tests:
  - it: should not execute this test
    asserts:
      - hasDocuments:
          count: 1
`
	a := assert.New(t)
	file := path.Join("_scratch", "fail-fast.yaml")
	a.NoError(writeToFile(suiteDoc, file))
	defer func() {
		rerr := os.RemoveAll(file)
		a.NoError(rerr)
	}()

	suites, err := ParseTestSuiteFile(file, "basic", true, []string{})
	a.NoError(err)
	a.Len(suites, 3)

	testSuite := TestSuite{}
	common.YmlUnmarshalTestHelper(suiteDoc, &testSuite, t)
	chart, chartErr := v2loader.Load(testV4BasicChart)
	a.NoError(chartErr)

	suiteResult := testSuite.RunV4(chart, &snapshot.Cache{}, true, "", &results.TestSuiteResult{})

	a.True(suiteResult.FailFast)
	a.False(suiteResult.Passed)
}

func TestV4RunSuiteWithSuite_With_EmptyTestJobs(t *testing.T) {
	testSuite := TestSuite{}
	testSuite.Tests = []*TestJob{
		{
			Name: "first test that is empty",
		},
		{
			Name: "second test that is empty",
		},
	}

	cases := []struct {
		failFast bool
	}{
		{
			failFast: true,
		},
		{
			failFast: false,
		},
	}
	for _, tt := range cases {
		t.Run(fmt.Sprintf("fail fast: %v", tt.failFast), func(t *testing.T) {
			chart, chartErr := v2loader.Load(testV4BasicChart)
			assert.NoError(t, chartErr)

			suiteResult := testSuite.RunV4(chart, &snapshot.Cache{}, tt.failFast, "", &results.TestSuiteResult{})
			assert.False(t, suiteResult.Passed)
			assert.True(t, len(suiteResult.TestsResult) == 2)
		})
	}
}

func TestV4MultipleSuitesWithSkip(t *testing.T) {
	suiteDoc := `
---
suite: test skip on suite level
templates:
  - deployment.yaml
skip:
  reason: "This suite is not ready yet"
tests:
  - it: should render deployment
    set:
      name: first-deployment
    asserts:
      - exists:
          path: metadata.labels.chart
---
suite: suite with single skipped test
templates:
  - deployment.yaml
tests:
  - it: should render second deployment in second suite
    skip:
      reason: "skip me"
    asserts:
      - isKind:
          of: Deployment
---
suite: suite with two tests and one skipped test
templates:
  - deployment.yaml
tests:
  - it: should skip test
    skip:
      reason: "skip me"
    asserts:
      - isKind:
          of: Deployment
  - it: should not skip test
    asserts:
      - isKind:
          of: Deployment
---
suite: suite without skip
templates:
  - secret.yaml
tests:
  - it: should render second deployment in second suite
    asserts:
      - isKind:
          of: Secret
---
suite: test skip with minimumVersion on suite level
templates:
  - deployment.yaml
skip:
  minimumVersion: "99.0.0"
tests:
  - it: should be skipped due to minimumVersion
    asserts:
      - exists:
          path: metadata.labels.chart
`

	a := assert.New(t)
	file := path.Join("_scratch", "multiple-suites-with-skip.yaml")
	a.NoError(writeToFile(suiteDoc, file))
	defer func() {
		rerr := os.RemoveAll(file)
		a.NoError(rerr)
	}()

	suites, err := ParseTestSuiteFile(file, "basic", true, []string{})

	a.NoError(err)
	a.Len(suites, 5)

	for _, s := range suites {
		switch s.Name {
		case "test skip on suite level":
			a.NotEmpty(s.Skip.Reason)
		case "suite with single skipped test":
			a.NotEmpty(s.Skip.Reason)
		case "suite with two tests and one skipped test":
			a.Empty(s.Skip.Reason)
			for _, test := range s.Tests {
				switch test.Name {
				case "should skip test":
					a.NotEmpty(test.Skip.Reason)
				default:
					a.Empty(test.Skip.Reason)
				}
			}
		case "test skip with minimumVersion on suite level":
			a.NotEmpty(s.Skip.Reason)
			a.Contains(s.Skip.Reason, "Test suite requires minimum unittest plugin version 99.0.0")
			// Verify that the Skip.Reason is propagated to all tests
			for _, test := range s.Tests {
				a.Equal(s.Skip.Reason, test.Skip.Reason)
			}
		default:
			a.Empty(s.Skip.Reason)
		}
	}
}

func TestSkipReasonPropagation(t *testing.T) {
	testCases := []struct {
		name         string
		suiteContent string
		expectReason string
	}{
		{
			name: "explicit skip reason",
			suiteContent: `
suite: Test Suite with Skip Reason
templates:
  - deployment.yaml
skip:
  reason: "Explicitly skipped"
tests:
  - it: should test something
    template: deployment.yaml
    asserts:
      - equal:
          path: kind
          value: Deployment
`,
			expectReason: "Explicitly skipped",
		},
		{
			name: "minimum version too high",
			suiteContent: `
suite: Test Suite with High MinimumVersion
templates:
  - deployment.yaml
skip:
  minimumVersion: 99.0.0
tests:
  - it: should test something
    template: deployment.yaml
    asserts:
      - equal:
          path: kind
          value: Deployment
`,
			expectReason: "Test suite requires minimum unittest plugin version 99.0.0",
		},
		{
			name: "both reason and minimum version",
			suiteContent: `
suite: Test Suite with Both Skip Conditions
templates:
  - deployment.yaml
skip:
  reason: "Should skip regardless of minimum version"
  minimumVersion: 0.0.1
tests:
  - it: should test something
    template: deployment.yaml
    asserts:
      - equal:
          path: kind
          value: Deployment
`,
			expectReason: "Should skip regardless of minimum version",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			a := assert.New(t)
			// Create a temporary file with the test suite content
			file := path.Join("_scratch", fmt.Sprintf("skip-reason-%s.yaml", tc.name))
			err := writeToFile(tc.suiteContent, file)
			a.NoError(err)
			defer func() {
				rerr := os.RemoveAll(file)
				a.NoError(rerr)
			}()

			// Parse the test suite file
			suites, err := ParseTestSuiteFile(file, "basic", true, []string{})
			a.NoError(err)
			a.Len(suites, 1)

			// Check if the skip reason propagates correctly
			testSuite := suites[0]
			chart, chartErr := v2loader.Load(testV4BasicChart)
			a.NoError(chartErr)

			// Run the suite
			cache, _ := snapshot.CreateSnapshotOfSuite(path.Join(tmpdir, fmt.Sprintf("skip-reason-snapshot-%s.yaml", tc.name)), false)
			suiteResult := testSuite.RunV4(chart, cache, false, "", &results.TestSuiteResult{})

			// Verify skipped status
			a.True(suiteResult.Skipped)
			a.True(suiteResult.Passed) // Skipped suites should pass

			// Check test jobs have the expected skip reason
			for _, testJob := range testSuite.Tests {
				a.Contains(testJob.Skip.Reason, tc.expectReason)
			}

			// Verify all test results are marked as skipped
			for _, testResult := range suiteResult.TestsResult {
				a.True(testResult.Skipped)
			}
		})
	}
}

func TestV4RunSuiteWithSkipTests(t *testing.T) {
	testSuite := TestSuite{}
	testSuite.Tests = []*TestJob{
		{
			Name: "should skip",
			Skip: struct {
				Reason string `yaml:"reason"`
			}{Reason: "skip me"},
		},
		{
			Name: "should skip test",
		},
	}

	cache, _ := snapshot.CreateSnapshotOfSuite(path.Join(tmpdir, "non-empty-snapshot.yaml"), false)
	cases := []struct {
		failFast bool
	}{
		{
			failFast: true,
		},
		{
			failFast: false,
		},
	}
	for _, tt := range cases {
		t.Run(fmt.Sprintf("fail fast: %v", tt.failFast), func(t *testing.T) {
			chart, chartErr := v2loader.Load(testV4BasicChart)
			assert.NoError(t, chartErr)

			suiteResult := testSuite.RunV4(chart, cache, tt.failFast, "", &results.TestSuiteResult{})

			assert.False(t, suiteResult.Skipped)
			assert.False(t, suiteResult.Passed)
		})
	}
}

func TestV4RunSuiteWithSuiteLevelSkip(t *testing.T) {
	testSuite := TestSuite{
		Skip: struct {
			Reason         string `yaml:"reason"`
			MinimumVersion string `yaml:"minimumVersion"`
		}{Reason: "skip suite", MinimumVersion: ""},
	}
	testSuite.Tests = []*TestJob{
		{
			Name: "first. should be skipped",
		},
		{
			Name: "second. should be skipped",
		},
	}

	cache, _ := snapshot.CreateSnapshotOfSuite(path.Join(tmpdir, "non-empty-snapshot.yaml"), false)

	cases := []struct {
		failFast bool
	}{
		{
			failFast: true,
		},
		{
			failFast: false,
		},
	}
	for _, tt := range cases {
		t.Run(fmt.Sprintf("fail fast: %v", tt.failFast), func(t *testing.T) {
			chart, chartErr := v2loader.Load(testV4BasicChart)
			assert.NoError(t, chartErr)

			suiteResult := testSuite.RunV4(chart, cache, tt.failFast, "", &results.TestSuiteResult{})

			assert.True(t, suiteResult.Skipped)
			assert.True(t, suiteResult.Passed)
		})
	}
}

func TestVersionMeetsMinimum(t *testing.T) {
	tests := []struct {
		name           string
		currentVersion string
		minimumVersion string
		expected       bool
	}{
		{
			name:           "equal versions",
			currentVersion: "0.8.0",
			minimumVersion: "0.8.0",
			expected:       true,
		},
		{
			name:           "current greater than minimum",
			currentVersion: "0.9.0",
			minimumVersion: "0.8.0",
			expected:       true,
		},
		{
			name:           "current less than minimum",
			currentVersion: "0.7.0",
			minimumVersion: "0.8.0",
			expected:       false,
		},
		{
			name:           "current with patch higher",
			currentVersion: "0.8.1",
			minimumVersion: "0.8.0",
			expected:       true,
		},
		{
			name:           "current with patch lower",
			currentVersion: "0.8.0",
			minimumVersion: "0.8.1",
			expected:       false,
		},
		{
			name:           "invalid current version",
			currentVersion: "invalid",
			minimumVersion: "0.8.0",
			expected:       false,
		},
		{
			name:           "invalid minimum version",
			currentVersion: "0.8.0",
			minimumVersion: "invalid",
			expected:       false,
		},
		{
			name:           "unknown current version with defined minimum",
			currentVersion: "0.0.0",
			minimumVersion: "0.8.0",
			expected:       false,
		},
		{
			name:           "with v prefix",
			currentVersion: "v0.8.0",
			minimumVersion: "0.8.0",
			expected:       true,
		},
		{
			name:           "empty minimum version",
			currentVersion: "0.8.0",
			minimumVersion: "",
			expected:       false, // Current implementation returns false for empty minimum version
		},
		{
			name:           "empty current version",
			currentVersion: "",
			minimumVersion: "0.8.0",
			expected:       false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := VersionMeetsMinimum(tt.currentVersion, tt.minimumVersion)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestSuiteWithMinimumVersion(t *testing.T) {
	// Enable debug logging
	log.SetLevel(log.DebugLevel)

	tests := []struct {
		name         string
		suiteContent string
		expectSkip   bool
		skipReason   string
	}{
		{
			name: "valid minimum version",
			suiteContent: `
suite: minimumVersion test
skip:
  minimumVersion: 0.0.1
tests:
  - it: should pass
    asserts:
      - isKind:
          of: Deployment
`,
			expectSkip: false,
		},
		{
			name: "minimum version too high",
			suiteContent: `
suite: minimumVersion test
skip:
  minimumVersion: 99.0.0
tests:
  - it: should fail
    asserts:
      - isKind:
          of: Deployment
`,
			expectSkip: true,
			skipReason: "Test suite requires minimum unittest plugin version 99.0.0",
		},
		{
			name: "no minimum version",
			suiteContent: `
suite: minimumVersion test
tests:
  - it: should pass
    asserts:
      - isKind:
          of: Deployment
`,
			expectSkip: false,
		},
		{
			name: "empty minimum version",
			suiteContent: `
suite: minimumVersion test
skip:
  minimumVersion: ""
tests:
  - it: should pass
    asserts:
      - isKind:
          of: Deployment
`,
			expectSkip: false,
		},
		{
			name: "invalid version format",
			suiteContent: `
suite: minimumVersion test
skip:
  minimumVersion: "not-a-valid-version"
tests:
  - it: should pass
    asserts:
      - isKind:
          of: Deployment
`,
			expectSkip: true, // Invalid version formats will also trigger skip
			skipReason: "Test suite requires minimum unittest plugin version not-a-valid-version",
		},
		{
			name: "both reason and minimumVersion specified",
			suiteContent: `
suite: minimumVersion test
skip:
  reason: "Custom skip reason"
  minimumVersion: 0.0.1
tests:
  - it: should pass
    asserts:
      - isKind:
          of: Deployment
`,
			expectSkip: true,
			skipReason: "Custom skip reason",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create a temporary file with the test suite content
			file := path.Join("_scratch", fmt.Sprintf("minimum-version-%s.yaml", tt.name))
			assert.NoError(t, writeToFile(tt.suiteContent, file))
			defer func() {
				rerr := os.RemoveAll(file)
				assert.NoError(t, rerr)
			}()

			suites, err := ParseTestSuiteFile(file, "basic", true, []string{})
			assert.NoError(t, err)
			assert.NotEmpty(t, suites)

			// Check if suite was skipped correctly
			if tt.expectSkip {
				assert.NotEmpty(t, suites[0].Skip.Reason)
				assert.Contains(t, suites[0].Skip.Reason, tt.skipReason)
			} else {
				assert.Empty(t, suites[0].Skip.Reason)
			}
		})
	}
}

func TestJobExcludeTemplates(t *testing.T) {
	const suite = `
suite: job template exclusions
templates: %s
excludeTemplates: [configmap.yaml]
tests:
  - it: excludes templates by pattern in addition to the suite exclusions
    excludeTemplates: ["templates/servicea*.yaml"]
    asserts:
      - isKind: {of: Service}
  - it: excludes templates by name from the job's assertion defaults
    templates: [service.yaml, serviceaccount.yaml]
    excludeTemplates: [service.yaml]
    asserts:
      - isKind: {of: ServiceAccount}
  - it: retains both templates in a sibling job
    asserts:
      - isKind: {of: Service}
        template: service.yaml
      - isKind: {of: ServiceAccount}
        template: serviceaccount.yaml
  - it: keeps a missing default template visible
    templates: [missing.yaml, serviceaccount.yaml]
    excludeTemplates: [serviceaccount.yaml]
    asserts:
      - isKind: {of: Service}
  - it: keeps an explicitly named assertion target visible
    excludeTemplates: [service.yaml]
    asserts:
      - isKind: {of: Service}
        template: service.yaml
`
	for _, test := range []struct {
		name      string
		templates string
	}{
		{"literal includes", "[configmap.yaml, service.yaml, serviceaccount.yaml]"},
		{"glob includes", `[configmap.yaml, service.yaml, "servicea*.yaml"]`},
	} {
		t.Run(test.name, func(t *testing.T) {
			chart, err := v2loader.Load(testV4BasicChart)
			require.NoError(t, err)
			suiteFile := filepath.Join(t.TempDir(), "exclude_templates_test.yaml")
			require.NoError(t, os.WriteFile(suiteFile, []byte(fmt.Sprintf(suite, test.templates)), 0600))
			suites, err := ParseTestSuiteFile(suiteFile, chart.Name(), true, nil)
			require.NoError(t, err)
			require.Len(t, suites, 1)

			result := suites[0].RunV4(chart, &snapshot.Cache{}, false, "", &results.TestSuiteResult{})
			require.Len(t, result.TestsResult, 5)
			for _, job := range result.TestsResult[:3] {
				for _, assertion := range job.AssertsResult {
					assert.True(t, assertion.Passed, "%s: %v", job.DisplayName, assertion.FailInfo)
				}
				assert.True(t, job.Passed, "%s: %v", job.DisplayName, job.ExecError)
			}
			for idx, template := range []string{"missing.yaml", "service.yaml"} {
				job := result.TestsResult[idx+3]
				assert.False(t, job.Passed, job.DisplayName)
				require.Len(t, job.AssertsResult, 1)
				assert.Contains(t, job.AssertsResult[0].FailInfo,
					fmt.Sprintf("\ttemplate \"basic/templates/%s\" not exists or not selected in test suite", template))
			}
		})
	}
}

func TestJobExcludeTemplatesPreservesSubchartCRD(t *testing.T) {
	const suite = `
suite: subchart CRD with job template exclusions
includeCrds: true
tests:
  - it: tests a static CRD even when ordinary templates are excluded
    template: charts/with-crds/crds/myresource-crd.yaml
    excludeTemplates: ["**"]
    asserts:
      - isKind: {of: CustomResourceDefinition}
`
	child, err := v2loader.Load("../../test/data/v3/with-crds")
	require.NoError(t, err)
	chart := &v2chart.Chart{Metadata: &v2chart.Metadata{APIVersion: "v2", Name: "parent", Version: "1.0.0"}}
	chart.SetDependencies(child)

	suiteFile := filepath.Join(t.TempDir(), "exclude_templates_test.yaml")
	require.NoError(t, os.WriteFile(suiteFile, []byte(suite), 0600))
	suites, err := ParseTestSuiteFile(suiteFile, chart.Name(), true, nil)
	require.NoError(t, err)
	require.Len(t, suites, 1)

	result := suites[0].RunV4(chart, &snapshot.Cache{}, false, "", &results.TestSuiteResult{})
	require.Len(t, result.TestsResult, 1)
	job := result.TestsResult[0]
	require.NoError(t, job.ExecError)
	require.Len(t, job.AssertsResult, 1)
	assert.True(t, job.Passed, "%v", job.AssertsResult[0].FailInfo)
}
