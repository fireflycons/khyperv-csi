#!/usr/bin/env bash
# Create the release tag v<VERSION.txt> on a merge commit, for merge-release.yml.
# Fails if the tag already exists: bump VERSION.txt in the pull request, or put
# NO_RELEASE in its title so that the merge does not release.
# Input: SHA (the merge commit), GH_REPO and GH_TOKEN (for gh api).
# Output: tag=<tag> in GITHUB_OUTPUT.
set -euo pipefail

: "${SHA:?SHA must hold the merge commit}"
: "${GH_REPO:?GH_REPO must name the repository}"

version=$(head -n 1 VERSION.txt | tr -d '[:space:]')
if ! [[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    echo "::error::VERSION.txt does not hold a version like 1.2.3: '$version'"
    exit 1
fi

tag="v$version"

if gh api "repos/$GH_REPO/git/ref/tags/$tag" > /dev/null 2>&1; then
    echo "::error::Tag $tag already exists. Bump VERSION.txt to release, or put NO_RELEASE in the pull request title."
    exit 1
fi

gh api "repos/$GH_REPO/git/refs" -f "ref=refs/tags/$tag" -f "sha=$SHA" > /dev/null
echo "Created tag $tag on $SHA"
echo "tag=$tag" >> "$GITHUB_OUTPUT"
