package unittest

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"weak"

	"github.com/helm-unittest/helm-unittest/pkg/unittest/printer"
	"github.com/stretchr/testify/assert"
	v2loader "helm.sh/helm/v4/pkg/chart/v2/loader"
)

// buildRetentionGroups creates one snapshot-file group per generated suite.
// The returned groups are the only strong owners of the parsed suites; the
// weak pointers let the test observe when completed suites become collectable.
func buildRetentionGroups(t *testing.T, chartDir string, count int) ([]*suiteGroup, []weak.Pointer[TestSuite]) {
	t.Helper()
	chart, err := v2loader.Load(chartDir)
	if err != nil {
		t.Fatalf("failed to load fixture chart: %v", err)
	}
	suiteYAML := `suite: retention %d
templates:
  - templates/configmap.yaml
tests:
  - it: renders a configmap
    asserts:
      - isKind:
          of: ConfigMap
`
	var suites []*TestSuite
	for i := 0; i < count; i++ {
		name := filepath.Join(chartDir, "tests", fmt.Sprintf("retention%d_test.yaml", i))
		if err := os.WriteFile(name, []byte(fmt.Sprintf(suiteYAML, i)), 0644); err != nil {
			t.Fatalf("failed to write suite file: %v", err)
		}
		parsed, err := ParseTestSuiteFile(name, chart.Name(), true, nil)
		if err != nil {
			t.Fatalf("failed to parse suite file %s: %v", name, err)
		}
		suites = append(suites, parsed...)
	}
	groups := groupSuitesBySnapshotFile(suites)
	if len(groups) != count {
		t.Fatalf("expected %d groups, got %d", count, len(groups))
	}
	weakSuites := make([]weak.Pointer[TestSuite], 0, count)
	for _, group := range groups {
		weakSuites = append(weakSuites, weak.Make(group.suites[0]))
	}
	return groups, weakSuites
}

// TestParallelRunnerReleasesCompletedSuiteReferences verifies that parallel
// suite execution transfers suite ownership to its workers and clears the
// caller-visible group slice, so completed suites are not kept reachable by the
// runner. Before the fix the runner's groups slice retained every completed
// suite (and all per-case config/manifests on it) for the whole run.
func TestParallelRunnerReleasesCompletedSuiteReferences(t *testing.T) {
	chartDir := copyChartToTemp(t, internalTestCasesChart)
	chart, err := v2loader.Load(chartDir)
	if err != nil {
		t.Fatalf("failed to load chart: %v", err)
	}

	const suiteCount = 4
	groups, weakSuites := buildRetentionGroups(t, chartDir, suiteCount)

	buffer := new(bytes.Buffer)
	tr := &TestRunner{
		Printer:    printer.NewPrinter(buffer, nil),
		MaxWorkers: 1,
	}
	passed := tr.runV4SuiteGroupsParallel(groups, chart, 1, nil)
	assert.True(t, passed, buffer.String())

	// The runner must not leave suite references behind in the group slice.
	// Keep the groups slice alive across the collections so this observes what
	// the runner left in the caller's slice, not normal caller-frame death.
	runtime.GC()
	runtime.GC()
	collected := 0
	for _, weakSuite := range weakSuites {
		if weakSuite.Value() == nil {
			collected++
		}
	}
	runtime.KeepAlive(groups)
	assert.Equal(t, suiteCount, collected,
		"all completed suites must be collectable after the parallel runner clears its group references")
}
