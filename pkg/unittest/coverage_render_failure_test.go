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

func TestV4RunnerCoverageRenderWarnings(t *testing.T) {
	t.Setenv("GOTMPDIR", ".")
	chartDir := t.TempDir()
	writeFile := func(rel, content string) {
		path := filepath.Join(chartDir, rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	writeFile("Chart.yaml", "apiVersion: v2\nname: coverage-render-failure\nversion: 0.1.0\n")
	writeFile("values.yaml", "{}\n")
	writeFile("values.schema.json", `{"type":"object","properties":{"name":{"type":"string"}}}`)
	writeFile("templates/cm.yaml", `apiVersion: v1
kind: ConfigMap
metadata:
  name: {{ default "name" .Values.name }}
data:
  {{ if .Values.checkCoverage }}
  probe: {{ tpl "{{ if false }}{{ covprobe 0 }}{{ end }}" . }}
  {{ end }}
  value: {{ required "boom" .Values.value }}
`)
	writeFile("tests/cm_test.yaml", `suite: cm
templates:
  - templates/cm.yaml
tests:
  - it: matched guard
    asserts:
      - failedTemplate:
          errorMessage: boom
  - it: matched schema
    set:
      name: false
    asserts:
      - failedTemplate:
          errorPattern: ".*name.*"
  - it: different coverage error
    set:
      checkCoverage: true
    asserts:
      - failedTemplate: {}
  - it: unexpected failure
    asserts:
      - isKind:
          of: ConfigMap
`)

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
	assert.False(t, runner.RunV4([]string{chartDir}))

	assert.NotContains(t, logBuf.String(), "matched guard")
	assert.NotContains(t, logBuf.String(), "matched schema")
	assert.Contains(t, logBuf.String(), "unexpected failure")
	assert.Contains(t, logBuf.String(), "different coverage error")
}
