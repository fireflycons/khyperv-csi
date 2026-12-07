#!/usr/bin/env bash
# Write release notes in Markdown to stdout: every non-merge commit since the
# previous release tag, each linked to its commit. The NO_CI and NO_RELEASE
# markers (any case, - or _) are removed from the subjects.
#
# Usage: release-notes.sh <tag> <repo-url>
#   tag       the release being made, e.g. v1.2.0 (any commit-ish works)
#   repo-url  e.g. https://github.com/owner/repo
set -euo pipefail

if [[ $# -ne 2 ]]; then
    echo "Usage: $0 <tag> <repo-url>" >&2
    exit 2
fi

tag=$1
url=${2%/}

if prev=$(git describe --tags --abbrev=0 --match 'v[0-9]*.[0-9]*.[0-9]*' "${tag}^" 2> /dev/null); then
    echo "## Changes since ${prev}"
    range="${prev}..${tag}"
else
    echo "## All commits to date"
    range="${tag}"
fi

echo
git log --no-merges --pretty="format:- %s ([%h](${url}/commit/%H))%n" "$range" |
    sed -E -e '/^$/d' \
        -e 's/[[:space:]]+[Nn][Oo][_-]([Cc][Ii]|[Rr][Ee][Ll][Ee][Aa][Ss][Ee])([^[:alnum:]_]|$)/\2/g'
