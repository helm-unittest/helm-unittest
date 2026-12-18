package unittest

import (
	"bytes"
	"strings"
	"testing"

	"github.com/helm-unittest/helm-unittest/pkg/unittest/coverage"
	"github.com/helm-unittest/helm-unittest/pkg/unittest/printer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Regression: an action that aborts the render, such as fail or required, must be credited when a failedTemplate test exercises it.
// The probe of an action has to run before the action, otherwise the abort prevents the hit from being recorded.
func TestV4RunnerCoverageCreditsFailingAction(t *testing.T) {
	buffer := new(bytes.Buffer)
	runner := TestRunner{
		Printer:      printer.NewPrinter(buffer, nil),
		Coverage:     true,
		WithSubChart: true,
		TestFiles:    []string{"tests/*_test.yaml"},
	}

	passed := runner.RunV4([]string{"../../test/data/v3/coverage-fail"})
	require.True(t, passed, buffer.String())
	require.Len(t, runner.coverageReports, 1)

	var configMap coverage.FileCoverage
	found := false
	for _, f := range runner.coverageReports[0].Files {
		if strings.HasSuffix(f.Name, "templates/configmap.yaml") {
			configMap = f
			found = true
		}
	}
	require.True(t, found, "template with the fail action missing from coverage report")
	assert.Equal(t, 2, configMap.Actions.Total, "the fail call and the mode value are the two actions")
	assert.Equal(t, configMap.Actions.Total, configMap.Actions.Covered, "the fail action exercised by the failedTemplate test must be credited")
	assert.Empty(t, configMap.MissedLines, "no line of the template is left uncovered")
	assert.True(t, configMap.Rendered, "a template whose probes were hit counts as used even though its render aborted")
}
