# CLAUDE.md

A CSI driver that provides Kubernetes persistent volumes as Hyper-V VHDX disks, for clusters whose Linux VMs run on a single Hyper-V server. It is a dev/test tool, not production-ready.

Read [docs/dev/live-testing.md](docs/dev/live-testing.md) before starting work: it gives open items, how the user likes to work, and how to build, install and test on real Hyper-V.

## Architecture

There are two binaries from one Go module (`github.com/fireflycons/hypervcsi`), separated by build tags:

- **`khypervprovider.exe`** (`//go:build windows`, `cmd/khypervprovider`)
  - A Windows service that serves a gin REST API, secured by an API key header (`X-Api-Key`).
  - It executes cmdlets from the embedded PowerShell module `powershell-modules/khyperv-csi` through a single long-lived shell (`internal/windows/powershell`, which wraps `fireflycons/go-powershell`). Calls are serialised by the shell's mutex.
  - Request flow: `controller/routes.go` (HTTP handlers) → `controller/*.go` → `vhd/*.go` (build `powershell.Cmdlet`) → PowerShell module functions. Module functions are prefixed `PV`, e.g. `Get-PVDisk`, which is defined as `Get-Disk` in the module.
- **`hyperv-csi-plugin`** (`//go:build linux`, `cmd/csi`)
  - The in-cluster CSI driver, adapted from DigitalOcean's `csi-digitalocean`. It's in `internal/linux/driver`.
  - Controller mode is enabled when an API key is set. It calls the REST service via `internal/hyperv` (the client).
  - Node mode mounts disks found at `/dev/disk/by-id/scsi-3<wwn>`, which is derived from the VHD DiskIdentifier (`hypervDiskByID` in `node.go`).
  - Both modes read the VM name and ID from Hyper-V KVP (`internal/linux/kvp`, `/var/lib/hyperv/.kvp_pool_*`). The VM ID is the CSI node ID.
- Shared code: `internal/models`, which includes `rest/` for API types, plus `internal/common`, `internal/constants` and `cmd/shared` (the `gendoc` and `sysinfo` subcommands).
- Deployment:
  - `chart/` is the Helm chart: a controller StatefulSet, a node DaemonSet, the CSIDriver object and StorageClasses.
  - `docker/Dockerfile` is the Alpine image for the Linux binary.

### Error-code convention (end to end)
1. PowerShell functions throw `"<GRPC_CODE> : message"`, e.g. `NOT_FOUND : …`.
2. `powershell.extractCsiErrorCode` parses the code into a `RunnerError`, which converts to a `*rest.Error` through `errors.As`.
3. `controller/routes.go` `codeLookup` maps the gRPC code to an HTTP status.
4. The client `apiCall` decodes `rest.Error`.
5. `driver.processErrorReturn` turns it into `status.Error`.

Keep all five places consistent when adding error cases.

### Server/client contract
The REST response types are defined separately on each side: server handlers return `internal/models` or `rest` types, and the client decodes `rest` types. Most client tests mock HTTP using the client's own types, so they can't catch a contract mismatch. The contract tests can: `internal/models/rest/contract` holds one example request per endpoint and the response body the service sends (`testdata/*.json`).
- The Windows controller test (`contract_test.go`) sends each request to the routes from `controller.RegisterRoutes`, which the service uses too, and checks that the response matches the fixture.
- The client test (`internal/hyperv/contract_test.go`) serves the fixtures only to the exact request, and checks that the real client decodes every field.

When you change a route or a response, update the fixtures and both tests. When you add an endpoint, add a case.

## Commands

Run everything through the Makefile; `make help` lists the targets.

- `make install-tools` installs the developer tools that `make` can install, and `make check-tools` (Linux) reports which are missing. [zbuild/make/README.md](zbuild/make/README.md) lists them all. `gh` is needed to create the PR.
- `make lint-all` (Linux) runs every linter below, the PowerShell analyzer and tests, and `make vulncheck`.

- `make test`: runs the tests for the host OS only. Windows-tagged packages (`cmd/khypervprovider`, `internal/windows/...`) are tested only on Windows, which in practice means the CI `windows-service` job. Those tests run the real PowerShell module.
- `make fmt`: formats Go code (gofmt, plus goimports with this module's imports grouped last) and runs `go mod tidy`. `make lint` and CI fail on unformatted code, and CI also runs `go mod tidy -diff`.
- `make vulncheck` (Linux): runs govulncheck (pinned in the Makefile) over the Linux and Windows builds, covering dependencies and the standard library. CI runs it on every push and before a release.
- `make lint-workflows` (Linux): runs actionlint (with shellcheck on `run:` scripts if it is in `bin/` or on PATH) and zizmor over the workflows and `.github/dependabot.yml` (config in `.github/zizmor.yml`; `make install-tools` puts shellcheck and zizmor in `bin/`). CI runs both in the `workflow-lint` job.
- `make lint-shell` (Linux): runs shellcheck and shfmt on the shell scripts. shfmt takes its style from `.editorconfig` (4 spaces, spaced redirects); fix formatting with `temp/shfmt-<ver>/shfmt -w`.
- `make lint-docker`: runs hadolint on `docker/Dockerfile` (config `.hadolint.yaml`). It downloads a pinned hadolint and checks its SHA-256 (`zbuild/make/fetch-tool.sh`, or `fetch-tool.ps1` on Windows). CI runs it in the `workflow-lint` job.
- `make scan-image IMAGE=<ref>` (Linux): runs trivy (pinned and checksum-verified the same way) on an image, and fails on fixable HIGH or CRITICAL vulnerabilities. The release workflow runs it before pushing the image.
- `make lint`: runs golangci-lint (config in `.golangci.yml`). On Linux you can also lint the Windows code with `GOOS=windows golangci-lint run ./internal/...`.
- `make test-powershell` (or `pwsh -File powershell-modules/Invoke-Tests.ps1`): runs PSScriptAnalyzer, then the Pester unit tests for the PowerShell module. Hyper-V is mocked, so it runs on Linux too. See [powershell-modules/README.md](powershell-modules/README.md) for how the stubs and fake work. CI runs it under pwsh on Linux and Windows, and under Windows PowerShell 5.1.
- `make test-live CRED=<clixml>` (Windows): runs the live suite in `test/live` (build tags `windows && live`) against the installed service and chart. See [docs/dev/live-testing.md](docs/dev/live-testing.md). CI only vets it.
- `make executable`: builds the binary for the host OS.
- `make powershell` (Windows only): packs the module into `cmd/khypervprovider/psmodule/khyperv-csi.<ver>.nupkg`, which is embedded with `go:embed`. The file is gitignored, so `GOOS=windows go vet ./cmd/...` fails on Linux unless it is present.
- `make swagger`: regenerates `internal/windows/swaggerui` from the swag annotations in `controller/routes.go`.
- `make mocks`: runs mockery (config in `.mockery.yml`), which generates `mocks_test.go` in each package.
- `make image`, `make install-csi`: build the image and install into the current kube context.
- Check chart changes with `make lint-chart`. It runs `helm lint --strict`, checks that rendering fails without the required values or on a Kubernetes older than the chart's `kubeVersion`, and validates the rendered manifests with kubeconform against `K8S_VERSIONS` in the Makefile. CI runs it in the lint job.
- After changing CLI flags or help text, regenerate `docs/` with each binary's `gendoc` subcommand.

## Conventions

- Commit subjects: `(fix): …`, `(feat): …`, `(chore): …`. Add `NO_CI` to skip CI for doc-only changes (see `zbuild/workflow/precheck.sh`). Only the latest commit of a push counts, and pull requests are never skipped.
- Tests use testify suites (`suite_test.go` in each package).
- All PowerShell (module, tests, build scripts) must stay **Windows PowerShell 5.1 compatible**, because the service falls back to `powershell.exe` when `pwsh` isn't installed. That means no `??`, `?.`, ternary operator, `&&`/`||`, three-argument `Join-Path` or `-AsHashtable`, and ASCII-only files. PSScriptAnalyzer (`PSUseCompatibleSyntax`) checks this.
- Pester tests for known, not-yet-fixed bugs are tagged `KnownBug` and skipped. Unskip them in the fixing change.
- Lint suppressions use `//nolint:<linter> // reason`.
- The version comes from `VERSION.txt`, read by `zbuild/workflow/gh-funcs.ps1` (the release tag, `RELEASE_TAG`, overrides it). Release builds also stamp it on the chart.
- Merging a PR to `master` releases it: `merge-release.yml` tags the merge commit `v<VERSION.txt>` (`zbuild/workflow/release-tag.sh`) and calls `release.yml`. Put `NO_RELEASE` in the PR title to merge without releasing; Dependabot PRs never release. A releasing PR must bump `VERSION.txt`, or the tag job fails because the tag exists. Pushing a `v*.*.*` tag by hand also releases.
- A release builds both binaries, pushes `fireflycons/hyperv-csi-plugin:<ver>` and packages the chart. Release notes list every non-merge commit since the previous release tag (`zbuild/workflow/release-notes.sh`), so merges that didn't release are included in the next release.
- Workflows: pin every action to a commit SHA with its version as a comment (`uses: owner/repo@<sha> # v1.2.3`), using `pinact run`. Every checkout sets `persist-credentials: false`, permissions are read-only unless a job needs more, and `${{ }}` values reach `run:` scripts only through `env:`.
- Merging to `master` needs a PR and a passing `ci-success` check; admins may bypass. `ci-success` (in `push.yml`, logic in `zbuild/workflow/ci-success.sh`) is the only required check, so add any new job to its `needs`. A run that precheck skipped names that job `ci-skipped`, so it never satisfies the check. The ruleset is kept in `.github/rulesets/master.json`. Apply it with `gh api --method POST repos/fireflycons/khyperv-csi/rulesets --input .github/rulesets/master.json`, or update it with `--method PUT repos/fireflycons/khyperv-csi/rulesets/<id>`.
