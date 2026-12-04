#!/usr/bin/env bash
# Report which developer tools are present. Exits 1 if any that make does not
# install itself are missing.
#
# Environment: the *_VERSION variables and HADOLINT (exported by the Makefile).
set -euo pipefail

PATH="$(pwd)/bin:$PATH"
missing=0

# found <name> <detail>
found() {
    printf '  %-14s ok       %s\n' "$1" "$2"
}

# on_path <name> <how to get it>
on_path() {
    local path
    if path=$(command -v "$1"); then
        found "$1" "$path"
    else
        printf '  %-14s MISSING  %s\n' "$1" "$2"
        missing=1
    fi
}

# fetched <name> <path>: tools make downloads into temp/ on first use.
fetched() {
    if [[ -x "$2" ]]; then
        found "$1" "$2"
    else
        printf '  %-14s -        %s (make fetches it on first use)\n' "$1" "$2"
    fi
}

echo "On PATH:"
on_path go "https://go.dev/dl (version in go.mod)"
on_path git "your package manager"
on_path golangci-lint "https://golangci-lint.run (make lint, make fmt)"
on_path pwsh "https://aka.ms/powershell (make test-powershell)"
on_path helm "https://helm.sh (make lint-chart, make install-csi)"
on_path docker "your package manager (make image)"
on_path gh "https://cli.github.com (creating pull requests)"
on_path swag "make swag (make swagger)"

echo "In bin/ or on PATH:"
on_path mockery "make install-tools (make mocks)"
on_path shellcheck "make install-tools (make lint-shell, make actionlint)"
on_path zizmor "make install-tools (make zizmor)"

echo "Pinned, in temp/:"
fetched actionlint "temp/actionlint-${ACTIONLINT_VERSION}/actionlint"
fetched shfmt "temp/shfmt-${SHFMT_VERSION}/shfmt"
fetched kubeconform "temp/kubeconform-${KUBECONFORM_VERSION}/kubeconform"
fetched hadolint "${HADOLINT}"
fetched govulncheck "temp/govulncheck-${GOVULNCHECK_VERSION}/govulncheck"
fetched trivy "temp/trivy-${TRIVY_VERSION}/trivy"

if [[ $missing -ne 0 ]]; then
    echo "Some tools are missing; make install-tools installs those it can."
fi

exit "$missing"
