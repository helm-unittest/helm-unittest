package unittest

import (
	"io"
	"os"

	"github.com/helm-unittest/helm-unittest/internal/common"
	"github.com/helm-unittest/helm-unittest/pkg/unittest/coverage"
	"github.com/helm-unittest/helm-unittest/pkg/unittest/snapshot"
	"github.com/helm-unittest/helm-unittest/pkg/unittest/validators"
	"github.com/helm-unittest/helm-unittest/pkg/unittest/valueutils"
	v2chart "helm.sh/helm/v4/pkg/chart/v2"
)

type TestConfig struct {
	targetChart            *v2chart.Chart
	cache                  *snapshot.Cache
	renderPath             string
	failFast               bool
	isSkipEmptyTemplate    bool
	isSkipSchemaValidation bool
	postRenderer           PostRendererConfig
	includeCrds            bool
	coverageTracker        *coverage.Tracker
	snapshotRecorder       *snapshot.Recorder
	debug                  bool
	debugWriter            io.Writer
}

// debugWriterOrDefault returns the writer debug output should be written to,
// falling back to stdout when none was configured.
func (c TestConfig) debugWriterOrDefault() io.Writer {
	if c.debugWriter == nil {
		return os.Stdout
	}
	return c.debugWriter
}

func NewTestConfig(chart *v2chart.Chart, cache *snapshot.Cache, options ...func(*TestConfig)) *TestConfig {
	config := &TestConfig{
		targetChart:            chart,
		cache:                  cache,
		renderPath:             "",
		failFast:               false,
		isSkipEmptyTemplate:    false,
		isSkipSchemaValidation: false,
		postRenderer:           PostRendererConfig{},
		includeCrds:            false,
		debug:                  false,
	}
	for _, option := range options {
		option(config)
	}
	return config
}

type LoadTestOptionsFunc func(*TestConfig)

// WithCoverageTracker enables the extra instrumented render; a nil tracker disables coverage.
func WithCoverageTracker(tr *coverage.Tracker) LoadTestOptionsFunc {
	return func(c *TestConfig) {
		c.coverageTracker = tr
	}
}

// WithSnapshotRecorder makes the test job buffer its snapshot comparisons in the
// recorder instead of writing them to the cache; a nil recorder writes to the cache.
func WithSnapshotRecorder(rec *snapshot.Recorder) LoadTestOptionsFunc {
	return func(c *TestConfig) {
		c.snapshotRecorder = rec
	}
}

func WithFailFast(failFast bool) LoadTestOptionsFunc {
	return func(c *TestConfig) {
		c.failFast = failFast
	}
}

func WithRenderPath(path string) LoadTestOptionsFunc {
	return func(c *TestConfig) {
		c.renderPath = path
	}
}

func WithDocumentSelector(selector *valueutils.DocumentSelector) LoadTestOptionsFunc {
	return func(c *TestConfig) {
		if selector != nil {
			c.isSkipEmptyTemplate = selector.SkipEmptyTemplates
		} else {
			c.isSkipEmptyTemplate = false
		}
	}
}

func WithPostRendererConfig(config PostRendererConfig) LoadTestOptionsFunc {
	return func(c *TestConfig) {
		c.postRenderer = config
	}
}

func WithSkipEmptyTemplate(config bool) LoadTestOptionsFunc {
	return func(c *TestConfig) {
		c.isSkipEmptyTemplate = config
	}
}

func WithIncludeCrds(includeCrds bool) LoadTestOptionsFunc {
	return func(c *TestConfig) {
		c.includeCrds = includeCrds
	}
}

func WithSkipSchemaValidation(skip bool) LoadTestOptionsFunc {
	return func(c *TestConfig) {
		c.isSkipSchemaValidation = skip
	}
}

// WithDebug enables printing of the rendered manifests for every test job in
// the suite. Individual test jobs can opt in on their own via their debug field.
func WithDebug(debug bool) LoadTestOptionsFunc {
	return func(c *TestConfig) {
		c.debug = debug
	}
}

// WithDebugWriter sets where debug output is written to, defaulting to stdout.
func WithDebugWriter(writer io.Writer) LoadTestOptionsFunc {
	return func(c *TestConfig) {
		c.debugWriter = writer
	}
}

type AssertionConfig struct {
	templatesResult        map[string][]common.K8sManifest
	snapshotComparer       validators.SnapshotComparer
	renderSucceed          bool
	failFast               bool
	isSkipEmptyTemplate    bool
	isSkipSchemaValidation bool
	didPostRender          bool
	renderError            error
}

// AssertionConfigBuilder Required to simplify tests
type AssertionConfigBuilder struct {
	TemplatesResult        map[string][]common.K8sManifest
	SnapshotComparer       validators.SnapshotComparer
	RenderSucceed          bool
	FailFast               bool
	DidPostRender          bool
	RenderError            error
	IsSkipEmptyTemplate    bool
	IsSkipSchemaValidation bool
}

func (b AssertionConfigBuilder) Build() AssertionConfig {
	return AssertionConfig{
		templatesResult:        b.TemplatesResult,
		snapshotComparer:       b.SnapshotComparer,
		renderSucceed:          b.RenderSucceed,
		failFast:               b.FailFast,
		didPostRender:          b.DidPostRender,
		renderError:            b.RenderError,
		isSkipEmptyTemplate:    b.IsSkipEmptyTemplate,
		isSkipSchemaValidation: b.IsSkipSchemaValidation,
	}
}
