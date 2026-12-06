# Make helpers

These PowerShell scripts are leveraged by `make` to aid in dependency gathering

The bash script contains logic to install the CSI driver onto a local cluster for testing

`fetch-tool.sh` (Linux) and `fetch-tool.ps1` (Windows) download a pinned tool binary, such as hadolint or trivy, and check its SHA-256 before using it. The versions and checksums are set in the Makefile.

`check-tools.sh` is run by `make check-tools`.

## Developer tools

`make check-tools` (Linux) reports which of these are present. `make install-tools` installs the ones that `make` can.

| Tool | Used by | How to get it |
|---|---|---|
| go | everything | https://go.dev/dl, at the version in `go.mod` |
| golangci-lint | `make lint`, `make fmt` | https://golangci-lint.run |
| pwsh | `make test-powershell` | https://aka.ms/powershell (Windows PowerShell 5.1 works on Windows) |
| helm | `make lint-chart`, `make install-csi` | https://helm.sh |
| docker | `make image` | your package manager |
| gh | creating pull requests | https://cli.github.com |
| swag | `make swagger` | `make swag` (`go install` at the version in `go.mod`) |
| mockery | `make mocks` | `make install-tools`, into `bin/` |
| shellcheck, zizmor | `make lint-shell`, `make lint-workflows` | `make install-tools` (Linux), pinned and checksum-verified, into `bin/`. An existing copy is kept |
| actionlint, shfmt, kubeconform, govulncheck | the lint targets, `make vulncheck` | fetched into `temp/<tool>-<version>/` on first use (`go install`) |
| hadolint, trivy | `make lint-docker`, `make scan-image` | fetched into `temp/<tool>-<version>/` on first use, checksum-verified |

`make lint-all` (Linux) runs every linter, the PowerShell analyzer and tests, and `make vulncheck`.
