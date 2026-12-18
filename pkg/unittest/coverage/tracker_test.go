package coverage_test

import (
	"context"
	"strings"
	"testing"

	. "github.com/helm-unittest/helm-unittest/pkg/unittest/coverage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	chartcommon "helm.sh/helm/v4/pkg/chart/common"
	chartcommonutil "helm.sh/helm/v4/pkg/chart/common/util"
	v2chart "helm.sh/helm/v4/pkg/chart/v2"
	v4engine "helm.sh/helm/v4/pkg/engine"
)

func buildTestChart(name string, templates map[string]string) *v2chart.Chart {
	c := &v2chart.Chart{
		Metadata: &v2chart.Metadata{
			Name:       name,
			Version:    "0.0.1",
			APIVersion: v2chart.APIVersionV2,
		},
	}
	for n, body := range templates {
		c.Templates = append(c.Templates, &chartcommon.File{Name: n, Data: []byte(body)})
	}
	return c
}

func TestTracker_BranchHitsDifferByValues(t *testing.T) {
	chart := buildTestChart("covtest", map[string]string{
		"templates/cm.yaml": `apiVersion: v1
kind: ConfigMap
metadata:
  name: cm
data:
{{- if .Values.enabled }}
  flag: "on"
{{- else }}
  flag: "off"
{{- end }}
{{- range $k, $v := .Values.items }}
  {{ $k }}: {{ $v | quote }}
{{- end }}
`,
	})

	tracker := NewTracker(chart)
	require.True(t, tracker.HasProbes())

	render := func(values map[string]any) {
		instrumented := tracker.InstrumentedChart()
		vals, err := chartcommonutil.ToRenderValues(instrumented, values, chartcommon.ReleaseOptions{
			Name:      "rel",
			Namespace: "ns",
			IsInstall: true,
		}, nil)
		require.NoError(t, err)
		out, err := v4engine.Engine{CustomTemplateFuncs: tracker.ProbeFuncMap()}.RenderWithContext(context.Background(), instrumented, vals)
		require.NoError(t, err)
		tracker.Absorb(out)
	}

	render(map[string]any{"enabled": true, "items": map[string]any{"a": "1"}})
	render(map[string]any{"enabled": false})

	cov := tracker.Snapshot()
	require.Len(t, cov.Files, 1)
	f := cov.Files[0]

	assert.Equal(t, 2, f.Branches.Covered, "if + else should both have been hit")
	assert.Equal(t, 2, f.Branches.Total)
	assert.Equal(t, 1, f.Loops.Covered)
	assert.Equal(t, 1, f.Loops.Total)
	assert.Equal(t, f.Actions.Total, cov.Totals.Actions.Total)
	assert.Equal(t, f.Branches.Covered, cov.Totals.Branches.Covered)
}

func TestTracker_UncoveredLinesReported(t *testing.T) {
	chart := buildTestChart("covtest", map[string]string{
		"templates/cm.yaml": `apiVersion: v1
kind: ConfigMap
data:
{{- if .Values.enabled }}
  yes: "1"
{{- else }}
  no: "1"
{{- end }}
`,
	})

	tracker := NewTracker(chart)
	instrumented := tracker.InstrumentedChart()

	vals, err := chartcommonutil.ToRenderValues(instrumented, map[string]any{"enabled": true}, chartcommon.ReleaseOptions{
		Name:      "rel",
		Namespace: "ns",
		IsInstall: true,
	}, nil)
	require.NoError(t, err)
	out, err := v4engine.Engine{CustomTemplateFuncs: tracker.ProbeFuncMap()}.RenderWithContext(context.Background(), instrumented, vals)
	require.NoError(t, err)
	tracker.Absorb(out)

	cov := tracker.Snapshot()
	require.Len(t, cov.Files, 1)
	assert.NotEmpty(t, cov.Files[0].MissedLines)
}

func TestTracker_RenderedFlag(t *testing.T) {
	// Chart with three templates:
	//   live.yaml  — renders unconditionally (always non-empty)
	//   gated.yaml — content wrapped in `{{ if .Values.on }}…{{ end }}`
	//   static.yaml — plain YAML with no Go-template actions at all
	chart := buildTestChart("covtest", map[string]string{
		"templates/live.yaml": `apiVersion: v1
kind: ConfigMap
metadata:
  name: live
`,
		"templates/gated.yaml": `{{- if .Values.on }}
apiVersion: v1
kind: ConfigMap
metadata:
  name: gated
{{- end }}
`,
		"templates/static.yaml": `apiVersion: v1
kind: ConfigMap
metadata:
  name: static
`,
	})

	tracker := NewTracker(chart)
	instrumented := tracker.InstrumentedChart()

	vals, err := chartcommonutil.ToRenderValues(instrumented, map[string]any{}, chartcommon.ReleaseOptions{
		Name: "rel", Namespace: "ns", IsInstall: true,
	}, nil)
	require.NoError(t, err)
	out, err := v4engine.Engine{CustomTemplateFuncs: tracker.ProbeFuncMap()}.RenderWithContext(context.Background(), instrumented, vals)
	require.NoError(t, err)
	tracker.Absorb(out)

	cov := tracker.Snapshot()
	byName := map[string]FileCoverage{}
	for _, f := range cov.Files {
		byName[f.Name] = f
	}

	assert.True(t, byName["covtest/templates/live.yaml"].Rendered,
		"live.yaml renders content unconditionally")
	assert.True(t, byName["covtest/templates/static.yaml"].Rendered,
		"static.yaml has no probes but renders non-empty content")
	assert.False(t, byName["covtest/templates/gated.yaml"].Rendered,
		"gated.yaml renders empty when .Values.on is false")
}

func TestTracker_WithSubcharts_FalseSkipsSubchartTemplates(t *testing.T) {
	parent := buildTestChart("parentchart", map[string]string{
		"templates/cm.yaml": `apiVersion: v1
kind: ConfigMap
metadata:
  labels:
    team: {{ include "sub.label" . }}
`,
	})
	sub := buildTestChart("subchart", map[string]string{
		"templates/_helpers.tpl": `{{- define "sub.label" -}}
{{- .Values.team | default "default" -}}
{{- end -}}`,
		"templates/svc.yaml": `apiVersion: v1
kind: Service
metadata:
  name: sub-svc
`,
	})
	parent.SetDependencies(sub)

	tracker := NewTracker(parent, WithSubcharts(false))
	instrumented := tracker.InstrumentedChart()

	// The instrumented chart must still carry the subchart so the parent's
	// `include` call resolves at render time.
	require.Len(t, instrumented.Dependencies(), 1, "subchart still attached")

	vals, err := chartcommonutil.ToRenderValues(instrumented, map[string]any{}, chartcommon.ReleaseOptions{
		Name: "rel", Namespace: "ns", IsInstall: true,
	}, nil)
	require.NoError(t, err)
	out, err := v4engine.Engine{CustomTemplateFuncs: tracker.ProbeFuncMap()}.RenderWithContext(context.Background(), instrumented, vals)
	require.NoError(t, err)
	tracker.Absorb(out)

	cov := tracker.Snapshot()
	for _, f := range cov.Files {
		assert.NotContains(t, f.Name, "/charts/subchart/",
			"subchart template %q must not appear when WithSubcharts(false)", f.Name)
	}
	// Parent chart's own template is still there.
	var sawParent bool
	for _, f := range cov.Files {
		if f.Name == "parentchart/templates/cm.yaml" {
			sawParent = true
		}
	}
	assert.True(t, sawParent, "parent template should still be reported")
}

func TestTracker_WithSubcharts_DefaultIncludes(t *testing.T) {
	// Same chart but with subcharts enabled (default) — subchart templates
	// must show up in the report.
	parent := buildTestChart("parentchart", map[string]string{
		"templates/cm.yaml": `apiVersion: v1
kind: ConfigMap
metadata:
  labels:
    team: {{ include "sub.label" . }}
`,
	})
	sub := buildTestChart("subchart", map[string]string{
		"templates/_helpers.tpl": `{{- define "sub.label" -}}
{{- .Values.team | default "default" -}}
{{- end -}}`,
	})
	parent.SetDependencies(sub)

	tracker := NewTracker(parent) // default: WithSubcharts(true)
	cov := tracker.Snapshot()

	var sawSub bool
	for _, f := range cov.Files {
		if strings.Contains(f.Name, "/charts/subchart/") {
			sawSub = true
		}
	}
	assert.True(t, sawSub, "subchart template should appear by default")
}

func TestTracker_PartialTemplateInstrumented(t *testing.T) {
	chart := buildTestChart("covtest", map[string]string{
		"templates/_helpers.tpl": `{{- define "covtest.label" -}}
{{- if .Values.team }}{{ .Values.team }}{{- else }}default{{- end }}
{{- end -}}`,
		"templates/cm.yaml": `apiVersion: v1
kind: ConfigMap
metadata:
  name: cm
  labels:
    team: {{ include "covtest.label" . }}
`,
	})

	tracker := NewTracker(chart)
	instrumented := tracker.InstrumentedChart()
	vals, err := chartcommonutil.ToRenderValues(instrumented, map[string]any{}, chartcommon.ReleaseOptions{
		Name:      "rel",
		Namespace: "ns",
		IsInstall: true,
	}, nil)
	require.NoError(t, err)
	out, err := v4engine.Engine{CustomTemplateFuncs: tracker.ProbeFuncMap()}.RenderWithContext(context.Background(), instrumented, vals)
	require.NoError(t, err)
	tracker.Absorb(out)

	cov := tracker.Snapshot()
	// Both files should appear in the report.
	require.Len(t, cov.Files, 2)
	// Only the else branch in _helpers.tpl was exercised (no .Values.team).
	var helperFile *FileCoverage
	for i := range cov.Files {
		if cov.Files[i].Name == "covtest/templates/_helpers.tpl" {
			helperFile = &cov.Files[i]
		}
	}
	require.NotNil(t, helperFile, "helpers.tpl should be tracked")
	assert.Equal(t, 1, helperFile.Branches.Covered, "only the else branch ran")
	assert.Equal(t, 2, helperFile.Branches.Total)
}

// A partial whose define body holds no action, branch or loop is used once a template includes it; it was always reported unused before.
func TestTracker_StaticPartialRenderedWhenIncluded(t *testing.T) {
	chart := buildTestChart("covtest", map[string]string{
		"templates/_static.tpl": `{{ define "covtest.static" }}
<tracing>
  <enabled>true</enabled>
</tracing>
{{ end }}`,
		"templates/_unused.tpl": `{{- define "covtest.unused" -}}
<unused/>
{{- end -}}`,
		"templates/cm.yaml": `apiVersion: v1
kind: ConfigMap
metadata:
  name: cm
data:
  tracing.xml: |-
    {{- include "covtest.static" . | nindent 4 }}
`,
	})

	tracker := NewTracker(chart)
	instrumented := tracker.InstrumentedChart()
	vals, err := chartcommonutil.ToRenderValues(instrumented, map[string]any{}, chartcommon.ReleaseOptions{
		Name: "rel", Namespace: "ns", IsInstall: true,
	}, nil)
	require.NoError(t, err)
	out, err := v4engine.Engine{CustomTemplateFuncs: tracker.ProbeFuncMap()}.RenderWithContext(context.Background(), instrumented, vals)
	require.NoError(t, err)
	tracker.Absorb(out)

	// The coverage render must reproduce the plain render byte for byte, whitespace around the define body included.
	plainVals, err := chartcommonutil.ToRenderValues(chart, map[string]any{}, chartcommon.ReleaseOptions{
		Name: "rel", Namespace: "ns", IsInstall: true,
	}, nil)
	require.NoError(t, err)
	plain, err := v4engine.Engine{}.RenderWithContext(context.Background(), chart, plainVals)
	require.NoError(t, err)
	assert.Contains(t, plain["covtest/templates/cm.yaml"], "<enabled>true</enabled>")
	assert.Equal(t, plain["covtest/templates/cm.yaml"], out["covtest/templates/cm.yaml"], "the define probe must not change the output")

	cov := tracker.Snapshot()
	byName := map[string]FileCoverage{}
	for _, f := range cov.Files {
		byName[f.Name] = f
	}

	static := byName["covtest/templates/_static.tpl"]
	assert.True(t, static.Rendered, "an included static partial is used")
	assert.Equal(t, 0, static.Actions.Total, "the define probe is not an action")
	assert.Empty(t, static.Lines, "the define probe adds no line data")
	assert.Empty(t, static.MissedLines)

	unused := byName["covtest/templates/_unused.tpl"]
	assert.False(t, unused.Rendered, "a partial nobody includes stays unused")
	assert.Empty(t, unused.MissedLines, "an unused define is not an uncovered line")
}
