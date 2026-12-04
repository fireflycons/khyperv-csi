# Make helpers

These PowerShell scripts are leveraged by `make` to aid in dependency gathering

The bash script contains logic to install the CSI driver onto a local cluster for testing

`fetch-tool.sh` (Linux) and `fetch-tool.ps1` (Windows) download a pinned tool binary, such as hadolint or trivy, and check its SHA-256 before using it. The versions and checksums are set in the Makefile.
