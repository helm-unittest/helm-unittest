# helm unittest

[![Release](https://img.shields.io/github/v/release/helm-unittest/helm-unittest)](https://github.com/helm-unittest/helm-unittest/releases)
[![Github Actions](https://github.com/helm-unittest/helm-unittest/actions/workflows/go.yml/badge.svg)](https://github.com/helm-unittest/helm-unittest/actions)
[![License](https://img.shields.io/github/license/helm-unittest/helm-unittest)](https://github.com/helm-unittest/helm-unittest/blob/main/LICENSE)
[![Quality Gate Status](https://sonarcloud.io/api/project_badges/measure?project=helm-unittest_helm-unittest&metric=alert_status)](https://sonarcloud.io/dashboard?id=helm-unittest_helm-unittest)
[![OpenSSF Best Practices](https://www.bestpractices.dev/projects/9365/badge)](https://www.bestpractices.dev/projects/9365)
[![OpenSSF](https://api.scorecard.dev/projects/github.com/helm-unittest/helm-unittest/badge)](https://scorecard.dev/viewer/?uri=github.com/helm-unittest/helm-unittest)

Unit test for _helm chart_ in YAML to keep your chart consistent and robust!

Features:

- write test file in pure YAML
- render locally
- create **nothing** on your cluster
- [wildcard selection for templates](./DOCUMENT.md#test-suite)
- [define values and release options](./DOCUMENT.md#test-job)
- [snapshot testing](#snapshot-testing)
- [assert on embedded JSON or YAML](./DOCUMENT.md#asserting-on-embedded-json-or-yaml)
- [parallel execution](#flags)
- [template code coverage](#code-coverage)
- [test suite code completion and validation](#test-suite-code-completion-and-validation)

## Documentation

If you are ready for writing tests, check the [DOCUMENT](./DOCUMENT.md) for the test API in YAML.

- [Install](#install)
- [Docker Usage](#docker-usage)
- [Get Started](#get-started)
- [Test Suite File](#test-suite-file)
  - [Templated Test Suites](#templated-test-suites)
- [Usage](#usage)
  - [Flags](#flags)
  - [Code Coverage](#code-coverage)
  - [Yaml JsonPath Support](#yaml-jsonpath-support)
  - [DocumentSelector](#documentselector)
- [Example](#example)
  - [Open Source Community Examples](#open-source-community-examples)
- [Snapshot Testing](#snapshot-testing)
- [Dependent subchart Testing](#dependent-subchart-testing)
- [Tests within subchart](#tests-within-subchart)
- [Test suite code completion and validation](#test-suite-code-completion-and-validation)
- [Frequently Asked Questions](#frequently-asked-questions)
- [Related Projects / Commands](#related-projects--commands)
- [Contributing](#contributing)

## Install

When not defining any versions, it will install the latest version of binary into helm plugin directory, otherwise it will install the specified version.

Using Helm 3:
```bash
helm plugin install https://github.com/helm-unittest/helm-unittest.git
```

Using Helm 4<sup>*</sup>:
```bash
helm plugin install https://github.com/helm-unittest/helm-unittest.git --verify=false
```

Using OCI download<sup>**</sup>:
```bash
helm plugin install oci://ghcr.io/helm-unittest/helm-unittest/unittest:latest
```
or using http download<sup>***</sup>:
```bash
helm plugin install https://github.com/helm-unittest/helm-unittest/releases/download/v${plugin_version}/unittest-${plugin_version}.tgz
```

__Notes:__ </br>
<sup>*</sup> for Helm 4, installation using webhooks GPG verification is not supported, so `--verify=false` is required when installing from git repository. </br>

<sup>**</sup> when using oci download, please note the following limitations:
- the download contains all os and architecture binaries, making the package larger;
- the download is only supported since plugin version 1.1.0 and later;
- for helm 4 the archive download can perform a GPG verification, when the public-key.asc is imported into the gpg store. </br>

<sup>***</sup> when using http download, please note the same limitations as the oci download, including:
- the download can only have a fixed version, which needs to be filled twice in the url;
- the archive download does not support auto update of the plugin


__Importing the public key for GPG verification:__
```
# Import the public key
curl -SsL https://github.com/helm-unittest/helm-unittest/raw/refs/heads/main/public-key.asc | gpg --import

# Convert your keyring to the legacy gpg format
# See https://helm.sh/docs/topics/provenance/
gpg --export > ~/.gnupg/pubring.gpg
```

## Docker Usage

```
# run help of latest helm with latest helm unittest plugin
docker run -ti --rm -v $(pwd):/apps helmunittest/helm-unittest

# run help of specific helm version with specific helm unittest plugin version
docker run -ti --rm -v $(pwd):/apps helmunittest/helm-unittest:3.11.1-0.3.0

# run unittests of a helm 3 chart
# make sure to mount local folder to /apps in container
docker run -ti --rm -v $(pwd):/apps helmunittest/helm-unittest:3.11.1-0.3.0 .

# run unittests of a helm 3 chart with Junit output for CI validation
# make sure to mount local folder to /apps in container
# the test-output.xml will be available in the local folder.
docker run -ti --rm -v $(pwd):/apps helmunittest/helm-unittest:3.11.1-0.3.0 -o test-output.xml -t junit .
```

The docker container contains the fully installed helm client, including the helm-unittest plugin.

## Get Started

Add `tests` in `.helmignore` of your chart, and create the following test file at `$YOUR_CHART/tests/deployment_test.yaml`:

```yaml
suite: test deployment
templates:
  - deployment.yaml
tests:
  - it: should work
    set:
      image.tag: latest
    asserts:
      - isKind:
          of: Deployment
      - matchRegex:
          path: metadata.name
          pattern: -my-chart$
      - equal:
          path: spec.template.spec.containers[0].image
          value: nginx:latest
```

and run:

```bash
helm unittest $YOUR_CHART
```

Now there is your first test! ;)

## Test Suite File

The test suite file is written in pure YAML, and default placed under the `tests/` directory of the chart with suffix `_test.yaml`. You can also have your own suite files arrangement with `-f, --file` option of cli set as the glob patterns of test suite files related to chart directory, like:

```bash
helm unittest -f 'my-tests/*.yaml' -f 'more-tests/**/*.yaml' my-chart
```

Check [DOCUMENT](./DOCUMENT.md) for more details about writing tests.

### Templated Test Suites

Use a Helm chart to generate test suites from a list of environments or flag values.
Pass the path to the tests chart with `--chart-tests-path`. The path is relative to the chart under test.
Helm unittest renders the tests chart with its own `values.yaml` and runs every generated suite without applying file suffix or glob filters.
Give every generated suite a name with `suite`, since one template can generate several suites.

Keep the tests chart in a separate directory from your plain YAML tests.
Helm unittest tries to render the directory you pass to `--chart-tests-path` as a Helm chart.
If you use snapshot tests, add `*/__snapshot__/*` to the tests chart's `.helmignore` so later runs skip the saved snapshots.

#### Test one environment

The example chart generates a suite for each environment in `tests-chart/values.yaml`.
To generate only its `dev` cases, set `envs: [dev]` in the [example values file](./test/data/v3/with-helm-tests/tests-chart/values.yaml).
The [suite template](./test/data/v3/with-helm-tests/tests-chart/templates/multiple_suites_test.yaml) reads that list with `range`.

Run the example from the repository root.

```bash
helm unittest --chart-tests-path tests-chart test/data/v3/with-helm-tests
```

The CLI option `--values` supplies values files to the chart under test after helm unittest generates the suites.

#### Test all combinations of two flags

Create these files for a chart that renders two boolean values in a ConfigMap.

`my-chart/Chart.yaml`

```yaml
apiVersion: v2
name: my-chart
version: 0.1.0
```

`my-chart/values.yaml`

```yaml
foo: false
bar: false
```

`my-chart/templates/configmap.yaml`

```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: flags
data:
  foo: {{ .Values.foo | quote }}
  bar: {{ .Values.bar | quote }}
  {{- if .Values.foo }}
  fooEnabled: "yes"
  {{- end }}
```

`my-chart/tests-chart/Chart.yaml`

```yaml
apiVersion: v2
name: tests-chart
version: 0.1.0
```

`my-chart/tests-chart/values.yaml`

```yaml
flags: [false, true]
```

`my-chart/tests-chart/templates/cases.yaml`

```yaml
{{- range $foo := .Values.flags }}
{{- range $bar := $.Values.flags }}
---
suite: foo={{ $foo }} bar={{ $bar }}
templates:
  - templates/configmap.yaml
set:
  foo: {{ $foo }}
  bar: {{ $bar }}
tests:
  - it: renders both flags
    asserts:
      - equal:
          path: data.foo
          value: {{ $foo | quote }}
      - equal:
          path: data.bar
          value: {{ $bar | quote }}
{{- if $foo }}
  - it: enables the foo-specific key
    asserts:
      - equal:
          path: data.fooEnabled
          value: "yes"
{{- end }}
{{- end }}
{{- end }}
```

The nested ranges generate one suite per pair and separate the suites with `---`.
Each suite passes both booleans to the chart under test through `set` and checks both ConfigMap fields.
The `if $foo` block wraps the whole second test, so only the two suites with `foo=true` check `data.fooEnabled`.

Run this command from the directory that contains `my-chart`.

```bash
helm unittest --chart-tests-path tests-chart my-chart
```

Expect four suites and six passing tests.

## Usage

```bash
helm unittest [flags] CHART [...]
```

This renders your charts locally (without tiller) and runs tests
defined in test suite files.

### Flags

```
      --color string            enforce printing colored output even stdout is not a tty. always or true (or just --color) forces color, never or false disables it, auto (or omitting the flag) colors only when stdout is a tty
      --strict                  strict parse the testsuites (default false)
  -d  --debugPlugin             enable debug logging (default false)
  -v, --values stringArray      absolute or glob paths of values files location to override helmchart values
  -f, --file stringArray        glob paths of test files location, default to tests\*_test.yaml (default [tests\*_test.yaml])
  -q, --failfast                directly quit testing, when a test is failed (default false)
  -h, --help                    help for unittest
  -t, --output-type string      the file format in which test results are written, accepted types are (JUnit, NUnit, XUnit, Sonar) (default XUnit)
  -o, --output-file string      the file where test results are written in the specified format, defaults no output is written to file
  -u, --update-snapshot         update the snapshot cached if needed, make sure you review the changes before updating
  -s, --with-subchart charts    include tests of the subcharts within charts folder (default true)
      --chart-tests-path string the folder location relative to the chart where a helm chart to render test suites is located
      --skip-schema-validation  skip values schema validation when rendering the chart (default false)
      --parallel                run test suites in parallel, ignored when --debugPlugin is set (default false)
      --max-workers int         maximum number of parallel workers, 0 means the number of CPU cores (only used with --parallel) (default 0)
      --parallel-level string   granularity of --parallel: 'suite' runs test suites concurrently, 'test' runs the test cases of all suites in one shared worker pool (only used with --parallel) (default suite)
      --coverage                enable code coverage reporting for chart templates (default false)
      --coverage-file string    write coverage report to the given path (implies --coverage)
      --coverage-format string  format(s) for --coverage-file: cobertura | lcov, comma-separated for multiple (default cobertura)
```

By default test suites run sequentially, exactly as in previous releases. Pass
`--parallel` to opt in to concurrent execution:

```
$ helm unittest --parallel my-chart
```

With `--parallel`, test suites run concurrently. Suites that share a snapshot
(`.snap`) file are grouped and run sequentially within their group, so snapshot
files are never written concurrently. Output stays deterministic: suites are
printed in the same order as a sequential run. Combined with `--failfast`, the
first failing suite stops any not-yet-started suites from being scheduled while
in-flight suites finish. `--parallel` is ignored when `--debugPlugin` is set and
execution falls back to sequential.

By default parallel execution uses one worker per CPU core. Use `--max-workers`
to cap the number of suite groups that run at once, for example to limit
resource usage in CI:

```
$ helm unittest --parallel --max-workers 4 ./charts/my-app
```

`--max-workers` has no effect unless `--parallel` is also set, and a value of `0`
(the default) means one worker per CPU core.

By default `--parallel` runs whole test suites concurrently. When a chart has a few
large suites, or many suites sharing one snapshot file, use `--parallel-level test`
to run individual test cases concurrently instead:

```
$ helm unittest --parallel --parallel-level test ./charts/my-app
```

At the `test` level the test cases of all suites share one pool of `--max-workers`
workers, so no more than that many test cases render at once. Output, counts and
snapshot files are identical to a sequential run: results are reported in the order
the tests are defined, and snapshots are written once per snapshot file after all of
its suites finished. With `--failfast`, test cases after the first failing one are
not reported or counted, even if they already ran, and no snapshot file is written
for test cases that are not reported. Coverage is not buffered per test case, so
with `--coverage` and `--failfast` the coverage table may include test cases that
ran but were not reported. `--parallel-level` has no effect without `--parallel`, and `--debugPlugin` still
forces sequential execution.

### Code Coverage

Pass `--coverage` to print a per-template coverage table after the test summary.
Each chart template is parsed via `text/template/parse` and instrumented with a
`covprobe <idx>` call at every action, branch and range node; `covprobe` records
the hit and emits nothing, so a helper whose output is consumed as data (e.g.
`include "..." | fromJson`) still gets valid input. Each test job then renders a
second time through the instrumented chart, against its own deep copy so
coverage from one job can never leak into another. This coverage render is
isolated from the assertion render, so adding `--coverage` never changes test
results.

Output columns:

* **Actions** — `{{ ... }}` expressions executed at least once.
* **Branches** — `if`, `else`, `with`, `with-else` bodies.
* **Loops** — `range` body / `range-else` entered at least once. The trailing
  "`N iters`" annotation is the total iteration count summed across every
  test run, so a `range` over a large list shows real loop volume even when
  the binary coverage stat is 100%.
* **Used** — `yes` if the template rendered non-empty content in any test,
  or (for `_*.tpl` partials) if any of its `define`-block probes were hit
  via `template` / `include`. `no` flags dead templates that no test
  exercises, which the action/branch/loop columns alone can't always
  surface (e.g. a static-YAML template that's never rendered shows `-` for
  all three but `no` for Used). The footer row shows the rendered count as
  `used/total`.

Coverage respects the existing `--with-subchart` flag: when it's set to
`false`, subchart templates are excluded from coverage instrumentation and
the report. They are still copied into the chart that's rendered for
coverage so `include "subchart.foo"` calls from the parent chart still
work, only their probes and report rows are dropped.

Use `--coverage-file path/to/report` to emit a machine-readable report; this
flag implies `--coverage`. The format is controlled by `--coverage-format`,
which accepts a single format or a comma-separated list, and is validated
before any chart is rendered so a typo fails the run immediately instead of
producing no report file after a full test run:

| Format      | Flag value    | Consumed by                                                          |
|-------------|---------------|----------------------------------------------------------------------|
| Cobertura XML (default) | `cobertura` | Codecov, SonarQube, GitLab, Jenkins (Cobertura plugin), Azure DevOps |
| LCOV          | `lcov`      | Coveralls, Codecov, VS Code "Coverage Gutters", JetBrains import     |

Action probes are reported as line coverage (Cobertura `<line>` / LCOV `DA`);
branch and loop probes are reported as branches (Cobertura `condition-coverage`
attribute / LCOV `BRDA`). Templates that failed to parse appear in the report
with empty counters so consumers still see them in the file list. Report paths
(Cobertura `filename`, LCOV `SF:`) are rooted at the chart's actual directory
on disk, not its declared `Chart.yaml` name, so they resolve correctly for
tools that read them relative to the working directory.

A multi-chart run (`helm unittest chart-a chart-b`) writes one merged report
per format; each chart's files are already unique (rooted at their own
directory), so nothing collides.

For a **single** format, `--coverage-file` is the exact output path. For
**multiple** formats, `--coverage-file` is treated as a path stem; each
format appends its conventional extension automatically — and a trailing
known extension on the stem (e.g. `coverage.xml`) is stripped first so you
don't end up with `coverage.xml.xml`. Example:

```bash
helm unittest \
  --coverage-format cobertura,lcov \
  --coverage-file ./reports/cov \
  <chart>

# writes:
#   ./reports/cov.xml    (cobertura)
#   ./reports/cov.info   (lcov)
```

### Yaml JsonPath Support

Now JsonPath is supported for mappings and arrays.
This makes it possible to find items in an array, based on JsonPath.
For more detail on the [`jsonPath`](https://github.com/vmware-labs/yaml-jsonpath#syntax) syntax.

Due to the change to JsonPath, the map keys in `path` containing periods (`.`) or special characters (`/`) are now supported with the use of `""`:

```yaml
- equal:
    path: metadata.annotations["kubernetes.io/ingress.class"]
    value: nginx
```

In the next releases, it will be possible to validate multiple paths when JsonPath results in multiple results.

### DocumentSelector

The test job or assertion can also specify a documentSelector rather than a documentIndex. Note that the documentSelector will always override a documentIndex if a match is found. This field is particularly useful when helm produces multiple templates and the order is not always guaranteed.

The `path` in the documentSelector has Yaml JsonPath Support, using JsonPath expressions it is possible to filter on multiple fields.

The `value` in the documentSelector can validate complete yaml objects and is optional. 

```yaml
...
tests:
  - it: should pass
    values:
      - ./values/staging.yaml
    set:
      image.pullPolicy: Always
      resources:
        limits:
          memory: 128Mi
    template: deployment.yaml
    documentSelector:
      path: metadata.name
      value: my-service-name
    asserts:
      - equal:
          path: metadata.name
          value: my-deploy
```

## Example

Check [`test/data/v3/basic/`](./test/data/v3/basic) for some basic use cases of a simple chart.

### Open Source Community Examples

> Open-source solutions that uses helm-unittest to improve helm and kubernetes experience

- [Traefik: kubernetes ingress](https://github.com/traefik/traefik-helm-chart/tree/master/traefik/tests)
- [Prometheus: community charts](https://github.com/prometheus-community/helm-charts/tree/main/charts/kube-prometheus-stack/unittests)
- [Grafana: kubernetes monitoring](https://github.com/grafana/k8s-monitoring-helm/tree/main/charts/k8s-monitoring)
- [HiveMQ: mqtt platform](https://github.com/hivemq/helm-charts/tree/develop/charts/hivemq-platform/tests)
- [Gitlab runner](https://gitlab.com/gitlab-org/charts/gitlab-runner/-/tree/main/tests?ref_type=heads)
- [External DNS: kubernetes-sigs/external-dns](https://github.com/kubernetes-sigs/external-dns/tree/master/charts/external-dns/tests)

## Snapshot Testing

Sometimes you may just want to keep the rendered manifest not changed between changes without every details asserted. That's the reason for snapshot testing! Check the tests below:

```yaml
templates:
  - templates/deployment.yaml
tests:
  - it: pod spec should match snapshot
    asserts:
      - matchSnapshot:
          path: spec.template.spec
  # or you can snapshot the whole manifest
  - it: manifest should match snapshot
    asserts:
      - matchSnapshot: {}
  - it: manifest should match snapshot and pattern and not match another pattern
    asserts:
      - matchSnapshot:
          matchRegex:
            pattern: .*app.*
          notMatchRegex:
              pattern: .*bcde.*
```

The `matchSnapshot` assertion validates the content rendered the same as cached last time. It fails if the content has changed, and you should check and update the cache with `-u, --update-snapshot` option of cli.

```bash
helm unittest -u my-chart
```

The cache files are stored as `__snapshot__/*_test.yaml.snap` at the directory your test file placed, you should add them in version control with your chart.

## Dependent subchart Testing

If you have hard dependency subcharts (installed via `helm dependency`) existing in `charts` directory (they don't need to be extracted), it is possible to unittest these from the root chart. This feature can be helpful to validate if good default values are accidentally overwritten within your default helm chart.

```yaml
# $YOUR_CHART/tests/xxx_test.yaml
templates:
  - charts/postgresql/templates/xxx.yaml
tests:
  - it:
    set:
      # this time required to prefix with "postgresql."
      postgresql.somevalue: should_be_scoped
    asserts:
      - ...
```

Note 1: if dependent subcharts uses an alias, use the alias name in the templates.
Note 2: using the folder structure in templates can also be used to unittest templates which are placed in subfolders or unittest subcharts from the rootchart.

Check [`test/data/v3/with-subchart/`](./test/data/v3/with-subchart) as an example.

## Tests within subchart

If you have customized hard dependency subcharts (not installed via `helm dependency`, but added manually) existing in `charts` directory, tests inside would also be executed by default. You can disable this behavior by setting `--with-subchart=false` flag in cli, thus only the tests in root chart will be executed. Notice that the values defined in subchart tests will be automatically scoped, you don't have to add dependency scope yourself:

```yaml
# with-subchart/charts/child-chart/tests/xxx_test.yaml
templates:
  - templates/xxx.yaml
tests:
  - it:
    set:
      # no need to prefix with "child-chart."
      somevalue: should_be_scoped
    asserts:
      - ...
```

Check [`test/data/v3/with-subchart/`](./test/data/v3/with-subchart) as an example.

## Test Suite code completion and validation

Most popular IDEs (IntelliJ, Visual Studio Code, etc.) support applying schemas to YAML files using a JSON Schema. This provides comprehensive documentation as well as code completion while editing the test-suite file:

![Code completion](./.images/testsuite-yaml-codecompletion.png)

In addition, test-suite files can be validated while editing so incorrectly added additional properties or incorrect data types can be detected while editing:

![Code Validation](./.images/testsuite-yaml-codevalidation.png)

### Visual Studio Code

When developing with VSCode, the very popular YAML plug-in (created by RedHat) allows adding references to schemas by adding a comment line on top of the file:

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/helm-unittest/helm-unittest/main/schema/helm-testsuite.json
suite: http-service.configmap_test.yaml
templates: [configmap.yaml]
release:
  name: test-release
  namespace: TEST_NAMESPACE
```

Alternatively, you can add the schema globally to the IDE, using a well defined pattern:

```json
"yaml.schemas": {
  "https://raw.githubusercontent.com/helm-unittest/helm-unittest/main/schema/helm-testsuite.json": ["charts/*/tests/*_test.yaml"]
}
```

### IntelliJ

Similar to VSCode, IntelliJ allows mapping file patterns to schemas via preferences: Languages & Frameworks -> Schemas and DTDs -> JSON Schema Mappings

![Add Json Schema](./.images/testsuite-yaml-addschema-intellij.png)

## Frequently Asked Questions

As more people use the unittest plugin, more questions will come. Therefore a [Frequently Asked Question page](./FAQ.md) is created to answer the most common questions.

If you are missing an answer to a question, feel free to raise a ticket.

## Related Projects / Commands

This plugin is inspired by [helm-template](https://github.com/technosophos/helm-template), and the idea of snapshot testing and some printing formats come from [jest](https://github.com/facebook/jest).

And there are some other helm commands you might want to use:

- [`helm template`](https://helm.sh/docs/helm/helm_template/): render the chart and print the output.

- [`helm lint`](https://helm.sh/docs/helm/helm_lint/): examines a chart for possible issues, useful to validate chart dependencies.

- [`helm test`](https://helm.sh/docs/helm/helm_test/): test a release with testing pod defined in chart. Note this does create resources on your cluster to verify if your release is correct. Check the [doc](https://github.com/helm/helm/blob/main/pkg/chart/v2/chart_test.go).

Alternatively, you can also use generic tests frameworks:

- Python - [pytest-helm-charts](https://pypi.org/project/pytest-helm-charts/)

- Go - [terratest](https://blog.gruntwork.io/automated-testing-for-kubernetes-and-helm-charts-using-terratest-a4ddc4e67344)

## License

MIT

## Contributing

Issues and PRs are welcome!
To start developing this plugin please follow the [Contribution](./CONTRIBUTING.md) guidelines.