#!/usr/bin/env bash
# Download a pinned tool binary and check its SHA-256 before making it executable.
#
# Usage: fetch-tool.sh <url> <sha256> <destination>
set -euo pipefail

if [[ $# -ne 3 ]]; then
    echo "Usage: $0 <url> <sha256> <destination>" >&2
    exit 2
fi

url=$1
sha256=$2
dest=$3

mkdir -p "$(dirname "$dest")"
tmp=$(mktemp "${dest}.XXXXXX")
trap 'rm -f "$tmp"' EXIT

curl -fsSL --retry 3 -o "$tmp" "$url"
echo "${sha256}  ${tmp}" | sha256sum -c --quiet -
chmod +x "$tmp"
mv "$tmp" "$dest"
echo "Fetched $dest"
