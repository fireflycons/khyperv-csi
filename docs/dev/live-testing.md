# Live testing on the Hyper-V host

How to test the driver end to end on a real Hyper-V server and cluster, plus the status of the `fix/review-findings` branch, which is waiting for these tests. A new working session, on Windows or Linux, should start here.

## Status of `fix/review-findings` (as of 2026-12-04)

Delete this section when the branch is merged.

- **What the branch is.** A full code review on 2026-12-02 found 28 issues. Two of them together allowed unauthenticated remote code execution on the Hyper-V host: the API key middleware exempted every path, and PowerShell arguments were double-quoted, so `$(...)` ran. The branch fixes all the findings, then adds development tooling. There are 38 commits; `git log --reverse master..fix/review-findings` lists them. The subjects say what each one fixes.
- **Done.** Every planned code step is committed and pushed, and CI is green on every job (last run 47375455961, at `8b04765`). `make lint-all` and `make vulncheck` pass on Linux.
- **Not done:**
  1. The live tests below. Nothing on this branch has run against a real Hyper-V host or cluster yet. CI's `windows-service` job runs the real PowerShell module, but with Hyper-V mocked.
  2. The pull request. The plan is one PR from `fix/review-findings` into `master`. Open it with `gh pr create`, either before or after the live tests, as the user prefers. The `ci-success` check must pass, and the PR should show it as required. If it doesn't, check the ruleset in `.github/rulesets/master.json`.
  3. Check `zbuild/workflow/release-notes.sh` output against `git log` for one past tag range.
- **Decided, don't revisit:** one branch and one PR; the API key lives in a protected file under ProgramData, with `--api-key` kept as a fallback for existing installs; the readiness probe uses `/health` plus a livenessprobe sidecar; XFS is formatted with the xfsprogs `lts_5.15` profile because the user's nodes run kernel 5.15; no spelling checker (`typos`) in CI.

### How the user likes to work

- Finish a change and its local checks, then stop and show it before committing. Commit only when the user says so. Work through a list of steps one step at a time, pausing after each.
- Push only when the commit needs CI that can't run locally. On Linux, that means anything touching Windows-tagged Go code (`cmd/khypervprovider`, `internal/windows/...`), the PowerShell module or its tests, or the workflows. Otherwise commit locally and let the next push carry it.
- Chain `git add … && git commit …` with `&&`, never `;`, because a bad pathspec aborts the whole `git add`. Before pushing, compare `git show --stat HEAD` with the files you meant to commit.
- Use the language servers (gopls, PowerShell Editor Services) to find references before renaming or removing code. Also confirm PowerShell results with a text search; the PowerShell index has missed calls inside `InModuleScope { }` blocks.
- On Windows, gopls sees the `//go:build windows` files directly. The Linux-only code (`internal/linux/...`, `cmd/csi`) is then the code to check with `GOOS=linux go vet ./...` and `GOOS=linux golangci-lint run ./...`.

## The test environment

- A Windows machine running Hyper-V, hosting a Kubernetes cluster on Linux VMs. The user's test cluster runs Kubernetes 1.35.2, and its nodes run Linux kernel 5.15.
- Each node VM needs a virtual SCSI adapter and the Hyper-V KVP service (`/var/lib/hyperv/.kvp_pool_*`). See Requirements in [README.md](../../README.md).
- `helm` and `kubectl` where you run the chart install, pointing at the test cluster.

## Building on Windows

The Makefile's Windows branch expects GNU make, Go (the version in `go.mod`), git, Windows PowerShell 5.1, `curl`, and 7-Zip on PATH (7-Zip unpacks mockery).

```powershell
make test        # Go tests, including the Windows-tagged packages, against the real PowerShell module
make lint        # golangci-lint, plus the PowerShell module build
make executable  # packs the PowerShell module (.nupkg, embedded) and builds khypervprovider.exe
```

`make test-powershell` runs PSScriptAnalyzer and the Pester tests under Windows PowerShell 5.1. All PowerShell must stay 5.1 compatible: see Conventions in [CLAUDE.md](../../CLAUDE.md).

## The plugin image

The cluster needs an image of the branch's `hyperv-csi-plugin`, and none has been built yet. The Makefile builds images only on Linux (`make image`). Ask the user which way to go, because pushing can overwrite a published tag:

- **On Linux:** build it with `make image`, which tags `fireflycons/hyperv-csi-plugin:$(VERSION)` (0.2.0 from `VERSION.txt`), then retag it for testing, e.g. `:0.2.0-dev`, before pushing. Don't push over a released tag.
- **On Windows with Docker:** cross-compile with `$env:GOOS='linux'; $env:CGO_ENABLED='0'; go build -o hyperv-csi-plugin ./cmd/csi`, then `docker build -t <repo>:<dev-tag> --build-arg EXECUTABLE=hyperv-csi-plugin -f docker/Dockerfile .` and push it to a registry the nodes can pull from.

Whatever you choose, set `image.tag` (and `image.repository` if needed) when installing the chart. The chart's own default tag, `appVersion` in `chart/Chart.yaml`, is correct only in release builds, which stamp it.

## Installing

### The service (on the Hyper-V host, as Administrator)

```powershell
.\khypervprovider.exe remove          # if an earlier version is installed
.\khypervprovider.exe install --ssl   # or no --ssl for HTTP; --directory to choose the PV store
```

The installer prints the API key and the service URL. It writes the key to `%ProgramData%\khypervprovider\apikey`. The service listens on port 8080 by default. With `--ssl` it writes the generated CA certificate to the current directory; the chart needs it as `controller.caCert`.

### The chart

On Linux, `make install-csi` runs `zbuild/make/helm-install-local.sh`. Before running it, export `HV_APIKEY`, `HV_URL` and, for a self-signed certificate, `HV_CA`. It installs release `hyperv` in namespace `hyperv-csi-plugin` with `image.tag=$VERSION`. Elsewhere, do the same by hand:

```powershell
helm upgrade hyperv ./chart --install --create-namespace --namespace hyperv-csi-plugin `
  --set image.tag=<tag> `
  --set controller.apiKey=<key> `
  --set controller.serviceUrl=<url> `
  --set-file controller.caCert=<ca.pem> `
  --set controller.logLevel=5
```

The chart creates the StorageClasses `hv-block-storage`, `hv-block-storage-retain`, `hv-block-storage-xfs` and `hv-block-storage-xfs-retain`.

## Tests

Run these in order. Record any failure with the service's event log (Windows Event Viewer, source `khypervprovider`) and the controller and node pod logs.

1. **Service install and key storage.**
   - `sc.exe qc khypervprovider` must not show `--api-key` on the command line.
   - `icacls "$env:ProgramData\khypervprovider\apikey"` must grant access to SYSTEM and Administrators only.
2. **API security.** With `$url` and `$key` from the installer (add `-k` for a self-signed certificate):
   - `curl.exe "$url/volumes"` without the key → 403.
   - `curl.exe -H "X-Api-Key: $key" "$url/volumes"` → JSON with a `volumes` key.
   - `curl.exe -X POST -H "X-Api-Key: $key" "$url/volume/%24(calc)/size/1"` → 400, and no Calculator starts on the host.
   - `$url/healthz` and the Swagger UI (`$url/`) work without a key.
3. **Provision and mount.**
   - Create a PVC on `hv-block-storage-xfs`, and a pod that mounts it.
   - In the pod, `df -T` must show xfs on the mount.
   - A VHDX named after the PVC must appear in the PV store.
4. **Expand, then clean up.**
   - Increase the PVC's size. The VHDX and the filesystem in the pod should both grow.
   - Delete the pod, then the PVC. The VolumeAttachment must go, and so must the VHDX (with a non-retain class).
5. **A node VM disappears while a volume is attached.** Delete (or rename) a node's VM while it has a volume attached. The VolumeAttachment must still be cleaned up rather than stuck: unpublishing a volume from a missing VM or disk now succeeds.
6. **Optional: CSI spec compliance.** Run `csi-sanity` against the controller's socket.
