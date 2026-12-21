package unittest

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/helm-unittest/helm-unittest/pkg/unittest/printer"
	"github.com/helm-unittest/helm-unittest/pkg/unittest/results"
	"github.com/helm-unittest/helm-unittest/pkg/unittest/snapshot"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	v2chart "helm.sh/helm/v4/pkg/chart/v2"
	v2loader "helm.sh/helm/v4/pkg/chart/v2/loader"
)

// requireNoPersistentExecutionState verifies that execution-scoped config was
// not stored on the parsed suite tree. Persistent jobs and assertions must stay
// free of chart copies, snapshot caches/recorders, parsed manifests and
// snapshot comparers after every execution.
func requireNoPersistentExecutionState(t *testing.T, suites []*TestSuite) {
	t.Helper()
	for _, suite := range suites {
		for jobIdx, testJob := range suite.Tests {
			if testJob == nil {
				continue
			}
			assert.Nil(t, testJob.config.targetChart,
				"suite %q job %d (%q) retained a chart copy", suite.Name, jobIdx, testJob.Name)
			assert.Nil(t, testJob.config.cache,
				"suite %q job %d (%q) retained a snapshot cache", suite.Name, jobIdx, testJob.Name)
			assert.Nil(t, testJob.config.snapshotRecorder,
				"suite %q job %d (%q) retained a snapshot recorder", suite.Name, jobIdx, testJob.Name)
			assert.Equal(t, TestConfig{}, testJob.config,
				"suite %q job %d (%q) retained execution config", suite.Name, jobIdx, testJob.Name)
			for assertionIdx, assertion := range testJob.Assertions {
				if assertion == nil {
					continue
				}
				assert.Nil(t, assertion.config.templatesResult,
					"suite %q job %d assertion %d retained parsed manifests", suite.Name, jobIdx, assertionIdx)
				assert.Nil(t, assertion.config.snapshotComparer,
					"suite %q job %d assertion %d retained a snapshot comparer", suite.Name, jobIdx, assertionIdx)
				assert.Equal(t, AssertionConfig{}, assertion.config,
					"suite %q job %d assertion %d retained execution config", suite.Name, jobIdx, assertionIdx)
			}
		}
	}
}

// TestRunV4TestJobDoesNotRetainConfigOnTestJob verifies that running a suite
// does not attach the per-case chart copy, snapshot cache or recorder to the
// persistent parsed TestJob. The config is execution-scoped and must be dropped
// when runV4TestJob returns.
func TestRunV4TestJobDoesNotRetainConfigOnTestJob(t *testing.T) {
	for _, workers := range []int{0, 3} {
		name := "sequential"
		if workers > 0 {
			name = "parallel_test_level"
		}
		t.Run(name, func(t *testing.T) {
			suite, chart, cache := prepareFixtureSuite(t, "tests/cases_test.yaml", workers, true, nil)
			result := suite.RunV4(chart, cache, false, "", &results.TestSuiteResult{})
			assert.NotEmpty(t, result)
			assert.NotEmpty(t, result.TestsResult)

			for idx, testJob := range suite.Tests {
				assert.Nil(t, testJob.config.targetChart, "case %d must not retain its chart copy", idx)
				assert.Nil(t, testJob.config.cache, "case %d must not retain the snapshot cache", idx)
				assert.Nil(t, testJob.config.snapshotRecorder, "case %d must not retain its snapshot recorder", idx)
			}
			requireNoPersistentExecutionState(t, []*TestSuite{suite})
		})
	}
}

// TestRunV4TestJobDoesNotRetainAssertionExecutionState verifies that completed
// assertions do not keep the parsed rendered manifests or snapshot comparer on
// the persistent Assertion objects that parsed TestJob keeps for the whole run.
func TestRunV4TestJobDoesNotRetainAssertionExecutionState(t *testing.T) {
	for _, workers := range []int{0, 3} {
		name := "sequential"
		if workers > 0 {
			name = "parallel_test_level"
		}
		t.Run(name, func(t *testing.T) {
			suite, chart, cache := prepareFixtureSuite(t, "tests/cases_test.yaml", workers, true, nil)
			result := suite.RunV4(chart, cache, false, "", &results.TestSuiteResult{})
			require.True(t, result.Passed)

			assertionCount := 0
			for _, testJob := range suite.Tests {
				for _, assertion := range testJob.Assertions {
					if assertion == nil {
						continue
					}
					assertionCount++
					assert.Nil(t, assertion.config.templatesResult)
					assert.Nil(t, assertion.config.snapshotComparer)
					assert.Equal(t, AssertionConfig{}, assertion.config)
				}
			}
			assert.Positive(t, assertionCount)
		})
	}
}

type suiteRunMode string

const (
	runSequential    suiteRunMode = "sequential"
	runParallelTest  suiteRunMode = "parallel_test"
	runParallelSuite suiteRunMode = "parallel_suite"
)

var allSuiteRunModes = []suiteRunMode{runSequential, runParallelTest, runParallelSuite}

func loadFixtureSuites(t *testing.T, chartDir, suiteFile string) ([]*TestSuite, *v2chart.Chart) {
	t.Helper()
	chart, err := v2loader.Load(chartDir)
	require.NoError(t, err)
	suites, err := ParseTestSuiteFile(filepath.Join(chartDir, suiteFile), chart.Name(), true, nil)
	require.NoError(t, err)
	require.NotEmpty(t, suites)
	return suites, chart
}

// runSuitesForRetentionCheck runs parsed suites through one execution mode,
// using the same snapshot-file grouping and snapshot cache lifecycle as the
// runner so the check covers the real production path.
func runSuitesForRetentionCheck(
	t *testing.T,
	mode suiteRunMode,
	suites []*TestSuite,
	chart *v2chart.Chart,
	failFast, update bool,
	workers int,
) []*results.TestSuiteResult {
	t.Helper()
	groups := groupSuitesBySnapshotFile(suites)

	if mode == runParallelSuite {
		buffer := new(bytes.Buffer)
		tr := &TestRunner{
			Printer:        printer.NewPrinter(buffer, nil),
			UpdateSnapshot: update,
			MaxWorkers:     workers,
			Failfast:       failFast,
		}
		tr.runV4SuiteGroupsParallel(groups, chart, tr.effectiveWorkers(len(groups)), nil)
		return nil
	}

	var out []*results.TestSuiteResult
	var pool chan struct{}
	if mode == runParallelTest {
		pool = make(chan struct{}, workers)
	}
	for _, group := range groups {
		cache, err := snapshot.CreateSnapshotOfSuite(group.snapshotFileUrl, update)
		require.NoError(t, err)
		for _, suite := range group.suites {
			if pool != nil {
				suite.casePool = pool
			}
			cache.BeginSuite()
			out = append(out, suite.RunV4(chart, cache, failFast, "", &results.TestSuiteResult{}))
		}
		_, err = cache.StoreToFileIfNeeded()
		require.NoError(t, err)
	}
	return out
}

// TestExecutionStateNotRetainedAcrossExecutionModes covers successful,
// failing, render-error, snapshot, subchart/dependency, CRD, Kubernetes fake
// client and post-render paths across sequential, parallel suite-level and
// parallel test-level execution. Every mode must leave parsed jobs and
// assertions free of execution-scoped config after completion.
func TestExecutionStateNotRetainedAcrossExecutionModes(t *testing.T) {
	type scenario struct {
		name      string
		fixture   string
		suiteFile string
		failFast  bool
		update    bool
		workers   int
		needsYQ   bool
		prepare   func(t *testing.T, chartDir string)
		check     func(t *testing.T, mode suiteRunMode, results []*results.TestSuiteResult)
	}

	scenarios := []scenario{
		{
			name:      "success_multiple_cases_and_snapshots",
			fixture:   internalTestCasesChart,
			suiteFile: "tests/cases_test.yaml",
			workers:   3,
			check: func(t *testing.T, mode suiteRunMode, results []*results.TestSuiteResult) {
				if mode == runParallelSuite {
					return
				}
				require.NotEmpty(t, results)
				for _, result := range results {
					assert.True(t, result.Passed, "suite %q must pass in mode %s", result.DisplayName, mode)
				}
				assert.Positive(t, results[0].SnapshotCounting.Total)
			},
		},
		{
			name:      "skipped_cases",
			fixture:   internalTestCasesChart,
			suiteFile: "tests_skipped/skipped_test.yaml",
			workers:   2,
			check: func(t *testing.T, mode suiteRunMode, results []*results.TestSuiteResult) {
				if mode == runParallelSuite {
					return
				}
				require.Len(t, results, 1)
				assert.True(t, results[0].Passed)
				assert.True(t, results[0].Skipped)
			},
		},
		{
			name:      "failed_assertions",
			fixture:   internalTestCasesChart,
			suiteFile: "tests_failed/failfast_test.yaml",
			workers:   3,
			check: func(t *testing.T, mode suiteRunMode, results []*results.TestSuiteResult) {
				if mode == runParallelSuite {
					return
				}
				require.Len(t, results, 1)
				assert.False(t, results[0].Passed)
				assert.NotEmpty(t, results[0].TestsResult)
			},
		},
		{
			name:      "failed_assertions_failfast",
			fixture:   internalTestCasesChart,
			suiteFile: "tests_failed/failfast_test.yaml",
			failFast:  true,
			workers:   3,
			check: func(t *testing.T, mode suiteRunMode, results []*results.TestSuiteResult) {
				if mode == runParallelSuite {
					return
				}
				require.Len(t, results, 1)
				assert.False(t, results[0].Passed)
				assert.True(t, results[0].FailFast)
			},
		},
		{
			name:      "render_failure_with_failed_template_assertions",
			fixture:   "../../test/data/v3/failing-template",
			suiteFile: "tests/validation_test.yaml",
			workers:   2,
			check: func(t *testing.T, mode suiteRunMode, results []*results.TestSuiteResult) {
				if mode == runParallelSuite {
					return
				}
				require.Len(t, results, 1)
				assert.True(t, results[0].Passed)
			},
		},
		{
			name:      "render_failure_exec_error",
			fixture:   "../../test/data/v3/failing-template",
			suiteFile: "tests/render_failure_test.yaml",
			workers:   2,
			prepare: func(t *testing.T, chartDir string) {
				content := `suite: render failure
templates:
  - templates/validation.tpl
tests:
  - it: reports a render error
    asserts:
      - isKind:
          of: ConfigMap
`
				name := filepath.Join(chartDir, "tests", "render_failure_test.yaml")
				require.NoError(t, os.WriteFile(name, []byte(content), 0644))
			},
			check: func(t *testing.T, mode suiteRunMode, results []*results.TestSuiteResult) {
				if mode == runParallelSuite {
					return
				}
				require.Len(t, results, 1)
				assert.False(t, results[0].Passed)
				require.NotEmpty(t, results[0].TestsResult)
				assert.Error(t, results[0].TestsResult[0].ExecError)
			},
		},
		{
			name:      "subcharts_and_dependencies",
			fixture:   "../../test/data/v3/with-subchart",
			suiteFile: "tests/all-charts_test.yaml",
			workers:   2,
			check: func(t *testing.T, mode suiteRunMode, results []*results.TestSuiteResult) {
				if mode == runParallelSuite {
					return
				}
				require.Len(t, results, 1)
				assert.True(t, results[0].Passed)
			},
		},
		{
			name:      "post_renderer",
			fixture:   "../../test/data/v3/with-post-renderer",
			suiteFile: "tests/basic_postrender_test.yaml",
			workers:   2,
			needsYQ:   true,
			check: func(t *testing.T, mode suiteRunMode, results []*results.TestSuiteResult) {
				if mode == runParallelSuite {
					return
				}
				require.Len(t, results, 1)
				assert.True(t, results[0].Passed)
			},
		},
		{
			name:      "crd_inclusion",
			fixture:   "../../test/data/v3/with-crds",
			suiteFile: "tests/crd_test.yaml",
			workers:   2,
			check: func(t *testing.T, mode suiteRunMode, results []*results.TestSuiteResult) {
				if mode == runParallelSuite {
					return
				}
				require.Len(t, results, 1)
				assert.True(t, results[0].Passed)
			},
		},
		{
			name:      "kubernetes_fake_client",
			fixture:   "../../test/data/v3/with-k8s-fake-client",
			suiteFile: "tests/lookup_test.yaml",
			workers:   2,
			check: func(t *testing.T, mode suiteRunMode, results []*results.TestSuiteResult) {
				if mode == runParallelSuite {
					return
				}
				require.Len(t, results, 1)
				assert.True(t, results[0].Passed)
			},
		},
	}

	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			if sc.needsYQ {
				if _, err := exec.LookPath("yq"); err != nil {
					t.Skip("yq is required for post-renderer tests")
				}
			}
			chartDir := copyChartToTemp(t, sc.fixture)
			if sc.prepare != nil {
				sc.prepare(t, chartDir)
			}

			for _, mode := range allSuiteRunModes {
				t.Run(string(mode), func(t *testing.T) {
					suites, chart := loadFixtureSuites(t, chartDir, sc.suiteFile)
					runResults := runSuitesForRetentionCheck(
						t, mode, suites, chart, sc.failFast, sc.update, sc.workers,
					)
					requireNoPersistentExecutionState(t, suites)
					if sc.check != nil {
						sc.check(t, mode, runResults)
					}
				})
			}
		})
	}
}

// TestExecutionStateReleasePreservesSnapshotLifecycle exercises snapshot
// creation, comparison and update on a reusable parsed suite and checks that
// repeated executions keep using fresh execution state.
func TestExecutionStateReleasePreservesSnapshotLifecycle(t *testing.T) {
	chartDir := copyChartToTemp(t, internalTestCasesChart)
	// Start without an existing snapshot file so the first run creates it.
	require.NoError(t, os.Remove(filepath.Join(chartDir, "tests", "__snapshot__", "cases_test.yaml.snap")))

	suites, chart := loadFixtureSuites(t, chartDir, "tests/cases_test.yaml")
	suite := suites[0]

	// 1. Creation.
	createCache, err := snapshot.CreateSnapshotOfSuite(suite.SnapshotFileUrl(), true)
	require.NoError(t, err)
	createCache.BeginSuite()
	createResult := suite.RunV4(chart, createCache, false, "", &results.TestSuiteResult{})
	require.True(t, createResult.Passed)
	assert.Positive(t, createResult.SnapshotCounting.Created)
	requireNoPersistentExecutionState(t, []*TestSuite{suite})
	changed, err := createCache.StoreToFileIfNeeded()
	require.NoError(t, err)
	assert.True(t, changed)
	require.FileExists(t, createCache.Filepath)
	initialSnapshot, err := os.ReadFile(createCache.Filepath)
	require.NoError(t, err)
	require.NotEmpty(t, initialSnapshot)

	// 2. Comparison against the stored snapshots; the same suite object is reused.
	compareCache, err := snapshot.CreateSnapshotOfSuite(suite.SnapshotFileUrl(), false)
	require.NoError(t, err)
	compareCache.BeginSuite()
	compareResult := suite.RunV4(chart, compareCache, false, "", &results.TestSuiteResult{})
	require.True(t, compareResult.Passed)
	assert.Zero(t, compareCache.UpdatedCount())
	assert.Zero(t, compareCache.InsertedCount())
	assert.Zero(t, compareCache.FailedCount())
	assert.False(t, compareCache.Changed())
	requireNoPersistentExecutionState(t, []*TestSuite{suite})

	// 3. Update after changing rendered output for the first snapshot test.
	suite.Tests[0].Set = map[string]any{"name": "updated-by-test"}
	updateCache, err := snapshot.CreateSnapshotOfSuite(suite.SnapshotFileUrl(), true)
	require.NoError(t, err)
	updateCache.BeginSuite()
	updateResult := suite.RunV4(chart, updateCache, false, "", &results.TestSuiteResult{})
	require.True(t, updateResult.Passed)
	assert.Positive(t, updateCache.UpdatedCount())
	requireNoPersistentExecutionState(t, []*TestSuite{suite})
	changed, err = updateCache.StoreToFileIfNeeded()
	require.NoError(t, err)
	assert.True(t, changed)
	updatedSnapshot, err := os.ReadFile(updateCache.Filepath)
	require.NoError(t, err)
	assert.NotEqual(t, initialSnapshot, updatedSnapshot)

	// 4. Compare again after the update.
	verifyCache, err := snapshot.CreateSnapshotOfSuite(suite.SnapshotFileUrl(), false)
	require.NoError(t, err)
	verifyCache.BeginSuite()
	verifyResult := suite.RunV4(chart, verifyCache, false, "", &results.TestSuiteResult{})
	require.True(t, verifyResult.Passed)
	assert.Zero(t, verifyCache.UpdatedCount())
	assert.False(t, verifyCache.Changed())
	requireNoPersistentExecutionState(t, []*TestSuite{suite})
}

// TestParallelRunnerOrderingAndFailfastWithReleasedSuites checks that releasing
// completed suites does not change deterministic output, result counts, or
// failfast truncation between sequential, parallel suite and parallel test
// execution.
func TestParallelRunnerOrderingAndFailfastWithReleasedSuites(t *testing.T) {
	run := func(t *testing.T, chartDir, testFiles string, parallel bool, level string, failFast bool) (string, testUnitCountingWithSnapshotFailed, testUnitCounting, totalSnapshotCounting, int) {
		t.Helper()
		buffer := new(bytes.Buffer)
		tr := &TestRunner{
			Printer:       printer.NewPrinter(buffer, nil),
			TestFiles:     []string{testFiles},
			Parallel:      parallel,
			ParallelLevel: level,
			Failfast:      failFast,
			MaxWorkers:    3,
		}
		passed := tr.RunV4([]string{chartDir})
		if failFast {
			assert.False(t, passed)
		} else {
			assert.True(t, passed, buffer.String())
		}
		output := buffer.String()
		if idx := strings.Index(output, "\nTime:"); idx >= 0 {
			output = output[:idx]
		}
		return output, tr.suiteCounting, tr.testCounting, tr.snapshotCounting, len(tr.testResults)
	}

	t.Run("circular_multi_suite_order", func(t *testing.T) {
		chartDir := copyChartToTemp(t, internalTestMultiSuiteChart)
		seqOut, seqSuites, seqTests, seqSnaps, seqResults := run(t, chartDir, "tests/*_test.yaml", false, "", false)
		suiteOut, suiteSuites, suiteTests, suiteSnaps, suiteResults := run(t, chartDir, "tests/*_test.yaml", true, ParallelLevelSuite, false)
		testOut, testSuites, testTests, testSnaps, testResults := run(t, chartDir, "tests/*_test.yaml", true, ParallelLevelTest, false)

		assert.Equal(t, seqOut, suiteOut)
		assert.Equal(t, seqOut, testOut)
		assert.Equal(t, seqSuites, suiteSuites)
		assert.Equal(t, seqSuites, testSuites)
		assert.Equal(t, seqTests, suiteTests)
		assert.Equal(t, seqTests, testTests)
		assert.Equal(t, seqSnaps, suiteSnaps)
		assert.Equal(t, seqSnaps, testSnaps)
		assert.Equal(t, seqResults, suiteResults)
		assert.Equal(t, seqResults, testResults)
	})

	t.Run("failfast_early_termination", func(t *testing.T) {
		chartDir := copyChartToTemp(t, internalTestCasesChart)
		seqOut, seqSuites, seqTests, seqSnaps, seqResults := run(t, chartDir, "tests_failed/failfast_test.yaml", false, "", true)
		suiteOut, suiteSuites, suiteTests, suiteSnaps, suiteResults := run(t, chartDir, "tests_failed/failfast_test.yaml", true, ParallelLevelSuite, true)
		testOut, testSuites, testTests, testSnaps, testResults := run(t, chartDir, "tests_failed/failfast_test.yaml", true, ParallelLevelTest, true)

		assert.Equal(t, seqOut, suiteOut)
		assert.Equal(t, seqOut, testOut)
		assert.Equal(t, seqSuites, suiteSuites)
		assert.Equal(t, seqSuites, testSuites)
		assert.Equal(t, seqTests, suiteTests)
		assert.Equal(t, seqTests, testTests)
		assert.Equal(t, seqSnaps, suiteSnaps)
		assert.Equal(t, seqSnaps, testSnaps)
		assert.Equal(t, seqResults, suiteResults)
		assert.Equal(t, seqResults, testResults)
	})
}

// TestRunnerEmptyChartAndSingleSuiteWorkloads verifies zero-test charts and
// single-suite workloads still produce the expected pass/count results.
func TestRunnerEmptyChartAndSingleSuiteWorkloads(t *testing.T) {
	t.Run("empty_chart", func(t *testing.T) {
		chartDir := copyChartToTemp(t, internalTestCasesChart)
		require.NoError(t, os.RemoveAll(filepath.Join(chartDir, "tests")))
		require.NoError(t, os.RemoveAll(filepath.Join(chartDir, "tests_failed")))
		require.NoError(t, os.RemoveAll(filepath.Join(chartDir, "tests_failed_groups")))
		require.NoError(t, os.RemoveAll(filepath.Join(chartDir, "tests_dup")))
		require.NoError(t, os.RemoveAll(filepath.Join(chartDir, "tests_skipped")))

		buffer := new(bytes.Buffer)
		tr := &TestRunner{
			Printer:    printer.NewPrinter(buffer, nil),
			TestFiles:  []string{"tests/*_test.yaml"},
			Parallel:   true,
			MaxWorkers: 2,
		}
		passed := tr.RunV4([]string{chartDir})
		assert.True(t, passed, buffer.String())
		assert.Empty(t, tr.testResults)
		assert.Zero(t, tr.suiteCounting.passed)
		assert.Zero(t, tr.testCounting.passed)
		assert.Equal(t, uint(1), tr.chartCounting.passed)
	})

	t.Run("single_suite", func(t *testing.T) {
		chartDir := copyChartToTemp(t, internalTestCasesChart)
		for _, mode := range allSuiteRunModes {
			t.Run(string(mode), func(t *testing.T) {
				suites, chart := loadFixtureSuites(t, chartDir, "tests_skipped/skipped_test.yaml")
				// Use the first single suite only (one suite, two skipped cases) as
				// supported by all three execution paths.
				suites = suites[:1]
				runSuitesForRetentionCheck(t, mode, suites, chart, false, false, 2)
				requireNoPersistentExecutionState(t, suites)
			})
		}
	})
}
