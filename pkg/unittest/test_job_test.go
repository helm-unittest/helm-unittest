package unittest_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"

	"github.com/helm-unittest/helm-unittest/pkg/unittest/valueutils"
	"github.com/stretchr/testify/mock"

	"testing"
	"time"

	"github.com/bradleyjkemp/cupaloy/v2"
	"github.com/helm-unittest/helm-unittest/internal/common"
	. "github.com/helm-unittest/helm-unittest/pkg/unittest"
	"github.com/helm-unittest/helm-unittest/pkg/unittest/results"
	"github.com/helm-unittest/helm-unittest/pkg/unittest/snapshot"
	"github.com/stretchr/testify/assert"
	chartcommon "helm.sh/helm/v4/pkg/chart/common"
	v2chart "helm.sh/helm/v4/pkg/chart/v2"
	v2loader "helm.sh/helm/v4/pkg/chart/v2/loader"
)

func makeTestJobResultSnapshotable(result *results.TestJobResult) *results.TestJobResult {
	result.Duration, _ = time.ParseDuration("0s")
	return result
}

func TestUnmarshalableJobFromYAML(t *testing.T) {
	manifest := `
it: should do something
values:
  - values.yaml
set:
  a.b.c: ABC
  x.y.z: XYZ
asserts:
  - equal:
      path: a.b
      value: c
  - matchRegex:
      path: x.y
      pattern: /z/
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)

	a := assert.New(t)
	a.Equal(tj.Name, "should do something")
	a.Equal(tj.Values, []string{"values.yaml"})
	a.Equal(tj.Set, map[string]any{
		"a.b.c": "ABC",
		"x.y.z": "XYZ",
	})
	assertions := make([]*Assertion, 2)
	assErr := common.YmlUnmarshal(`
  - equal:
      path: a.b
      value: c
  - matchRegex:
      path: x.y
      pattern: /z/
`, &assertions)
	a.NoError(assErr)
	a.Equal(tj.Assertions, assertions)
}

func TestV4RunJobOk(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should work
asserts:
  - equal:
      path: kind
      value: Deployment
    template: templates/deployment.yaml
  - matchRegex:
      path: metadata.name
      pattern: -basic$
    documentSelector:
      path: metadata.name
      value: RELEASE-NAME-basic
    template: templates/deployment.yaml
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)

	cfg := NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	)
	tj.WithConfig(*cfg)
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	cupaloy.SnapshotT(t, makeTestJobResultSnapshotable(testResult))

	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.Equal(2, len(testResult.AssertsResult))
}

func TestV4RunJobWithRenderPathOk(t *testing.T) {
	a := assert.New(t)
	renderPath := "testdebug"
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should work
asserts:
  - equal:
      path: kind
      value: Deployment
    template: templates/deployment.yaml
  - matchRegex:
      path: metadata.name
      pattern: -basic$
    documentSelector:
      path: metadata.name
      value: RELEASE-NAME-basic
    template: templates/deployment.yaml
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)

	cfg := NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
		WithRenderPath(renderPath),
	)
	tj.WithConfig(*cfg)
	testResult := tj.RunV4(&results.TestJobResult{})
	defer func() {
		ferr := os.RemoveAll(renderPath)
		a.NoError(ferr)
	}()

	cupaloy.SnapshotT(t, makeTestJobResultSnapshotable(testResult))

	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.Equal(2, len(testResult.AssertsResult))
	// Check folder contains files
	a.DirExists(renderPath)
}

func TestV4RunJobWithTestJobTemplateOk(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should work
template: templates/deployment.yaml
documentIndex: 0
asserts:
  - equal:
      path: kind
      value: Deployment
  - matchRegex:
      path: metadata.name
      pattern: -basic$
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)

	cfg := NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	)
	tj.WithConfig(*cfg)
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	cupaloy.SnapshotT(t, makeTestJobResultSnapshotable(testResult))

	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.Equal(2, len(testResult.AssertsResult))
}

func TestV4RunJobWithTestJobDocumentSelectorOk(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should work
template: templates/deployment.yaml
documentSelector:
  path: metadata.name
  value: RELEASE-NAME-basic-db
asserts:
  - equal:
      path: kind
      value: Deployment
  - matchRegex:
      path: metadata.name
      pattern: -basic
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)

	cfg := NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	)
	tj.WithConfig(*cfg)
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	cupaloy.SnapshotT(t, makeTestJobResultSnapshotable(testResult))

	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.Equal(2, len(testResult.AssertsResult))
}

func TestV4RunJobWithTestJobTemplatesOk(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should work
templates:
  - templates/deployment.yaml
  - templates/configmap.yaml
asserts:
  - equal:
      path: kind
      value: Deployment
    template: templates/deployment.yaml
  - equal:
      path: kind
      value: ConfigMap
    template: templates/configmap.yaml
  - exists:
      path: metadata.name
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)

	cfg := NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	)
	tj.WithConfig(*cfg)
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	cupaloy.SnapshotT(t, makeTestJobResultSnapshotable(testResult))

	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.Equal(3, len(testResult.AssertsResult))
}

func TestV4RunJobWithTestMissingRequiredValueOk(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should work
set:
  ingress.enabled: true
  service.externalPort: ""
template: templates/ingress.yaml
asserts:
  - failedTemplate:
      errorMessage: The externalPort is required
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)
	cfg := NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	)
	tj.WithConfig(*cfg)
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	cupaloy.SnapshotT(t, makeTestJobResultSnapshotable(testResult))

	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.Equal(1, len(testResult.AssertsResult))
}

func TestV4RunJobWithAssertionFail(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should work
asserts:
  - equal:
      path: kind
      value: WrongKind
    documentIndex: 0
    template: templates/deployment.yaml
  - matchRegex:
      path: metadata.name
      pattern: pattern-not-match
    documentIndex: 0
    template: templates/deployment.yaml
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)

	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{}))
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	cupaloy.SnapshotT(t, makeTestJobResultSnapshotable(testResult))

	a.NoError(testResult.ExecError)
	a.False(testResult.Passed)
	a.Equal(2, len(testResult.AssertsResult))
}

func TestV4RunJobWithAssertionFailFast(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should work
asserts:
  - equal:
      path: kind
      value: WrongKind
    documentIndex: 0
    template: templates/deployment.yaml
  - matchRegex:
      path: metadata.name
      pattern: pattern-not-match
    documentIndex: 0
    template: templates/deployment.yaml
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)

	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	cupaloy.SnapshotT(t, makeTestJobResultSnapshotable(testResult))

	a.NoError(testResult.ExecError)
	a.False(testResult.Passed)
	a.Equal(1, len(testResult.AssertsResult))
}

func TestV4RunJobWithValueSet(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should work
set:
  nameOverride: john-doe
asserts:
  - equal:
      path: metadata.name
      value: RELEASE-NAME-john-doe
    documentIndex: 0
    template: templates/deployment.yaml
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)

	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	cupaloy.SnapshotT(t, makeTestJobResultSnapshotable(testResult))

	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.Equal(1, len(testResult.AssertsResult))
}

func TestV4RunJobWithValuesFile(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should work
values:
  - %s
asserts:
  - equal:
      path: metadata.name
      value: RELEASE-NAME-mary-jane
    documentIndex: 0
    template: templates/deployment.yaml
`
	a := assert.New(t)

	file := path.Join("_scratch", "testjob_test_TestRunJobWithValuesFile.yaml")
	a.Nil(writeToFile("nameOverride: mary-jane", file))
	defer func() {
		ferr := os.RemoveAll(file)
		a.NoError(ferr)
	}()

	var tj TestJob
	common.YmlUnmarshalTestHelper(fmt.Sprintf(manifest, file), &tj, t)
	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	cupaloy.SnapshotT(t, makeTestJobResultSnapshotable(testResult))

	a.FileExists(file)
	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.Equal(1, len(testResult.AssertsResult))
}

func TestV4RunJobWithValuesFileContainingDuplicateKeys(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should accept duplicate keys like helm does
values:
  - %s
asserts:
  - equal:
      path: metadata.name
      value: RELEASE-NAME-mary-jane
    documentIndex: 0
    template: templates/deployment.yaml
`
	a := assert.New(t)

	file := path.Join("_scratch", "testjob_test_TestRunJobWithValuesFileContainingDuplicateKeys.yaml")
	a.Nil(writeToFile("nameOverride: john-doe\nnameOverride: mary-jane\n", file))
	defer func() {
		ferr := os.RemoveAll(file)
		a.NoError(ferr)
	}()

	var tj TestJob
	common.YmlUnmarshalTestHelper(fmt.Sprintf(manifest, file), &tj, t)
	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.Equal(1, len(testResult.AssertsResult))
}

func TestV4RunJobWithReleaseSettings(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should work
release:
  name: my-release
  namespace: test
asserts:
  - equal:
      path: metadata.name
      value: my-release-basic
    documentIndex: 0
    template: templates/deployment.yaml
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)

	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	cupaloy.SnapshotT(t, makeTestJobResultSnapshotable(testResult))

	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.Equal(1, len(testResult.AssertsResult))
}

func TestV4RunJobWithNoCapabilitySettingsEmptyDoc(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should work
asserts:
  - hasDocuments:
      count: 0
    template: templates/crd_backup.yaml
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)
	cfg := NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	)
	tj.WithConfig(*cfg)
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	cupaloy.SnapshotT(t, makeTestJobResultSnapshotable(testResult))

	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.Equal(1, len(testResult.AssertsResult))
}

func TestV4RunJobWithTooLongReleaseName(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: to long releasename
release:
  name: my-very-very-very-very-very-very-very-very-very-very-very-very-release
asserts:
  - hasDocuments:
      count: 1
    template: templates/crd_backup.yaml
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)

	cfg := NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	)
	tj.WithConfig(*cfg)
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	cupaloy.SnapshotT(t, makeTestJobResultSnapshotable(testResult))

	// Error because release name is too long
	a.Error(testResult.ExecError)
	a.False(testResult.Passed)
}

func TestV4RunJobWithCapabilitySettings(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should work
capabilities:
  majorVersion: 1
  minorVersion: 12
  apiVersions:
    - br.dev.local/v1
asserts:
  - hasDocuments:
      count: 1
    template: templates/crd_backup.yaml
`
	var tj TestJob
	unmarshalJobTestHelper(manifest, &tj, t)

	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	cupaloy.SnapshotT(t, makeTestJobResultSnapshotable(testResult))

	a := assert.New(t)
	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.Equal(1, len(testResult.AssertsResult))
}

func TestV4RunJobWithCapabilityApiVersionUnset(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should work
capabilities:
  majorVersion: 1
  minorVersion: 12
  apiVersions:
asserts:
  - hasDocuments:
      count: 1
    template: templates/crd_backup.yaml
`
	var tj TestJob
	unmarshalJobTestHelper(manifest, &tj, t)

	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	a.False(testResult.Passed)
	a.Equal(0, len(tj.Capabilities.APIVersions))
}

func TestV4RunJobWithCapabilityApiVersionNotSet(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should work
capabilities:
  majorVersion: 1
  minorVersion: 12
asserts:
  - hasDocuments:
      count: 1
    template: templates/crd_backup.yaml
`
	var tj TestJob
	unmarshalJobTestHelper(manifest, &tj, t)
	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	a.False(testResult.Passed)
	a.Equal([]string{}, tj.Capabilities.APIVersions)
	a.Equal("12", tj.Capabilities.MinorVersion)
}

func TestV4RunJobWithCapabilityMinorVersionSet(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should work
capabilities:
  minorVersion: 7
asserts:
  - hasDocuments:
      count: 1
    template: templates/crd_backup.yaml
`
	var tj TestJob
	unmarshalJobTestHelper(manifest, &tj, t)

	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	))
	testResult := tj.RunV4(&results.TestJobResult{})
	assert.False(t, testResult.Passed)
	assert.Equal(t, "7", tj.Capabilities.MinorVersion)
}

func TestV4RunJobWithChartSettings(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should work
set:
  image.tag: ""
chart:
  version: 9.9.9+test
  appVersion: 9999
asserts:
  - equal:
      path: metadata.labels.chart
      value: basic-9.9.9_test
    template: templates/deployment.yaml
  - equal:
      path: spec.template.spec.containers[0].image
      value: nginx:9999
    template: templates/deployment.yaml
`
	var tj TestJob
	unmarshalJobTestHelper(manifest, &tj, t)

	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	cupaloy.SnapshotT(t, makeTestJobResultSnapshotable(testResult))

	a := assert.New(t)
	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.Equal(2, len(testResult.AssertsResult))
}

func TestV4RunJobWithFailingTemplate(t *testing.T) {
	c, _ := v2loader.Load(testV4WithFailingTemplateChart)
	manifest := `
it: should load complete chart and validate configMap
release:
  name: ab
asserts:
  - failedTemplate:
      errorMessage:	"error calling include: template: no template \"non-existing-named-template\" associated with template \"gotpl\""
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)
	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	cupaloy.SnapshotT(t, makeTestJobResultSnapshotable(testResult))

	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.Equal(1, len(testResult.AssertsResult))
}

func TestV4RunJobWithSchema(t *testing.T) {
	c, _ := v2loader.Load(testV4WithSchemaChart)
	manifest := `
it: should work
template: templates/dummy.yaml
asserts:
  - failedTemplate:
      errorMessage: "values don't meet the specifications of the schema(s) in the following chart(s):\nwith-schema:\n- at '': missing property 'image'\n"
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)

	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	cupaloy.SnapshotT(t, makeTestJobResultSnapshotable(testResult))

	// Error because not compliant to json schema
	a.Error(testResult.ExecError)
	a.True(testResult.Passed)
	a.Equal(1, len(testResult.AssertsResult))
}

func TestV4RunJobWithSchemaAndNullValue(t *testing.T) {
	c, _ := v2loader.Load(testV4WithSchemaChart)
	manifest := `
it: should work
set:
  image:
    repository: "repo"
    pullPolicy: IfNotPresent
  value: null
asserts:
  - failedTemplate: {}
`
	var tj TestJob
	unmarshalJobTestHelper(manifest, &tj, t)

	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	))
	testResult := tj.RunV4(&results.TestJobResult{})
	cupaloy.SnapshotT(t, makeTestJobResultSnapshotable(testResult))

	a := assert.New(t)
	a.Error(testResult.ExecError)
	a.True(testResult.Passed)
	a.Equal(1, len(testResult.AssertsResult))
}

func TestV4RunJobWithSchemaOk(t *testing.T) {
	c, _ := v2loader.Load(testV4WithSchemaChart)
	manifest := `
it: should work
template: templates/dummy.yaml
set:
  image:
    repository: "repo"
    pullPolicy: IfNotPresent
asserts:
  - notFailedTemplate: {}
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)

	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	cupaloy.SnapshotT(t, makeTestJobResultSnapshotable(testResult))

	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.Equal(1, len(testResult.AssertsResult))
}

func TestV4RunJobWithSkipSchemaValidation(t *testing.T) {
	c, _ := v2loader.Load(testV4WithSchemaChart)
	manifest := `
it: should work with invalid schema when skipped
template: templates/dummy.yaml
asserts:
  - notFailedTemplate: {}
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)

	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
		WithSkipSchemaValidation(true),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	cupaloy.SnapshotT(t, makeTestJobResultSnapshotable(testResult))

	// Should NOT error because schema validation is skipped
	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.Equal(1, len(testResult.AssertsResult))
}

func TestV4RunJobWithSkipSchemaValidationInvalidValues(t *testing.T) {
	c, _ := v2loader.Load(testV4WithSchemaChart)
	manifest := `
it: should work with invalid pullPolicy when schema validation skipped
template: templates/dummy.yaml
set:
  image:
    repository: "repo"
    pullPolicy: "InvalidValue"
asserts:
  - notFailedTemplate: {}
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)

	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
		WithSkipSchemaValidation(true),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	cupaloy.SnapshotT(t, makeTestJobResultSnapshotable(testResult))

	// Should NOT error because schema validation is skipped even though pullPolicy is invalid
	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.Equal(1, len(testResult.AssertsResult))
}

func TestV4RunSubChartWithVersionOverride(t *testing.T) {
	c, _ := v2loader.Load(testV4WithSubChart)
	manifest := `
it: should contain subchart and alias subchart when chart version is explicitly set
chart:
  version: 1.2.3
templates:
- charts/another-postgresql/templates/deployment.yaml
- charts/postgresql/templates/deployment.yaml
asserts:
  - matchRegex:
      path: metadata.labels["chart"]
      pattern: "(.*-)?postgresql-1.2.3"
`
	var tj TestJob
	a := assert.New(t)
	unmarshalJobTestHelper(manifest, &tj, t)

	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.Equal(1, len(testResult.AssertsResult))
}

func TestV4RunSubChartWithoutVersionOverride(t *testing.T) {
	c, _ := v2loader.Load(testV4WithSubChart)
	manifest := `
it: should contain subchart and alias subchart without version override
templates:
- charts/another-postgresql/templates/deployment.yaml
- charts/postgresql/templates/deployment.yaml
asserts:
  - matchRegex:
      path: metadata.labels["chart"]
      pattern: "(.*-)?postgresql-0.8.3"
`
	var tj TestJob
	unmarshalJobTestHelper(manifest, &tj, t)
	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.Equal(1, len(testResult.AssertsResult))
}

func TestModifyChartMetadataVersions(t *testing.T) {
	type ChartVersions struct {
		Version    string
		AppVersion string
	}
	tests := []struct {
		name                 string
		testJob              TestJob
		initialChartVersions ChartVersions
		dependencies         []*v2chart.Chart // List of dependencies to add
		expectedVersions     ChartVersions
	}{
		{
			name: "Override version and propagate to dependencies",
			testJob: TestJob{
				Chart: struct {
					Version    string
					AppVersion string `yaml:"appVersion"`
				}{
					Version:    "1.2.3",
					AppVersion: "1.1.0",
				},
			},
			initialChartVersions: ChartVersions{"1.0.3", "1.0.8"},
			dependencies: []*v2chart.Chart{
				{Metadata: &v2chart.Metadata{Version: "0.1.0"}},
				{Metadata: &v2chart.Metadata{AppVersion: "11.1.0"}},
			},
			expectedVersions: ChartVersions{"1.2.3", "1.1.0"},
		},
		{
			name: "Override appVersion and propagate to dependencies",
			testJob: TestJob{
				Chart: struct {
					Version    string
					AppVersion string `yaml:"appVersion"`
				}{
					AppVersion: "2.0.0",
				},
			},
			initialChartVersions: ChartVersions{AppVersion: "1.0.0"},
			dependencies: []*v2chart.Chart{
				{Metadata: &v2chart.Metadata{AppVersion: "1.0.0"}},
			},
			expectedVersions: ChartVersions{AppVersion: "2.0.0"},
		},
		{
			name: "No overrides when TestJob has empty version and appVersion",
			testJob: TestJob{
				Chart: struct {
					Version    string
					AppVersion string `yaml:"appVersion"`
				}{},
			},
			initialChartVersions: ChartVersions{Version: "0.1.0", AppVersion: "1.0.0"},
			dependencies: []*v2chart.Chart{
				{Metadata: &v2chart.Metadata{Version: "0.1.0", AppVersion: "1.0.0"}},
				{Metadata: &v2chart.Metadata{Version: "0.1.0", AppVersion: "1.0.0"}},
			},
			expectedVersions: ChartVersions{Version: "0.1.0", AppVersion: "1.0.0"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parent := &v2chart.Chart{
				Metadata: &v2chart.Metadata{
					Version:    tt.expectedVersions.Version,
					AppVersion: tt.expectedVersions.AppVersion,
				},
			}

			// Add dependencies charts
			for _, dep := range tt.dependencies {
				parent.AddDependency(dep)
			}

			// Call the method to test
			tt.testJob.ModifyChartMetadata(parent)

			// Assert chart version
			assert.Equal(t, tt.expectedVersions.Version, parent.Metadata.Version)
			assert.Equal(t, tt.expectedVersions.AppVersion, parent.Metadata.AppVersion)

			// Assert dependencies' version and appVersion using the Dependencies() method
			for _, dep := range parent.Dependencies() {
				assert.Equal(t, tt.expectedVersions.Version, dep.Metadata.Version)
				assert.Equal(t, tt.expectedVersions.AppVersion, dep.Metadata.AppVersion)
			}
		})
	}
}

func TestV4RunJobWithTestJobNotesOk(t *testing.T) {
	c, _ := v2loader.Load(testV4WithSubChart)
	manifest := `
it: should generate notes
template: charts/child-chart/templates/NOTES-with-separator.txt
release:
  name: test-unit-notes
  namespace: unit-test
asserts:
 - equalRaw:
     value: |
       -----
       Platform release "test-unit-notes" installed in namespace "unit-test"

       Documentation can be found here: https://docs.example.com/
       -----
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)

	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	a.NoError(testResult.ExecError)
	a.True(testResult.Passed, testResult.AssertsResult)
}

func TestV4RunJobWithWithNotSupportedAssert(t *testing.T) {
	a := assert.New(t)
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should skip when not supported assert is found
template: templates/deployment.yaml
documentIndex: 0
asserts:
  - equal:
      path: kind
      value: Deployment
  - notSupportedAssert:
`
	var tj TestJob
	err := common.YmlUnmarshal(manifest, &tj)
	// Expect an error because of not supported assertion
	a.Error(err)

	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	a.NoError(testResult.ExecError)
	a.Equal(1, len(testResult.AssertsResult))
	a.Equal(testResult.AssertsResult[0].AssertType, "equal")
	a.NotEqual(testResult.AssertsResult[0].AssertType, "notSupportedAssert")
}

func TestV4RunJobPatchArrayValue(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should patch second element
template: templates/configmap.yaml
values:
- %s
set:
 ingress:
  hosts[1]: should-override-second.local
asserts:
  - exists:
      path: data["my.ingress.hosts"]
  - notEqual:
      path: data["my.ingress.hosts"]
      value:
      - null
      - should-override-second.local
  - equal:
      path: data["my.ingress.hosts"]
      value:
      - chart-example-first.local
      - chart-example-second.local
      - chart-example-third.local
`
	a := assert.New(t)
	file := path.Join("_scratch", "test_tmp_values.yaml")
	a.NoError(writeToFile(`
ingress:
  hosts:
    - chart-example-first.local
    - chart-example-second.local
    - chart-example-third.local
`, file))
	defer func() {
		ferr := os.RemoveAll(file)
		a.NoError(ferr)
	}()

	var tj TestJob
	unmarshalJobTestHelper(fmt.Sprintf(manifest, file), &tj, t)

	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.Equal(3, len(testResult.AssertsResult))
}

func TestV4RunJobPatchPointArrayValue(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should patch second element
template: templates/configmap.yaml
values:
- %s
set:
 ingress.hosts[1]: should-override-second.local
asserts:
  - exists:
      path: data["my.ingress.hosts"]
  - equal:
      path: data["my.ingress.hosts"]
      value:
      - null
      - should-override-second.local
  - notEqual:
      path: data["my.ingress.hosts"]
      value:
      - chart-example-first.local
      - should-override-second.local
      - chart-example-third.local
`
	a := assert.New(t)
	file := path.Join("_scratch", "test_tmp_values.yaml")
	a.NoError(writeToFile(`
ingress:
  hosts:
    - chart-example-first.local
    - chart-example-second.local
    - chart-example-third.local
`, file))
	defer func() {
		err := os.RemoveAll(file)
		a.NoError(err)
	}()

	var tj TestJob
	unmarshalJobTestHelper(fmt.Sprintf(manifest, file), &tj, t)

	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.Equal(3, len(testResult.AssertsResult))
}

func TestV4RunJob_TplFunction_Fail_WithoutAssertion(t *testing.T) {
	c := &v2chart.Chart{
		Metadata: &v2chart.Metadata{
			Name:    "moby",
			Version: "1.2.3",
		},
		Templates: []*chartcommon.File{},
		Values:    map[string]any{},
	}

	tests := []struct {
		template *chartcommon.File
		error    error
	}{
		{
			template: &chartcommon.File{Name: "templates/validate.tpl", Data: []byte("{{- fail (printf \"`root`\") }}")},
			error:    errors.New("execution error at (moby/templates/validate.tpl:1:4): `root`"),
		},
		{
			template: &chartcommon.File{Name: "templates/validate.tpl", Data: []byte("{{- fail (printf \"\n`root`\") }}")},
			error:    errors.New("parse error at (moby/templates/validate.tpl:1): unterminated quoted string"),
		},
	}

	a := assert.New(t)

	for _, test := range tests {
		tj := TestJob{}
		c.Templates = []*chartcommon.File{test.template}
		tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
			WithFailFast(true),
		))
		testResult := tj.RunV4(&results.TestJobResult{})
		a.Error(testResult.ExecError)
		a.False(testResult.Passed)
		a.EqualError(testResult.ExecError, test.error.Error())
	}
}

func TestV4RunJob_TplFunction_Fail_WithAssertion(t *testing.T) {
	c := &v2chart.Chart{
		Metadata: &v2chart.Metadata{
			Name:    "moby",
			Version: "1.2.3",
		},
		Templates: []*chartcommon.File{},
		Values:    map[string]any{},
	}

	tests := []struct {
		template *chartcommon.File
		error    error
		expected bool
	}{
		{
			template: &chartcommon.File{Name: "templates/validate.tpl", Data: []byte("{{- fail (printf \"`root`\") }}")},
			error:    nil,
			expected: true,
		},
		{
			template: &chartcommon.File{Name: "templates/validate.tpl", Data: []byte("{{- fail (printf \"\n`root`\") }}")},
			error:    errors.New("parse error at (moby/templates/validate.tpl:1): unterminated quoted string"),
			expected: false,
		},
	}

	manifest := `
it: should validate failure message
template: templates/validate.tpl
asserts:
- failedTemplate:
    errorPattern: "` + "`root`" + `"
`
	var tj TestJob
	unmarshalJobTestHelper(manifest, &tj, t)

	a := assert.New(t)

	for _, test := range tests {
		c.Templates = []*chartcommon.File{test.template}
		tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
			WithFailFast(true),
		))
		testResult := tj.RunV4(&results.TestJobResult{})
		a.Equal(test.expected, testResult.Passed)
		if test.error != nil {
			a.Error(testResult.ExecError)
			a.False(testResult.Passed)
			a.EqualError(testResult.ExecError, test.error.Error())
		} else {
			a.NoError(testResult.ExecError)
			a.True(testResult.Passed)
		}
	}
}

const fileKeyPrefix = "#### file:"

func Test_SplitManifests(t *testing.T) {
	tests := []struct {
		name              string
		input             string
		expectedManifests map[string]string
	}{
		{
			name:  "Single Manifest",
			input: "---\n" + fileKeyPrefix + " test-key\nmanifest1\n", // Literal separator
			expectedManifests: map[string]string{
				"test-key": "manifest1\n",
			},
		},
		{
			name:  "Multiple Manifests",
			input: "---\n" + fileKeyPrefix + " test-key1\nmanifest1\n" + "---\n" + fileKeyPrefix + " test-key2\nmanifest2\n",
			expectedManifests: map[string]string{
				"test-key1": "manifest1\n",
				"test-key2": "manifest2\n",
			},
		},
		{
			name:  "Multi-document Manifest",
			input: "---\n" + fileKeyPrefix + " test-key\nmanifest1\n---\nmanifest2\n",
			expectedManifests: map[string]string{
				"test-key": "manifest1\n---\nmanifest2\n",
			},
		},
		{
			// TODO: should we treat the post-renderer handing us an empty file as "a map of one empty file?"
			// or should we return an empty map?
			name:  "Empty Input",
			input: "",
			expectedManifests: map[string]string{
				"manifest.yaml": "",
			},
		},
		{
			name:  "Manifest with no newline",
			input: "---\n" + fileKeyPrefix + " test-key\nmanifest1",
			expectedManifests: map[string]string{
				"test-key": "manifest1",
			},
		},
		{
			name:  "Manifest with multiple newlines",
			input: "---\n" + fileKeyPrefix + " test-key\nmanifest1\n\n",
			expectedManifests: map[string]string{
				"test-key": "manifest1\n\n",
			},
		},
		{
			name:  "Manifest with net-new content",
			input: "---\nmanifest1\n",
			expectedManifests: map[string]string{
				"manifest.yaml": "---\nmanifest1\n",
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			inputBuffer := bytes.NewBufferString(test.input)
			actualManifests := SplitManifests(inputBuffer)
			assert.Equal(t, test.expectedManifests, actualManifests)
		})
	}
}

func Test_MergeAndPostRenderUsingPlugin(t *testing.T) {
	tests := []struct {
		name           string
		inputManifests map[string]string
		expectedOutput string
		postRenderer   *mockPostRenderer // Use the mock type
		expectedInput  string            // Add expected input for postRenderer
	}{
		{
			name: "With Post-render newlines",
			inputManifests: map[string]string{
				"test-key1": "manifest1\n",
				"test-key2": "manifest2\n",
			},
			expectedOutput: "---\n" + fileKeyPrefix + " test-key1\nmanifest1-modified\n\n---\n" + fileKeyPrefix + " test-key2\nmanifest2-modified\n\n",
			postRenderer:   &mockPostRenderer{},
			expectedInput:  "---\n" + fileKeyPrefix + " test-key1\nmanifest1\n---\n" + fileKeyPrefix + " test-key2\nmanifest2\n", // Input *before* post-rendering
		},
		{
			name: "With Post-render no newlines",
			inputManifests: map[string]string{
				"test-key1": "manifest1\n",
				"test-key2": "manifest2\n",
			},
			expectedOutput: "---\n" + fileKeyPrefix + " test-key1\nmanifest1-modified\n---\n" + fileKeyPrefix + " test-key2\nmanifest2-modified",
			postRenderer:   &mockPostRenderer{},
			expectedInput:  "---\n" + fileKeyPrefix + " test-key1\nmanifest1\n---\n" + fileKeyPrefix + " test-key2\nmanifest2\n", // Input *before* post-rendering
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// Set up the mock expectation *before* calling MergeAndPostRender
			expectedBuffer := bytes.NewBufferString(test.expectedInput)
			test.postRenderer.On("Run", mock.Anything).Return(bytes.NewBufferString(test.expectedOutput), nil).Run(func(args mock.Arguments) {
				arg := args.Get(0).(*bytes.Buffer)
				assert.Equal(t, expectedBuffer.String(), arg.String())
			})

			output, err := MergeAndPostRenderUsingPlugin(test.inputManifests, test.postRenderer)
			assert.NoError(t, err)
			assert.Equal(t, test.expectedOutput, output.String())

			test.postRenderer.AssertExpectations(t) // Verify the mock was called as expected
		})
	}
}

func Test_MergeAndPostRenderUsingExec(t *testing.T) {
	tests := []struct {
		name           string
		inputManifests map[string]string
		expectedOutput string
		postRenderer   *mockPostRenderer // Use the mock type
		expectedInput  string            // Add expected input for postRenderer
	}{
		{
			name: "With Post-render newlines",
			inputManifests: map[string]string{
				"test-key1": "manifest1\n",
				"test-key2": "manifest2\n",
			},
			expectedOutput: "---\n" + fileKeyPrefix + " test-key1\nmanifest1-modified\n\n---\n" + fileKeyPrefix + " test-key2\nmanifest2-modified\n\n",
			postRenderer:   &mockPostRenderer{},
			expectedInput:  "---\n" + fileKeyPrefix + " test-key1\nmanifest1\n---\n" + fileKeyPrefix + " test-key2\nmanifest2\n", // Input *before* post-rendering
		},
		{
			name: "With Post-render no newlines",
			inputManifests: map[string]string{
				"test-key1": "manifest1\n",
				"test-key2": "manifest2\n",
			},
			expectedOutput: "---\n" + fileKeyPrefix + " test-key1\nmanifest1-modified\n---\n" + fileKeyPrefix + " test-key2\nmanifest2-modified",
			postRenderer:   &mockPostRenderer{},
			expectedInput:  "---\n" + fileKeyPrefix + " test-key1\nmanifest1\n---\n" + fileKeyPrefix + " test-key2\nmanifest2\n", // Input *before* post-rendering
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// Set up the mock expectation *before* calling MergeAndPostRender
			expectedBuffer := bytes.NewBufferString(test.expectedInput)
			test.postRenderer.On("Run", mock.Anything).Return(bytes.NewBufferString(test.expectedOutput), nil).Run(func(args mock.Arguments) {
				arg := args.Get(0).(*bytes.Buffer)
				assert.Equal(t, expectedBuffer.String(), arg.String())
			})

			output, err := MergeAndPostRenderUsingExec(test.inputManifests, test.postRenderer)
			assert.NoError(t, err)
			assert.Equal(t, test.expectedOutput, output.String())

			test.postRenderer.AssertExpectations(t) // Verify the mock was called as expected
		})
	}
}

type mockPostRenderer struct {
	mock.Mock
}

func (m *mockPostRenderer) Run(renderedManifests *bytes.Buffer) (*bytes.Buffer, error) {
	args := m.Called(renderedManifests)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*bytes.Buffer), args.Error(1)
}

func TestV4RunJobWithSuccessWhenNoDocumentSelectorSkipEmptyTemplateAndNoTemplatesUnderTest(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should work
release:
  name: my-release
  namespace: test
documentSelector:
  path: kind
  value: SomeKind
  skipEmptyTemplates: true
asserts:
  - equal:
      path: metadata.name
      value: my-release-basic
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)

	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithFailFast(true),
		WithSkipEmptyTemplate(true),
		WithDocumentSelector(&valueutils.DocumentSelector{
			SkipEmptyTemplates: true,
		}),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.Equal(1, len(testResult.AssertsResult))
}

func TestV4RunJobWithSnapshotRecorderDefersCacheWrites(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should snapshot
template: templates/configmap.yaml
asserts:
  - matchSnapshot: {}
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)

	cache := &snapshot.Cache{}
	recorder := cache.NewRecorder()
	tj.WithConfig(*NewTestConfig(c, cache, WithSnapshotRecorder(recorder)))
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.Equal(uint(0), cache.CurrentCount(), "snapshots must stay in the recorder until committed")

	cache.Commit(recorder)
	a.Positive(cache.CurrentCount())
	a.Equal(cache.CurrentCount(), cache.InsertedCount())
}

func TestV4RunJobDebugWritesRenderedManifestsWhenJobDebugSet(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should work
debug: true
asserts:
  - equal:
      path: kind
      value: Deployment
    template: templates/deployment.yaml
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)

	var debugOutput bytes.Buffer
	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithDebugWriter(&debugOutput),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.True(tj.Debug, "debug should be unmarshalled from the test job definition")
	a.Contains(debugOutput.String(), "#### file: basic/templates/deployment.yaml")
	a.Contains(debugOutput.String(), "kind: Deployment")
}

func TestV4RunJobDebugWritesRenderedManifestsWhenSuiteDebugSet(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should work
asserts:
  - equal:
      path: kind
      value: Deployment
    template: templates/deployment.yaml
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)

	var debugOutput bytes.Buffer
	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithDebug(true),
		WithDebugWriter(&debugOutput),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.False(tj.Debug, "the job itself did not opt in; only the suite did")
	a.Contains(debugOutput.String(), "#### file: basic/templates/deployment.yaml")
	a.Contains(debugOutput.String(), "kind: Deployment")
}

func TestV4RunJobDebugWritesNothingWhenDebugNotSet(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	manifest := `
it: should work
asserts:
  - equal:
      path: kind
      value: Deployment
    template: templates/deployment.yaml
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)

	var debugOutput bytes.Buffer
	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithDebugWriter(&debugOutput),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	a.Empty(debugOutput.String(), "no debug output expected when neither job nor suite enables debug")
}

func TestV4RunJobDebugPrintsPostRenderedManifests(t *testing.T) {
	if _, err := exec.LookPath("yq"); err != nil {
		t.Skip("yq is not installed, skipping post-renderer debug test")
	}
	c, _ := v2loader.Load(testV4WithPostRendererChart)
	manifest := `
it: should print the post-rendered manifest
debug: true
postRenderer:
  cmd: "yq"
  args:
    - "eval"
    - '.metadata.annotations.appended="new"'
    - "-"
asserts:
  - equal:
      path: metadata.annotations.appended
      value: new
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)

	var debugOutput bytes.Buffer
	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithDebugWriter(&debugOutput),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	a.NoError(testResult.ExecError)
	a.True(testResult.Passed)
	// debug output must reflect the POST-rendered manifest, not the raw render
	a.Contains(debugOutput.String(), "appended: new")
}

func TestV4RunJobDebugPrintsRenderedManifestsWhenPostRenderFails(t *testing.T) {
	c, _ := v2loader.Load(testV4BasicChart)
	// a post-renderer that always fails, so RunV3 returns early
	manifest := `
it: should still show what was rendered
debug: true
postRenderer:
  cmd: "false"
asserts:
  - equal:
      path: kind
      value: Deployment
    template: templates/deployment.yaml
`
	var tj TestJob
	common.YmlUnmarshalTestHelper(manifest, &tj, t)

	var debugOutput bytes.Buffer
	tj.WithConfig(*NewTestConfig(c, &snapshot.Cache{},
		WithDebugWriter(&debugOutput),
	))
	testResult := tj.RunV4(&results.TestJobResult{})

	a := assert.New(t)
	a.Error(testResult.ExecError, "the failing post-renderer should be reported")
	// the chart itself rendered fine, so debug must still show that output,
	// clearly marked as being from before the post-renderer ran
	a.Contains(debugOutput.String(), "pre-post-render")
	a.Contains(debugOutput.String(), "basic/templates/deployment.yaml")
	a.Contains(debugOutput.String(), "kind: Deployment")
}
