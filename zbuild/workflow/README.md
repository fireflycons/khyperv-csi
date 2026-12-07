# Workflows

These workflows are used in github actions since running the make targets for some reason take four hours!


| Script | Used by | Purpose |
|---|---|---|
| `precheck.sh` | push | Sets `skip=true` for doc-only or `NO_CI` pushes. Never skips a pull request |
| `ci-success.sh` | push | The `ci-success` gate: fails unless every job passed. When precheck skipped them, the job is named `ci-skipped`, so the required check isn't reported. Reads `NEEDS` |
| `vulncheck.sh` | `make vulncheck` (push, release) | govulncheck for the Linux and Windows builds, with a placeholder for the embedded module package |
| `lint-chart.sh` | `make lint-chart` (push) | helm lint, required-value and kubeVersion checks, kubeconform on the rendered chart |
| `release-tag.sh` | merge-release | Tags a merged PR's merge commit `v<VERSION.txt>`; fails if the tag exists. Skipped when the PR title contains `NO_RELEASE` or Dependabot opened the PR. Reads `SHA`, `GH_REPO`, `GH_TOKEN` |
| `release-notes.sh <tag> <repo-url>` | release | Markdown list of non-merge commits since the previous `v*.*.*` tag, each linked, with the `NO_CI` and `NO_RELEASE` markers removed |
| `gh-*.ps1` | push, release | Build and test the Windows service and PowerShell module |
