
# borrowed from https://github.com/technosophos/helm-template

PLUGIN_EMAIL := "helmunittest@gmail.com"
HELM_VERSION := 4.3.1
VERSION := $(shell sed -n -e 's/version:[ "]*\([^"]*\).*/\1/p' plugin.yaml)
BUILD := ./_build
DIST := ./_dist
LDFLAGS := "-X github.com/helm-unittest/helm-unittest/internal/build.version=${VERSION} -extldflags '-static'"
DOCKER ?= helmunittest/helm-unittest
PROJECT_DIR := $(shell pwd)
TEST_NAMES ?=basic \
    coverage-fromjson \
	coverage-subchart \
	failing-template \
	full-snapshot \
	global-double-setting \
	library-chart \
	nested_glob \
	parallel-multisuite \
	parallel-testcases \
	parse-structured \
	with-crds \
	with-disabled-subchart-on-condition \
	with-disabled-subchart-on-tags \
	with-document-select \
	with-files \
	with-helm-tests \
	with-k8s-fake-client \
	with-post-renderer \
	with-samenamesubsubcharts \
	with-schema \
	with-subchart \
	with-subfolder \
	with-subsubcharts
TEST_HELM4_NAMES ?=	with-post-renderer

.PHONY: help
help:
	@grep -E '^[a-zA-Z0-9_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-30s\033[0m %s\n", $$1, $$2}'

.PHONY: plugin-dir
plugin-dir:
	$(eval HELM_PLUGINS_VALUE := $(shell helm env | grep HELM_PLUGINS | cut -d '=' -f 2 | tr -d '"'))
	$(eval HELM_PLUGIN_DIR := $(HELM_PLUGINS_VALUE)/helm-unittest)

.PHONY: install
install: bootstrap build plugin-dir
	mkdir -p $(HELM_PLUGIN_DIR)
	cp untt $(HELM_PLUGIN_DIR)
	cp plugin.yaml $(HELM_PLUGIN_DIR)

.PHONY: install-dbg
install-dbg: bootstrap build-debug plugin-dir
	mkdir -p $(HELM_PLUGIN_DIR)
	cp untt-dbg $(HELM_PLUGIN_DIR)
	cp plugin-dbg.yaml $(HELM_PLUGIN_DIR)/plugin.yaml

.PHONY: hookInstall
exphookInstall: bootstrap build

.PHONY: unittest
unittest: ## Run unit tests
	CGO_ENABLED=1 go test ./... -v -cover -race

.PHONY: test-coverage
test-coverage: build ## Test coverage with open report in default browser
	@go test -cover -coverprofile=cover.out -v ./...
	@go tool cover -html=cover.out

.PHONY: build-debug
build-debug: ## Compile packages and dependencies with debug flag
	go build -o untt-dbg -gcflags "all=-N -l" ./cmd/helm-unittest

.PHONY: build
build: ## Compile packages and dependencies
	go build -o untt -ldflags $(LDFLAGS) ./cmd/helm-unittest

.PHONY: build-amd64
build-amd64: ## Compile packages and dependencies, pinned to amd64 for the docker image
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o untt -ldflags $(LDFLAGS) ./cmd/helm-unittest

.PHONY: dist
dist: ## Build distribution packages
	mkdir -p $(BUILD)
	mkdir -p $(DIST)

	CGO_ENABLED=0 GOOS=linux GOARCH=ppc64le go build -o untt-linux-ppc64le -ldflags $(LDFLAGS) ./cmd/helm-unittest
	rm -rf $(BUILD)/pkg-linux-ppc64le && mkdir -p $(BUILD)/pkg-linux-ppc64le/helm-unittest-linux-ppc64le
	cp untt-linux-ppc64le README.md LICENSE plugin.yaml install-binary.sh install-binary.ps1 $(BUILD)/pkg-linux-ppc64le/helm-unittest-linux-ppc64le/
	tar -zcvf $(DIST)/helm-unittest-linux-ppc64le-$(VERSION).tgz -C $(BUILD)/pkg-linux-ppc64le helm-unittest-linux-ppc64le
	rm -rf $(BUILD)/pkg-linux-ppc64le
	rm -f untt-linux-ppc64le

	CGO_ENABLED=0 GOOS=linux GOARCH=s390x go build -o untt-linux-s390x -ldflags $(LDFLAGS) ./cmd/helm-unittest
	rm -rf $(BUILD)/pkg-linux-s390x && mkdir -p $(BUILD)/pkg-linux-s390x/helm-unittest-linux-s390x
	cp untt-linux-s390x README.md LICENSE plugin.yaml install-binary.sh install-binary.ps1 $(BUILD)/pkg-linux-s390x/helm-unittest-linux-s390x/
	tar -zcvf $(DIST)/helm-unittest-linux-s390x-$(VERSION).tgz -C $(BUILD)/pkg-linux-s390x helm-unittest-linux-s390x
	rm -rf $(BUILD)/pkg-linux-s390x
	rm -f untt-linux-s390x

	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o untt-linux-arm64 -ldflags $(LDFLAGS) ./cmd/helm-unittest
	rm -rf $(BUILD)/pkg-linux-arm64 && mkdir -p $(BUILD)/pkg-linux-arm64/helm-unittest-linux-arm64
	cp untt-linux-arm64 README.md LICENSE plugin.yaml install-binary.sh install-binary.ps1 $(BUILD)/pkg-linux-arm64/helm-unittest-linux-arm64/
	tar -zcvf $(DIST)/helm-unittest-linux-arm64-$(VERSION).tgz -C $(BUILD)/pkg-linux-arm64 helm-unittest-linux-arm64
	rm -rf $(BUILD)/pkg-linux-arm64
	rm -f untt-linux-arm64

	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o untt-linux-amd64 -ldflags $(LDFLAGS) ./cmd/helm-unittest
	rm -rf $(BUILD)/pkg-linux-amd64 && mkdir -p $(BUILD)/pkg-linux-amd64/helm-unittest-linux-amd64
	cp untt-linux-amd64 README.md LICENSE plugin.yaml install-binary.sh install-binary.ps1 $(BUILD)/pkg-linux-amd64/helm-unittest-linux-amd64/
	tar -zcvf $(DIST)/helm-unittest-linux-amd64-$(VERSION).tgz -C $(BUILD)/pkg-linux-amd64 helm-unittest-linux-amd64
	rm -rf $(BUILD)/pkg-linux-amd64
	rm -f untt-linux-amd64

	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -o untt-macos-amd64 -ldflags $(LDFLAGS) ./cmd/helm-unittest
	rm -rf $(BUILD)/pkg-macos-amd64 && mkdir -p $(BUILD)/pkg-macos-amd64/helm-unittest-macos-amd64
	cp untt-macos-amd64 README.md LICENSE plugin.yaml install-binary.sh install-binary.ps1 $(BUILD)/pkg-macos-amd64/helm-unittest-macos-amd64/
	tar -zcvf $(DIST)/helm-unittest-macos-amd64-$(VERSION).tgz -C $(BUILD)/pkg-macos-amd64 helm-unittest-macos-amd64
	rm -rf $(BUILD)/pkg-macos-amd64
	rm -f untt-macos-amd64

	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o untt-macos-arm64 -ldflags $(LDFLAGS) ./cmd/helm-unittest
	rm -rf $(BUILD)/pkg-macos-arm64 && mkdir -p $(BUILD)/pkg-macos-arm64/helm-unittest-macos-arm64
	cp untt-macos-arm64 README.md LICENSE plugin.yaml install-binary.sh install-binary.ps1 $(BUILD)/pkg-macos-arm64/helm-unittest-macos-arm64/
	tar -zcvf $(DIST)/helm-unittest-macos-arm64-$(VERSION).tgz -C $(BUILD)/pkg-macos-arm64 helm-unittest-macos-arm64
	rm -rf $(BUILD)/pkg-macos-arm64
	rm -f untt-macos-arm64

	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o untt-windows-amd64.exe -ldflags $(LDFLAGS) ./cmd/helm-unittest
	rm -rf $(BUILD)/pkg-windows-amd64 && mkdir -p $(BUILD)/pkg-windows-amd64/helm-unittest-windows-amd64
	cp untt-windows-amd64.exe README.md LICENSE plugin.yaml install-binary.sh install-binary.ps1 $(BUILD)/pkg-windows-amd64/helm-unittest-windows-amd64/
	tar -zcvf $(DIST)/helm-unittest-windows-amd64-$(VERSION).tgz -C $(BUILD)/pkg-windows-amd64 helm-unittest-windows-amd64
	rm -rf $(BUILD)/pkg-windows-amd64
	rm -f untt-windows-amd64.exe

	shasum -a 256 -b $(DIST)/* > $(DIST)/helm-unittest-checksum.sha

.PHONY: helm4-package
helm4-package: dist ## Create a signed helm 4 plugin package, expect to have helm 4 installed

	cp -f README.md $(BUILD)
	cp -f LICENSE $(BUILD)
	cp -f plugin.yaml $(BUILD)
	cp -f install-binary.sh $(BUILD)
	cp -f install-binary.ps1 $(BUILD)
	chmod +x $(BUILD)/install-binary.ps1

	helm plugin package $(BUILD) --key $(PLUGIN_EMAIL) --keyring .secring.gpg --passphrase-file .passphrase --sign --destination $(DIST)

.PHONY: sign-dist
sign-dist: helm4-package ## Sign distribution packages
	@for f in $$(ls $(DIST)/*.* 2>/dev/null); do \
		echo "signing $$f"; \
		gpg --local-user $(PLUGIN_EMAIL) --armor --batch --pinentry-mode=loopback --passphrase-file .passphrase --output $$f.asc --detach-sign $$f; \
	done

.PHONY: bootstrap
bootstrap:

.PHONY: go-dependency
dependency: ## Dependency maintenance
	go get -u ./...
	go mod tidy

.PHONY: dockerimage-alpine
dockerimage-alpine: build-amd64 ## Build docker image
	docker buildx build --no-cache --platform linux/amd64 --build-arg HELM_VERSION=$(HELM_VERSION) -t $(DOCKER):$(VERSION)-alpine -f AlpineTest.Dockerfile .

.PHONY: dockerimage-plugin-alpine
dockerimage-plugin-alpine: dockerimage-alpine
	docker buildx build --no-cache --platform linux/amd64 -t $(DOCKER):$(VERSION)-plugin-alpine -f AlpineTestPlugin.Dockerfile .

.PHONY: dockerimage-fedora
dockerimage-fedora: build-amd64 ## Build docker image
	docker buildx build --no-cache --platform linux/amd64 --build-arg HELM_VERSION=$(HELM_VERSION) -t $(DOCKER):$(VERSION)-fedora -f FedoraTest.Dockerfile .

.PHONY: dockerimage-plugin-fedora
dockerimage-plugin-fedora: dockerimage-fedora
	docker buildx build --no-cache --platform linux/amd64 -t $(DOCKER):$(VERSION)-plugin-fedora -f FedoraTestPlugin.Dockerfile .

.PHONY: test-docker-alpine
test-docker-alpine: dockerimage-alpine ## Execute 'helm unittests' in container
	@for f in $(TEST_NAMES); do \
		echo "running helm unit tests in folder '$(PROJECT_DIR)/test/data/v3/$${f}'"; \
		docker run \
			--platform linux/amd64 \
			-v $(PROJECT_DIR)/test/data/v3/$${f}:/apps:z \
			--rm  $(DOCKER):$(VERSION)-alpine -f tests/*.yaml . --parallel --coverage;\
	done

.PHONY: test-docker-plugin-alpine
test-docker-plugin-alpine: dockerimage-plugin-alpine ## Execute 'helm unittests' in container
	@for f in $(TEST_HELM4_NAMES); do \
		echo "running helm unit tests in folder '$(PROJECT_DIR)/test/data/v4/$${f}'"; \
		docker run \
			--platform linux/amd64 \
			-v $(PROJECT_DIR)/test/data/v4/$${f}:/apps:z \
			--rm  $(DOCKER):$(VERSION)-plugin-alpine -f tests/*.yaml .;\
	done

.PHONY: test-docker-fedora
test-docker-fedora: dockerimage-fedora ## Execute 'helm unittests' in container
	@for f in $(TEST_NAMES); do \
		echo "running helm unit tests in folder '$(PROJECT_DIR)/test/data/v3/$${f}'"; \
		docker run \
			--platform linux/amd64 \
			-v $(PROJECT_DIR)/test/data/v3/$${f}:/apps:z \
			--rm  $(DOCKER):$(VERSION)-fedora -f tests/*.yaml . --parallel --coverage;\
	done

.PHONY: test-docker-plugin-fedora
test-docker-plugin-fedora: dockerimage-plugin-fedora ## Execute 'helm unittests' in container
	@for f in $(TEST_HELM4_NAMES); do \
		echo "running helm unit tests in folder '$(PROJECT_DIR)/test/data/v4/$${f}'"; \
		docker run \
			--platform linux/amd64 \
			-v $(PROJECT_DIR)/test/data/v4/$${f}:/apps:z \
			--rm  $(DOCKER):$(VERSION)-plugin-fedora -f tests/*.yaml .;\
	done

.PHONY: go-lint
go-lint: ## Execute golang linters
	gofmt -l -s -w .
	golangci-lint run --timeout=30m --fix ./...
