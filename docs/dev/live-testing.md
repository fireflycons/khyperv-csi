# Live testing on the Hyper-V host

How to test the driver end to end on a real Hyper-V server and cluster, plus the status of the `fix/review-findings` branch, which is waiting for these tests. A new working session, on Windows or Linux, should start here.

## Status of `fix/review-findings` (as of 2026-12-06)

Delete this section when the branch is merged.

- **What the branch is.** A full code review on 2026-12-02 found 28 issues. Two of them together allowed unauthenticated remote code execution on the Hyper-V host: the API key middleware exempted every path, and PowerShell arguments were double-quoted, so `$(...)` ran. The branch fixes all the findings, then adds development tooling. `git log --reverse master..fix/review-findings` lists the commits; the subjects say what each one fixes.
- **Done.** Every commit is pushed, and CI was green on every job at `8df9cec` (run 47672680191), the first run with `TestWriteApiKeyFile` and `TestRegisterEventSource`, which need elevation. `make lint-all` and `make vulncheck` pass on Linux.
- **Done on Windows, 2026-12-05:** `d1210df` bumps the version to 0.2.0 everywhere; `945b276` fixes `make test-powershell` under Windows PowerShell 5.1; `7c40882` skips `TestWriteApiKeyFile` when the process isn't elevated. All local checks passed at `7c40882`: Go tests, golangci-lint v2.15.0 for both builds, Pester (152 passed) and PSScriptAnalyzer under 5.1, hadolint, and trivy on the image.
- **Live tests passed, 2026-12-06.** Tests 1 to 6 below passed on Hyper-V Server 2019, which has only Windows PowerShell 5.1, so every call went through the 5.1 fallback. Also covered: ext4 as well as xfs, volumes on both workers, a retain class, and the leftovers of an install a year old. A `Released` PV whose disk no longer existed, and its VolumeAttachment still marked attached, were detached and deleted as soon as the new driver started. Test 7 (csi-sanity) was not run.
- **Bugs the live tests found, fixed in the commit "(fix): Event log, private key ACLs and API key redaction".** All three predate this branch, and all three fixes were checked on the host and cluster after a reinstall:
  1. The service never wrote to the event log. At startup it registers its event source again; `x/sys/windows/svc/eventlog` fails for an existing source with a plain error, not `ERROR_ALREADY_EXISTS`, so the logger silently dropped its event log hook. It now checks the registry key first.
  2. The generated `ca.key` and `server.key` inherited read access for all users from the install directory. They are now SYSTEM and Administrators only, like the API key file.
  3. `common.Redact` showed 16 of the 32 hex digits of a UUID API key in the debug log. It now shows only the last 4 characters.
- **Test setup removed, 2026-12-06.** The service and the chart are uninstalled, and the test namespace is deleted. To test again, install from scratch as described below. The last test image, `fireflycons/hyperv-csi-plugin:0.2.0-dev2`, has the three fixes and is still on Docker Hub, but a rebuild needs a new dev tag.
- **Next:** merge PR #8. Its title has `NO_RELEASE`, so merging doesn't release. To release 0.2.0 afterwards, push tag `v0.2.0` on the merge commit, or merge a later PR without `NO_RELEASE`. When pushing code, keep a commit that needs CI on top: `zbuild/workflow/precheck.sh` decides from the latest commit alone, so a `NO_CI` or markdown-only commit on top skips CI for the whole push.
- **Not done:**
  1. The pull request. The plan is one PR from `fix/review-findings` into `master`, opened with `gh pr create`. The `ci-success` check must pass, and the PR should show it as required. If it doesn't, check the ruleset in `.github/rulesets/master.json`.
  2. Check `zbuild/workflow/release-notes.sh` output against `git log` for one past tag range.
  3. Ask the user: the chart marks `hv-block-storage` as the cluster's default StorageClass (`chart/templates/storage-classes.yaml`). On a cluster with no other default, every PVC without a class gets a Hyper-V disk. Should that be a values option?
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

Things that trip up a local Windows run:

- `make test` needs the module installed for the current user first: `make install-module`.
- Run `make test` and `make lint-docker` from Windows PowerShell (`powershell.exe -NoProfile -Command 'make test'`), not from `pwsh`. A Windows PowerShell started indirectly from `pwsh` inherits its `PSModulePath`, so it can't find modules under `Documents\WindowsPowerShell\Modules`, and `Get-FileHash` is missing.
- `make test-powershell` needs PSScriptAnalyzer and Pester for Windows PowerShell: run `powershell-modules/Invoke-Tests.ps1 -InstallDependencies` once.
- golangci-lint must be built with a Go at least as new as `go.mod`'s. If the installed one is older, build the version CI pins: `go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0`, into a separate `GOBIN`.
- `TestWriteApiKeyFile` and `TestRegisterEventSource` run only in an elevated shell, and skip otherwise.
- The user's working copy is in a OneDrive folder that denies everyone the right to delete children. A test that creates a file and then locks down its DACL can't delete the file afterwards there, so such tests must write to `t.TempDir()`.

## The plugin image

The cluster needs an image of the branch's `hyperv-csi-plugin`. The Makefile builds images only on Linux (`make image`). Use a dev tag, and a new one for each rebuild (`0.2.0-dev`, `0.2.0-dev2`, …): the chart's `image.pullPolicy` is `IfNotPresent`, so a node that already has a tag never pulls it again. Never push over a released tag.

- **On Linux:** build it with `make image`, which tags `fireflycons/hyperv-csi-plugin:$(VERSION)` (0.2.0 from `VERSION.txt`), then retag it with the dev tag before pushing.
- **On Windows with Docker:** start Docker Desktop, cross-compile with `$env:GOOS='linux'; $env:CGO_ENABLED='0'; go build -o hyperv-csi-plugin ./cmd/csi`, then `docker build -t <repo>:<dev-tag> --build-arg EXECUTABLE=hyperv-csi-plugin -f docker/Dockerfile .` and push it to a registry the nodes can pull from.

Whatever you choose, set `image.tag` (and `image.repository` if needed) when installing the chart. The chart's own default tag, `appVersion` in `chart/Chart.yaml`, is correct only in release builds, which stamp it.

## Installing

### The service (on the Hyper-V host, as Administrator)

```powershell
.\khypervprovider.exe remove          # if an earlier version is installed
.\khypervprovider.exe install --ssl   # or no --ssl for HTTP; --directory to choose the PV store
```

- Put the exe in a permanent folder, such as `C:\Program Files\khypervprovider`, and run it from there. With `--ssl`, the installer writes the generated certificates and keys next to the exe, and the service reads them from there. It reuses certificates that already exist, so delete them to get new ones.
- The installer prints the API key and the service URL, and writes the key to `%ProgramData%\khypervprovider\apikey`. `remove` deletes the key file, so a reinstall means a new key, and the chart must be upgraded with it.
- The chart needs the generated `ca.crt` as `controller.caCert`.
- The service listens on port 8080 by default. The installer doesn't open a firewall port, so if Windows Firewall is on, allow inbound TCP 8080.
- To install from a workstation, PowerShell remoting works: `Invoke-Command -ComputerName <host> -Credential $cred { … }` as an administrator is elevated, and `Copy-Item -ToSession` / `-FromSession` move the exe and `ca.crt`. Copy the exe from outside OneDrive; otherwise `Copy-Item` reports an error setting OneDrive's file attributes, although the copy itself succeeds.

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

On Windows, give `--set-file` a path with forward slashes: Helm reads backslashes as escapes.

The chart creates the StorageClasses `hv-block-storage`, `hv-block-storage-retain`, `hv-block-storage-xfs` and `hv-block-storage-xfs-retain`. It marks `hv-block-storage` as the cluster's default.

## Tests

Run these in order. Record any failure with the service's event log (Windows Event Viewer, Application log, source `khypervprovider`) and the controller and node pod logs. Before the 2026-12-06 fix, the service wrote nothing to the event log.

In PowerShell 7, pass JSON to `kubectl` as written, without escaping the quotes: `kubectl patch pvc <name> --type merge -p '{"spec":{"resources":{"requests":{"storage":"2Gi"}}}}'`.

1. **Service install and key storage.**
   - `sc.exe qc khypervprovider` must not show `--api-key` on the command line.
   - `icacls` on `$env:ProgramData\khypervprovider\apikey`, and with `--ssl` on the generated `ca.key` and `server.key`, must show access for SYSTEM and Administrators only.
   - The Application event log has entries from `khypervprovider`, starting with "starting khypervprovider service".
2. **API security.** With `$url` and `$key` from the installer. For a self-signed certificate, add `--cacert ca.crt`; Windows `curl.exe` (Schannel) also needs `--ssl-no-revoke`, because the generated certificate names no revocation endpoint.
   - `curl.exe "$url/volumes"` without the key, or with a wrong one → 403.
   - `curl.exe -H "X-Api-Key: $key" "$url/volumes"` → JSON with a `volumes` key.
   - Injection must be refused with 400 and have no effect. A server core host has no Calculator, so use a command that leaves a marker: `curl.exe -X POST -H "X-Api-Key: $key" "$url/volume/%24(New-Item%20D:%5Cpvstore%5Cpwned)/size/1"`, then check that the file doesn't exist. Also try a quote and a backtick in a volume name, and a non-UUID volume or node ID.
   - `$url/healthz` and the Swagger UI (`$url/`) work without a key.
   - An out-of-range `nexttoken` on `/volumes` returns HTTP 500 with gRPC code 10 (`ABORTED`) in the body. That is intended: the client uses the code in the body.
3. **Provision and mount.**
   - Create a PVC on `hv-block-storage-xfs`, and a pod that mounts it.
   - In the pod, `df -T` must show xfs on `/dev/disk/by-id/scsi-3<wwn>`.
   - A VHDX named `<pv name>;<DiskIdentifier>.vhdx` must appear in the PV store, attached to the pod's node VM.
   - `$url/volumes` lists it, with `Host` set to that VM's ID.
4. **Expand, then clean up.**
   - Increase the PVC's size. The VHDX grows at once, and the filesystem in the running pod grows within about a minute (kubelet's sync interval).
   - Delete the pod, then the PVC. The VolumeAttachment must go, and so must the VHDX (with a non-retain class). If the PVC is deleted straight after the pod, the provisioner logs "still attached to node" and retries until the detach is done, which can take a minute.
   - With a retain class, the PV is left `Released` and the VHDX is kept, detached.
5. **A node VM or disk disappears while a volume is attached.** Unpublishing a volume from a missing VM or disk must succeed, so that the VolumeAttachment is cleaned up rather than stuck. Deleting a node VM is destructive, so test it through the REST API, with a volume attached to one node:
   - `DELETE $url/attachment/<random UUID>/volume/<volume ID>` → 204.
   - `PUT $url/attachment/<another node's VM ID>/volume/<volume ID>` → 412 `FAILED_PRECONDITION`, "Disk is attached to another VM".
   - `DELETE` from a node that doesn't hold the volume → 204, and the volume stays attached to its own node.
   - For a missing disk, a VolumeAttachment left over from an earlier install, whose disk no longer exists, is detached when the driver starts.
6. **Service restart and outage.**
   - `Restart-Service khypervprovider` is too quick for the controller's readiness probe to notice.
   - Stop the service for over 90 seconds. The controller's readiness goes false after about 80 seconds (3 failures, 30 seconds apart), and the pod is not restarted. Start the service: readiness recovers within about 30 seconds, and a new PVC provisions.
7. **Optional: CSI spec compliance.** Run `csi-sanity` against the controller's socket.
