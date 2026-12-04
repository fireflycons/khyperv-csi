VERSION ?= 0.1.0
export

ifeq ($(OS),Windows_NT)     # is Windows_NT on XP, 2000, 7, Vista, 10...
    detected_OS := Windows
	POWERSHELL = C:/Windows/System32/WindowsPowerShell/v1.0/powershell.exe  -ExecutionPolicy Unrestricted -NoProfile -NonInteractive
	MODULE = $(shell $(POWERSHELL) -Command "(Get-Content .\go.mod | Select-String 'module') -split ' ' | Select-Object -Last 1")
	BUILD_DATE = $(shell $(POWERSHELL) -Command "(Get-Date).ToUniversalTime().ToString('ddd MMM dd HH:mm:ss UTC yyyy')")
	MOCKERY = mockery.exe
	SWAGGER = swagger
	SWAGDIR = internal/windows
	SWAGGERFILES = $(SWAGDIR)/controller/routes.go internal/models/rest/*.go internal/models/get-vhd.go
	SOURCE_FILES_RAW = $(shell $(POWERSHELL) -File zbuild/make/get-windowsdeps.ps1)
	SOURCE_FILES = $(shell echo | set /p="$(SOURCE_FILES_RAW)")
	LOGGING_FILES_RAW = $(shell $(POWERSHELL) -File zbuild/make/get-loggingdeps.ps1)
	LOGGING_FILES = $(shell echo | set /p="$(LOGGING_FILES_RAW)")
	LINT_TARGETS = powershell
	MOCK_TARGETS = internal/windows/powershell/runner.go
	TEST_TARGETS = powershell install-module
	BIN_TARGET = khypervprovider.exe
	MAIN_DIR = ./cmd/khypervprovider
	CGO =
	PSMODULE_TARGET = powershell
else
    detected_OS := $(shell uname)  # same as "uname -s"
	MODULE=$(shell grep -oP 'module\s+\K[\w\/\.]+' go.mod)
	BUILD_DATE = $(shell date -u)
	MOCKERY = mockery
	SWAGGER =
	SOURCE_FILES = $(shell find ./cmd/csi ./cmd/shared ./internal/common ./internal/constants ./internal/linux ./internal/models -type f -name '*.go' -print )
	LOGGING_FILES = $(shell find ./internal/logging/ -type d -name wineventlog -prune -o -type f -name '*.go' -not -name 'win*.go' -print)
	LINT_TARGETS =
	TEST_TARGETS =
	MOCK_TARGETS = internal/linux/driver/mounter.go internal/linux/kvp/metadata.go
	BIN_TARGET = hyperv-csi-plugin
	MAIN_DIR = ./cmd/csi
	CGO = CGO_ENABLED=0
	PSMODULE_TARGET =
	POWERSHELL = pwsh -NoProfile -NonInteractive

endif
COMMIT_HASH = $(shell git rev-parse --short HEAD)
GOVULNCHECK_VERSION = v1.10.0
ACTIONLINT_VERSION = v1.7.12
SHFMT_VERSION = v3.12.0
KUBECONFORM_VERSION = v0.8.0
TRIVY_VERSION = 0.77.0
TRIVY_SHA256 = c9504e6ff8184b91e8e7266c84ad8538f76347f1e5488e07cb083855883cd9a6
HADOLINT_VERSION = v2.15.1
HADOLINT_URL = https://github.com/hadolint/hadolint/releases/download/$(HADOLINT_VERSION)
ifeq ($(OS),Windows_NT)
	HADOLINT = temp/hadolint-$(HADOLINT_VERSION)/hadolint.exe
	HADOLINT_ASSET = hadolint-windows-x86_64.exe
	HADOLINT_SHA256 = 01d927294962b5387f9ead4f18679158452be4f17c765ad0bdffe5264b9c7b0a
	FETCH_TOOL = $(POWERSHELL) -File zbuild/make/fetch-tool.ps1
else
	HADOLINT = temp/hadolint-$(HADOLINT_VERSION)/hadolint
	HADOLINT_ASSET = hadolint-linux-x86_64
	HADOLINT_SHA256 = c7187db94eeeeca956519a6af171adc31453941a1e777961f6e680f697c8c507
	FETCH_TOOL = zbuild/make/fetch-tool.sh
endif
# Kubernetes versions to validate the chart against: the minimum (keep in step
# with kubeVersion in chart/Chart.yaml), the test cluster's minor and the latest.
# Each needs a schema in https://github.com/yannh/kubernetes-json-schema.
K8S_MIN_VERSION = 1.20.0
K8S_VERSIONS = 1.20.15 1.35.11 1.37.3
# ZIZMOR_VERSION is also set in .github/workflows/push.yml (zizmor-action).
ZIZMOR_VERSION = 1.33.1

.PHONY: help



help: ## Display this help.
ifeq ($(detected_OS),Windows)
	@powershell -NoProfile -Command " \
	  Write-Host ''; \
	  Write-Host 'Usage:'; \
	  $$pattern = '^[a-zA-Z0-9_-]+:.*?##'; \
	  $$category = '^##@'; \
	  Get-Content $(MAKEFILE_LIST) | ForEach-Object { \
	    if ($$_ -match $$pattern) { \
	      $$parts = $$_ -split ':.*##'; \
	      Write-Host ('  {0,-15} {1}' -f $$parts[0], $$parts[1]) -ForegroundColor Cyan \
	    } elseif ($$_ -match $$category) { \
	      Write-Host ('{0}' -f ($$_ -replace '^##@', '')) -ForegroundColor White \
	    } \
	  } \
	"

else  # Linux

	@awk 'BEGIN {FS = ":.*##"; \
	    printf "\nUsage:\n  make \033[36m<target>\033[0m\n"} \
	    /^[a-zA-Z_0-9-]+:.*?##/ {printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2} \
	    /^##@/ {printf "\n\033[1m%s\033[0m\n", substr($$0, 5)}' $(MAKEFILE_LIST)

endif

##@ Environment

bin/$(MOCKERY):
ifeq ($(detected_OS),Windows)
	@if not exist bin mkdir bin
	@curl -L -o mockery.tar.gz https://github.com/vektra/mockery/releases/download/v3.5.5/mockery_3.5.5_Windows_x86_64.tar.gz
	@7z x mockery.tar.gz -otmp
	@7z x tmp\mockery.tar -obin
	@del mockery.tar.gz
	@rmdir /s /q tmp
else
	@mkdir -p bin
	@curl -L -o mockery.tar.gz https://github.com/vektra/mockery/releases/download/v3.5.5/mockery_3.5.5_Linux_x86_64.tar.gz
	@tar -xzf mockery.tar.gz -C bin
	@rm mockery.tar.gz
endif

.PHONY: install-tools
install-tools: bin/$(MOCKERY)  ## Install build tools


##@ Build

# ------------ MOCKS -------------
temp/mocks.build: install-tools $(MOCK_TARGETS) go.mod
ifeq ($(detected_OS),Windows)
	@if not exist temp mkdir temp
else
	@mkdir -p temp
endif
	@bin/$(MOCKERY)
	@echo "mocks built" > temp/mocks.build

.PHONY: mocks ## Generate mocks
mocks: temp/mocks.build

# ------------ SWAGGER -------------
$(SWAGDIR)/swaggerui/docs.go: $(SWAGGERFILES)
	swag fmt -g $(SWAGDIR)/controller/routes.go
	swag init -g $(SWAGDIR)/controller/routes.go --output $(SWAGDIR)/swaggerui

.PHONY: swagger
swagger: $(SWAGDIR)/swaggerui/docs.go ## Build swagger UI components.

# ------------ POWERSHELL -------------
ifeq ($(detected_OS),Windows)

PS_FILES := $(shell $(POWERSHELL) -Command 'Get-ChildItem -Recurse -Filter *.ps* -Path powershell-modules | ForEach-Object { Write-Host -NoNewLine $$_.FullName ""}')

cmd/khypervprovider/psmodule/khyperv-csi.$(VERSION).nupkg: $(PS_FILES)
	@$(POWERSHELL) -Command "Remove-Item -Force cmd\khypervprovider\psmodule\*.nupkg"
	@$(POWERSHELL) -File powershell-modules/build-module.ps1 -Version $(VERSION) -Target "$@"
	@go generate ./cmd/khypervprovider/psmodule

.PHONY: powershell
powershell: cmd/khypervprovider/psmodule/khyperv-csi.$(VERSION).nupkg ## (Windows) Build khyperv-csi PowerShell Module

endif

# ------------ EXECUTABLE -------------

$(BIN_TARGET): $(SWAGGER) $(SOURCE_FILES) $(LOGGING_FILES)
	$(CGO) go build -o $(BIN_TARGET) -ldflags "-s -w -X $(MODULE)/internal/common.Version=$(VERSION) -X $(MODULE)/internal/common.CommitHash=$(COMMIT_HASH) -X '$(MODULE)/internal/common.BuildDate=$(BUILD_DATE)'" $(MAIN_DIR)
ifeq ($(GITHUB_ACTIONS),true)
	echo "ARTIFACT=$(BIN_TARGET)" >> $$GITHUB_ENV
endif

.PHONY: executable
executable: $(PSMODULE_TARGET) $(BIN_TARGET) ## Build Executable (Hyper-V service on Windows, Driver on Linux)

# ------------ DOCKER -------------

##@ Docker (Linux only)

image: executable ## Make docker image
ifneq ($(detected_OS),Windows)
	docker login
	docker build -t fireflycons/$(BIN_TARGET):$(VERSION) --build-arg EXECUTABLE=$(BIN_TARGET) -f docker/Dockerfile .
else
	echo "image: Nothing to do for Windows"
endif

docker-push: image ## Push docker image
ifneq ($(detected_OS),Windows)
	docker push fireflycons/$(BIN_TARGET):$(VERSION)
else
	echo "image: Nothing to do for Windows"
endif


##@ Testing

# ------------------ TESTS ------------------

.PHONY: install-module
install-module: powershell ## (Windows) Install the powershell module as current user (for tests)
ifeq ($(detected_OS),Windows)
	@$(POWERSHELL) -File cmd\khypervprovider\psmodule\install-module.ps1 -Package cmd/khypervprovider/psmodule/khyperv-csi.$(VERSION).nupkg -CurrentUser
else
	echo "install-module: Nothing to do for Linux"
endif

.PHONY: install-csi
install-csi: ## (Linux) Install CSI plugin locally to Kubernetes current context
ifeq ($(detected_OS),Windows)
	echo "install-csi: Nothing to do for Windows"
else
	zbuild/make/helm-install-local.sh
endif

.PHONY: test
test: $(TEST_TARGETS) ## Test components approriate for OS this runs on
	@go test -timeout 1m -v ./...


.PHONY: test-powershell
test-powershell: ## Lint (PSScriptAnalyzer) and test (Pester) the PowerShell module. Needs pwsh on Linux
	@$(POWERSHELL) -File powershell-modules/Invoke-Tests.ps1

temp/golangci-lint.ok: .golangci.yml $(SOURCE_FILES) $(LOGGING_FILES)
	golangci-lint run --timeout 2m30s ./...
ifeq ($(detected_OS),Windows)
	@cmd /c "if not exist temp mkdir temp"
	@cmd /c "type nul > temp\golangci-lint.ok"
else
	@mkdir -p temp
	@touch temp/golangci-lint.ok
endif

.PHONY: lint-windows
lint-windows: powershell temp/golangci-lint.ok

.PHONY: lint
lint: $(LINT_TARGETS) temp/golangci-lint.ok	## Run linter over source code

.PHONY: fmt
fmt: ## Format Go source (gofmt, goimports) and tidy go.mod
	golangci-lint fmt
	go mod tidy

.PHONY: vulncheck
vulncheck: ## (Linux) Check the Linux and Windows builds for known vulnerabilities (govulncheck)
	@zbuild/workflow/vulncheck.sh

.PHONY: lint-workflows
lint-workflows: actionlint zizmor ## (Linux) Lint the GitHub Actions workflows

.PHONY: actionlint
actionlint: temp/actionlint-$(ACTIONLINT_VERSION)/actionlint ## (Linux) actionlint, with shellcheck on run: scripts when installed
	@PATH="$(CURDIR)/bin:$$PATH" temp/actionlint-$(ACTIONLINT_VERSION)/actionlint

temp/actionlint-$(ACTIONLINT_VERSION)/actionlint:
	GOBIN="$(CURDIR)/temp/actionlint-$(ACTIONLINT_VERSION)" go install github.com/rhysd/actionlint/cmd/actionlint@$(ACTIONLINT_VERSION)

.PHONY: zizmor
zizmor: ## (Linux) zizmor security audit of the workflows (needs zizmor $(ZIZMOR_VERSION) in bin/ or on PATH)
	@PATH="$(CURDIR)/bin:$$PATH"; command -v zizmor >/dev/null || { echo "zizmor not found: install $(ZIZMOR_VERSION) into bin/ (https://github.com/zizmorcore/zizmor/releases)"; exit 1; }
	@PATH="$(CURDIR)/bin:$$PATH" zizmor --offline --no-progress .github/workflows/

.PHONY: lint-shell
lint-shell: temp/shfmt-$(SHFMT_VERSION)/shfmt ## (Linux) shellcheck and shfmt (style from .editorconfig) on the shell scripts
	@PATH="$(CURDIR)/bin:$$PATH"; command -v shellcheck >/dev/null || { echo "shellcheck not found: install it into bin/ or on PATH"; exit 1; }
	@git ls-files -z '*.sh' '*.bash' | PATH="$(CURDIR)/bin:$$PATH" xargs -0 shellcheck
	@git ls-files -z '*.sh' '*.bash' | xargs -0 temp/shfmt-$(SHFMT_VERSION)/shfmt -d

temp/shfmt-$(SHFMT_VERSION)/shfmt:
	GOBIN="$(CURDIR)/temp/shfmt-$(SHFMT_VERSION)" go install mvdan.cc/sh/v3/cmd/shfmt@$(SHFMT_VERSION)

.PHONY: lint-chart
lint-chart: temp/kubeconform-$(KUBECONFORM_VERSION)/kubeconform ## Lint the Helm chart and validate the rendered manifests (kubeconform)
	@KUBECONFORM=temp/kubeconform-$(KUBECONFORM_VERSION)/kubeconform zbuild/workflow/lint-chart.sh

temp/kubeconform-$(KUBECONFORM_VERSION)/kubeconform:
	GOBIN="$(CURDIR)/temp/kubeconform-$(KUBECONFORM_VERSION)" go install github.com/yannh/kubeconform/cmd/kubeconform@$(KUBECONFORM_VERSION)

.PHONY: lint-docker
lint-docker: $(HADOLINT) ## Lint the Dockerfile with hadolint (config: .hadolint.yaml)
	$(HADOLINT) docker/Dockerfile

$(HADOLINT):
	$(FETCH_TOOL) $(HADOLINT_URL)/$(HADOLINT_ASSET) $(HADOLINT_SHA256) $@

.PHONY: scan-image
scan-image: temp/trivy-$(TRIVY_VERSION)/trivy ## (Linux) Fail if IMAGE has fixable HIGH or CRITICAL vulnerabilities (trivy)
	@test -n "$(IMAGE)" || { echo "Set IMAGE, e.g. make scan-image IMAGE=fireflycons/hyperv-csi-plugin:0.1.0"; exit 1; }
	temp/trivy-$(TRIVY_VERSION)/trivy image --exit-code 1 --severity CRITICAL,HIGH --ignore-unfixed --no-progress "$(IMAGE)"

temp/trivy-$(TRIVY_VERSION)/trivy:
	zbuild/make/fetch-tool.sh https://github.com/aquasecurity/trivy/releases/download/v$(TRIVY_VERSION)/trivy_$(TRIVY_VERSION)_Linux-64bit.tar.gz $(TRIVY_SHA256) temp/trivy-$(TRIVY_VERSION)/trivy.tar.gz
	tar -xzf temp/trivy-$(TRIVY_VERSION)/trivy.tar.gz -C temp/trivy-$(TRIVY_VERSION) trivy
	rm temp/trivy-$(TRIVY_VERSION)/trivy.tar.gz
