package coverage

import (
	"fmt"
	"strings"
	"testing"
	"text/template/parse"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInstrument_RegistersProbesPerKind(t *testing.T) {
	src := []byte(`
apiVersion: v1
kind: ConfigMap
{{- if .Values.enabled }}
data:
  key: {{ .Values.key }}
{{- else }}
data: {}
{{- end }}
{{- range $i, $v := .Values.list }}
  - item-{{ $i }}: {{ $v }}
{{- end }}
{{- with .Values.opt }}
  optional: {{ .name }}
{{- end }}
`)

	tr := NewTrackerForTest(t)
	instr, meta := tr.Instrument("templates/cm.yaml", src)
	require.NoError(t, meta.ParseError)

	var actions, branches, loops int
	for _, idx := range meta.ProbeIdxs {
		switch tr.probes[idx].Kind {
		case ProbeAction:
			actions++
		case ProbeBranch:
			branches++
		case ProbeLoop:
			loops++
		}
	}
	assert.GreaterOrEqual(t, actions, 3, "should see multiple action probes (variable references)")
	assert.Equal(t, 3, branches, "if + else + with should produce 3 branch probes")
	assert.Equal(t, 1, loops, "range body should produce 1 loop probe")

	for _, idx := range meta.ProbeIdxs {
		assert.Contains(t, string(instr), fmt.Sprintf("{{ %s %d }}", probeFuncName, idx))
	}
}

func TestInstrument_PreservesDefineBlocks(t *testing.T) {
	src := []byte(`{{- define "myapp.labels" -}}
app: myapp
{{- if .Values.extra }}
extra: yes
{{- end }}
{{- end -}}`)

	tr := NewTrackerForTest(t)
	instr, meta := tr.Instrument("templates/_helpers.tpl", src)
	require.NoError(t, meta.ParseError)

	assert.Contains(t, string(instr), `{{- define "myapp.labels"`)
	assert.Contains(t, string(instr), "{{- end -}}")
	assert.NotEmpty(t, meta.ProbeIdxs)
}

func TestInstrument_TemplateWithParseError(t *testing.T) {
	src := []byte(`{{ if .Values.x }}{{ /* missing end */ `)

	tr := NewTrackerForTest(t)
	out, meta := tr.Instrument("templates/broken.yaml", src)
	assert.Error(t, meta.ParseError, "parse error should be recorded")
	assert.Equal(t, src, out, "broken template should be returned unchanged")
	assert.Empty(t, meta.ProbeIdxs)
}

func TestInstrument_EmitsNoOutputTokens(t *testing.T) {
	tr := NewTrackerForTest(t)
	instr, meta := tr.Instrument("templates/cm.yaml", []byte("data: {{ .Values.x }}\n"))
	require.NoError(t, meta.ParseError)
	require.NotEmpty(t, meta.ProbeIdxs)
	assert.Contains(t, string(instr), fmt.Sprintf("{{ %s %d }}", probeFuncName, meta.ProbeIdxs[0]))
	assert.NotContains(t, string(instr), "__HELMCOV", "legacy output tokens must be gone")
}

// A literal "{" (a shell brace) before a left-trimmed action must not reconstruct into "{{{", which the template parser rejects.
func TestInstrument_AvoidsBraceCollisionAfterTrim(t *testing.T) {
	src := []byte("foo() {\n{{- if .x }}\nbar\n{{- end }}\n}\n")
	tr := NewTrackerForTest(t)
	instr, meta := tr.Instrument("templates/cm.yaml", src)
	require.NoError(t, meta.ParseError)
	require.NotEmpty(t, meta.ProbeIdxs)

	assert.NotContains(t, string(instr), "{{{")
	tree := parse.New("x", nil)
	tree.Mode = parse.SkipFuncCheck
	_, err := tree.Parse(string(instr), "{{", "}}", map[string]*parse.Tree{})
	require.NoError(t, err, "instrumented output must parse")
}

func TestPositionLineCol(t *testing.T) {
	data := []byte("ab\ncd\nef")
	offsets := computeLineOffsets(data)

	cases := []struct {
		pos      int
		wantLine int
		wantCol  int
	}{
		{0, 1, 1},
		{1, 1, 2},
		{2, 1, 3},
		{3, 2, 1},
		{6, 3, 1},
		{7, 3, 2},
	}
	for _, c := range cases {
		l, col := positionLineCol(offsets, c.pos)
		assert.Equal(t, c.wantLine, l, "line for pos %d", c.pos)
		assert.Equal(t, c.wantCol, col, "col for pos %d", c.pos)
	}
}

// NewTrackerForTest returns an empty tracker with no chart attached, suitable
// for exercising Instrument in isolation.
func NewTrackerForTest(t *testing.T) *Tracker {
	t.Helper()
	return &Tracker{
		chartName:     "test",
		templateMetas: map[string]TemplateMeta{},
	}
}

// The probe of an action must precede the action, otherwise an action that aborts the render (fail, required) is never credited.
func TestInstrument_EmitsActionProbeBeforeAction(t *testing.T) {
	tr := NewTrackerForTest(t)
	instr, meta := tr.Instrument("templates/cm.yaml", []byte("{{ fail \"boom\" }}\n{{ template \"myapp.labels\" . }}\n"))
	require.NoError(t, meta.ParseError)
	require.Len(t, meta.ProbeIdxs, 2)

	out := string(instr)
	failProbe := strings.Index(out, fmt.Sprintf("{{ %s %d }}", probeFuncName, meta.ProbeIdxs[0]))
	failAction := strings.Index(out, `{{fail "boom"}}`)
	templateProbe := strings.Index(out, fmt.Sprintf("{{ %s %d }}", probeFuncName, meta.ProbeIdxs[1]))
	templateCall := strings.Index(out, `{{template "myapp.labels" .}}`)
	require.NotEqual(t, -1, failProbe)
	require.NotEqual(t, -1, failAction)
	require.NotEqual(t, -1, templateProbe)
	require.NotEqual(t, -1, templateCall)
	assert.Less(t, failProbe, failAction, "action probe must be emitted before the action")
	assert.Less(t, templateProbe, templateCall, "template-call probe must be emitted before the call")
}
