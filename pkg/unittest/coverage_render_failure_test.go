package unittest_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	log "github.com/sirupsen/logrus"

	. "github.com/helm-unittest/helm-unittest/pkg/unittest"
	"github.com/helm-unittest/helm-unittest/pkg/unittest/printer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestV4RunnerCoverageRenderFailureLogging(t *testing.T) {
	for _, tc := range []struct {
		name        string
		assertion   string
		wantWarning bool
	}{
		{"expected failure", "errorMessage: boom", false},
		{"mismatched failure", "errorMessage: different", true},
		{"wildcard failure", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testCoverageRenderFailureLogging(t, tc.assertion, tc.wantWarning)
		})
	}
}

func testCoverageRenderFailureLogging(t *testing.T, assertion string, wantWarning bool) {
	t.Helper()
	t.Setenv("GOTMPDIR", ".")
	chartDir := t.TempDir()
	writeFile := func(rel, content string) {
		path := filepath.Join(chartDir, rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	writeFile("Chart.yaml", "apiVersion: v2\nname: coverage-render-failure\nversion: 0.1.0\n")
	writeFile("values.yaml", "{}\n")
	writeFile("templates/cm.yaml", "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: {{ required \"boom\" nil }}\n")
	writeFile("tests/cm_test.yaml", "suite: cm\ntemplates:\n  - templates/cm.yaml\ntests:\n  - it: fails\n    asserts:\n      - failedTemplate: {"+assertion+"}\n")

	logBuf := new(bytes.Buffer)
	origOut, origLevel := log.StandardLogger().Out, log.GetLevel()
	log.SetOutput(logBuf)
	log.SetLevel(log.WarnLevel)
	defer func() {
		log.SetOutput(origOut)
		log.SetLevel(origLevel)
	}()

	buffer := new(bytes.Buffer)
	runner := TestRunner{
		Printer:      printer.NewPrinter(buffer, nil),
		Coverage:     true,
		WithSubChart: true,
		TestFiles:    []string{"tests/*_test.yaml"},
	}
	assert.Equal(t, !wantWarning, runner.RunV4([]string{chartDir}), buffer.String())

	if wantWarning {
		assert.Contains(t, logBuf.String(), "coverage render failed")
	} else {
		assert.NotContains(t, logBuf.String(), "coverage render failed")
	}
}
