#!/usr/bin/env bash
# Run govulncheck over the Linux and Windows builds, from Linux.
#
# govulncheck reads GOOS to pick the build, so the tool is built once for the
# host and then run for each target. The Windows service embeds the PowerShell
# module package, which only a Windows build creates, so an empty placeholder
# stands in for it while checking (the analysis only needs the file to exist).
#
# Environment: GOVULNCHECK_VERSION, e.g. v1.10.0 (set by the Makefile).
set -euo pipefail

: "${GOVULNCHECK_VERSION:?GOVULNCHECK_VERSION must be set}"

bindir="$(pwd)/temp/govulncheck-${GOVULNCHECK_VERSION}"
tool="${bindir}/govulncheck"
if [[ ! -x "$tool" ]]; then
    GOBIN="$bindir" go install "golang.org/x/vuln/cmd/govulncheck@${GOVULNCHECK_VERSION}"
fi

embed_go=cmd/khypervprovider/psmodule/module_embed.go
nupkg="$(dirname "$embed_go")/$(sed -n 's#^//go:embed \(.*\.nupkg\)$#\1#p' "$embed_go")"
created=""
# shellcheck disable=SC2329 # called by the EXIT trap
cleanup() {
    if [[ -n "$created" ]]; then
        rm -f "$created"
    fi
}
trap cleanup EXIT

if [[ ! -e "$nupkg" ]]; then
    touch "$nupkg"
    created="$nupkg"
fi

status=0
for goos in linux windows; do
    echo "== govulncheck GOOS=${goos}"
    GOOS="$goos" "$tool" ./... || status=1
done

exit "$status"
