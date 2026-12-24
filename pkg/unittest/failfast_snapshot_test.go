package unittest_test

import (
	"os"
	"path/filepath"
	"testing"

	. "github.com/helm-unittest/helm-unittest/pkg/unittest"
	"github.com/stretchr/testify/assert"
)

// writeFailfastSnapshotChart writes a chart whose single test compares the document
// count and then matches a snapshot.
func writeFailfastSnapshotChart(t *testing.T, values string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"Chart.yaml":         "apiVersion: v2\nname: ff\nversion: 0.1.0\n",
		"values.yaml":        values,
		"templates/cm.yaml":  "{{- range .Values.items }}\n---\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: {{ . }}\n{{- end }}\n",
		"tests/ff_test.yaml": "suite: ff\ntemplates:\n  - templates/cm.yaml\ntests:\n  - it: snapshot after docs count\n    asserts:\n      - hasDocuments:\n          count: 2\n      - matchSnapshot: {}\n",
	}
	for name, content := range files {
		path := filepath.Join(dir, name)
		assert.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		assert.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	return dir, filepath.Join(dir, "tests", "__snapshot__", "ff_test.yaml.snap")
}

// When --failfast stops a test case at an earlier assertion, its snapshot assertions
// never run, so the stored snapshots of that case must not be deleted (#1008).
func TestV4RunnerFailfastKeepsSnapshotsOfAssertionsThatDidNotRun(t *testing.T) {
	a := assert.New(t)
	chartDir, snapPath := writeFailfastSnapshotChart(t, "items: [a, b]\n")

	passed, output := runFixture(chartDir, "tests/*_test.yaml", func(r *TestRunner) { r.UpdateSnapshot = true })
	a.True(passed, output)
	before, err := os.ReadFile(snapPath)
	a.NoError(err)
	a.Contains(string(before), "name: b")

	// Render one more document so hasDocuments fails before matchSnapshot runs.
	a.NoError(os.WriteFile(filepath.Join(chartDir, "values.yaml"), []byte("items: [a, b, c]\n"), 0o644))

	for _, configure := range []func(*TestRunner){
		func(r *TestRunner) { r.Failfast = true },
		func(r *TestRunner) { r.Failfast = true; testLevel(r) },
	} {
		passed, output = runFixture(chartDir, "tests/*_test.yaml", configure)
		a.False(passed, output)

		after, err := os.ReadFile(snapPath)
		a.NoError(err)
		a.Equal(string(before), string(after), "failfast must not rewrite the snapshot file")
	}
}

// Without --failfast the snapshot assertion still runs, so a changed snapshot is
// still compared and reported.
func TestV4RunnerWithoutFailfastStillComparesSnapshots(t *testing.T) {
	a := assert.New(t)
	chartDir, _ := writeFailfastSnapshotChart(t, "items: [a, b]\n")

	passed, output := runFixture(chartDir, "tests/*_test.yaml", func(r *TestRunner) { r.UpdateSnapshot = true })
	a.True(passed, output)

	a.NoError(os.WriteFile(filepath.Join(chartDir, "values.yaml"), []byte("items: [a, b, c]\n"), 0o644))
	passed, output = runFixture(chartDir, "tests/*_test.yaml", nil)
	a.False(passed, output)
	a.Contains(output, "Snapshot:    3 passed, 3 total")
}
