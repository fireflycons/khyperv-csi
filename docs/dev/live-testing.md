# Live testing on the Hyper-V host

How to test the driver end to end on a real Hyper-V server and cluster. A new working session, on Windows or Linux, should start here.

The last full live test passed on 2026-12-08, on Hyper-V Server 2019 with only Windows PowerShell 5.1, with plugin image `0.2.0-dev9` and the service built from the `feat/fixed-vhd` branch (PR #18). All nine tests passed, except that test 6's check of a VolumeAttachment left over from an earlier install was not repeated, and csi-sanity's Node tests can't run (see test 9). The run found and fixed: fixed volumes failing because the service looked up the new disk with an empty PV store path; an idle volume's filesystem not growing after expansion until the node rescanned the disk; and three csi-sanity failures (DeleteVolume refusing a malformed ID, and ControllerPublishVolume reporting an unknown volume before a missing argument). The Ginkgo suite (`make test-live`) then passed in full on the same day: 43 specs in 29 minutes, with csi-sanity at 50 passed and its 2 expected failures. Version 0.2.0 is merged but not yet released: push tag `v0.2.0`, or merge a PR without `NO_RELEASE` in its title.

## Open items

None.

**Decided, don't revisit:** the API key lives in a protected file under ProgramData, with `--api-key` kept as a fallback for existing installs; the readiness probe uses `/health` plus a livenessprobe sidecar; XFS is formatted with the xfsprogs `lts_5.15` profile because the user's nodes run kernel 5.15; no spelling checker (`typos`) in CI.

## How the user likes to work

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
- Only `install` installs the PowerShell module embedded in the exe. To update a service without a new API key, stop it, replace the exe, and install the module from the build's `cmd/khypervprovider/psmodule/khyperv-csi.<ver>.nupkg` with the `install-module.ps1` next to it: `powershell.exe -File install-module.ps1 -Package <path to .nupkg>`. Then start the service. Replacing only the exe leaves the old module, and the service fails on any new module function.
- The service logs each API call only at `--log-level 5` (debug). The default, 4, logs changes and errors only. To change the level without a new API key, change the service's command line with `Win32_Service.Change` (see Installation in the README). `sc.exe config` fails from Windows PowerShell, which strips the quotes inside the path it passes.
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

The chart creates the StorageClasses `hv-block-storage`, `hv-block-storage-retain`, `hv-block-storage-xfs` and `hv-block-storage-xfs-retain`. It marks `hv-block-storage` as the cluster's default, unless `defaultStorageClass` is `false`. They use `WaitForFirstConsumer` binding, so a PVC stays `Pending` until a pod uses it. When upgrading a release from before that change, delete the four StorageClasses first (see Installation in the README).

The chart adds the snapshotter sidecar and the VolumeSnapshotClass `hv-snapshot` only if the cluster serves `snapshot.storage.k8s.io/v1` when the chart is installed. Install the external-snapshotter CRDs and snapshot-controller first (see Snapshots, Restore and Clone in the README), or run `helm upgrade` again after installing them. Check with `kubectl get volumesnapshotclass hv-snapshot`, and that the controller pod has a `csi-snapshotter` container.

## Tests

The Ginkgo suite in `test/live` runs these tests. On Windows, as the user who made the credential, run `make test-live CRED=<path>`, where `<path>` is a credential of an administrator on the Hyper-V host saved with `Export-Clixml`. The suite finds the cluster from the kubeconfig and the service from the chart. A full run takes about 30 minutes; `LABELS='!Disruptive'` skips tests 7 and 8, which stop the service. [live-suite-plan.md](live-suite-plan.md) describes what each spec checks. Use the steps below to investigate a failure, and for test 6's check of a VolumeAttachment left over from an earlier install, which the suite doesn't run.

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
3. **Topology and capacity.**
   - `kubectl get csinode <node> -o yaml` lists `hyperv.csi.fireflycons.io/host` under the driver's `topologyKeys`, and every node has that label, set to the Hyper-V host's name.
   - `kubectl get csistoragecapacities -n hyperv-csi-plugin` shows one object per StorageClass. Its capacity matches `$url/capacity`, and its `maximumVolumeSize` is no larger.
   - A PVC larger than the free space, with a pod that uses it: the pod stays `Pending` with a "did not have enough free storage" event, and the controller log shows no CreateVolume call.
4. **Provision and mount.**
   - Create a PVC on `hv-block-storage-xfs`, and a pod that mounts it. The PVC stays `Pending` until the pod is scheduled.
   - The PV's `nodeAffinity` requires `hyperv.csi.fireflycons.io/host` to be the Hyper-V host.
   - In the pod, `df -T` must show xfs on `/dev/disk/by-id/scsi-3<wwn>`.
   - A VHDX named `<pv name>;<DiskIdentifier>.vhdx` must appear in the PV store, attached to the pod's node VM.
   - `$url/volumes` lists it, with `Host` set to that VM's ID.
   - **Read-only.** Mount the PVC in a pod with `persistentVolumeClaim.readOnly: true`. The pod can't write to it, and on the node, the driver's mount under `/var/lib/kubelet/pods/<pod uid>/volumes/kubernetes.io~csi/<pv name>/mount` is `ro` in `/proc/mounts` (check from the node plugin container: the pod's own mount is `ro` either way, because kubelet makes it so).
   - **Fixed.** Make a StorageClass with `vhdType: fixed` (see StorageClass Parameters in the README), and a PVC of 20Gi on it with a pod. The PVC stays `Pending` for about 40 seconds while the disk is written in `.copyingolumes` (the provisioner logs `Aborted`), and `curl.exe -H "X-Api-Key: $key" "$url/volumes"` returns at once meanwhile. Then `Get-VHD` shows `VhdType Fixed` for the new VHDX. Increasing the PVC's size fails with `FailedPrecondition`.
   - A PV's `spec.csi.readOnly: true` is ignored: on Kubernetes 1.35 with external-attacher v4.8.1, ControllerPublishVolume got `Readonly=false` and NodePublishVolume a writable bind. Only the pod's `readOnly` makes a read-only mount.
5. **Expand, then clean up.**
   - Increase the PVC's size. The VHDX grows at once, and the filesystem in the running pod grows within about a minute (kubelet's sync interval).
   - Delete the pod, then the PVC. The VolumeAttachment must go, and so must the VHDX (with a non-retain class). If the PVC is deleted straight after the pod, the provisioner logs "still attached to node" and retries until the detach is done, which can take a minute.
   - With a retain class, the PV is left `Released` and the VHDX is kept, detached.
6. **A node VM or disk disappears while a volume is attached.** Unpublishing a volume from a missing VM or disk must succeed, so that the VolumeAttachment is cleaned up rather than stuck. Deleting a node VM is destructive, so test it through the REST API, with a volume attached to one node:
   - `DELETE $url/attachment/<random UUID>/volume/<volume ID>` → 204.
   - `PUT $url/attachment/<another node's VM ID>/volume/<volume ID>` → 412 `FAILED_PRECONDITION`, "Disk is attached to another VM".
   - `DELETE` from a node that doesn't hold the volume → 204, and the volume stays attached to its own node.
   - For a missing disk, a VolumeAttachment left over from an earlier install, whose disk no longer exists, is detached when the driver starts.
7. **Service restart and outage.**
   - `Restart-Service khypervprovider` is too quick for the controller's readiness probe to notice.
   - Stop the service for over 90 seconds. The controller's readiness goes false after about 80 seconds (3 failures, 30 seconds apart), and the pod is not restarted. Start the service: readiness recovers within about 30 seconds, and a new PVC provisions for a new pod.
8. **Snapshots, restore and clone.** The host must run Windows Server, which can create VSS shadow copies. Use a volume of a few GB, with a pod writing to it continuously, for example `while true; do date >> /data/log; dd if=/dev/urandom of=/data/fill bs=1M count=100 conv=fsync; done`. Fill it with a few GB first (`dd � conv=fsync`), so that each copy takes a minute or so.
   - Create a VolumeSnapshot of the PVC. It reports `readyToUse: false`, then `true` when the copy is done. `snapshots\<name>;<id>.vhdx` appears in the PV store, and nothing is left in `.copying`. `vssadmin list shadows` shows a shadow copy only while the copy runs.
   - While a multi-GB copy runs, `curl.exe -H "X-Api-Key: $key" "$url/volumes"` returns at once.
   - `$url/snapshots` lists the snapshot, with the source volume's ID as `sourceVolumeId`.
   - Restore the snapshot into a new PVC larger than the source, with a pod that uses it. The PVC stays `Pending` while the copy runs (the provisioner logs ABORTED and retries). The new VHDX has a DiskIdentifier of its own. In the pod, `df` shows the larger size, and the files written with `fsync` match the source's (`md5sum`). A restore smaller than the source is refused by external-provisioner, with a ProvisioningFailed event.
   - Clone the PVC while the writing pod still runs, and mount the clone in another pod. To check the data, before cloning, read the last line of `/data/log` in the writing pod and then run `sync`, in that order (`l=$(tail -1 /data/log); sync; echo "$l"`): the clone has that line. A line read after `sync` may have been written after it. Lines written without a sync can be missing, as after a power cut: that is what crash-consistent means.
   - Restart the service during a snapshot's copy (`Restart-Service khypervprovider`). The service cancels the copy and removes its shadow copy as it stops. The snapshot is then copied again from the start, and becomes ready with the same ID as before: compare the VolumeSnapshotContent's `snapshotHandle` with the file name in `snapshots`.
   - Kill the service during a copy (`Stop-Process -Force` on its process), so that it can't clean up, then start it. The event log reports the removal of the shadow copies left by the earlier run, `vssadmin list shadows` shows none, and the copy starts again.
   - Start a restore, kill the service during its copy, and delete the PVC while the service is down. The provisioner logs `Unavailable` and keeps calling CreateVolume. When the service is back, it removes the partial copy at startup ("removed copies left incomplete by an earlier run"), the copy runs again, and the provisioner deletes the finished volume: nothing is left in the PV store.
   - Delete the VolumeSnapshot: its file goes from `snapshots`. Delete the restored and cloned PVCs: their VHDXs go.
9. **Optional: CSI spec compliance.** Run `csi-sanity` in an ephemeral container in the controller pod: from any other pod, connecting to the controller's socket times out (cause unknown). Build it with `CGO_ENABLED=0 GOOS=linux go build` from `cmd/csi-sanity` of `github.com/kubernetes-csi/csi-test/v5`, at the version in `go.mod`. Write `sanity.json`:

   ```json
   {"securityContext":{"runAsUser":65534,"runAsGroup":65534,"runAsNonRoot":true,"allowPrivilegeEscalation":false,"capabilities":{"drop":["ALL"]}},"volumeMounts":[{"name":"socket-dir","mountPath":"/csi-ctrl"}]}
   ```

   Then:

   ```sh
   kubectl -n hyperv-csi-plugin debug csi-hv-controller-0 --image=busybox:1.36 --container=sanity --profile=restricted --custom=sanity.json -- sleep 7200
   kubectl -n hyperv-csi-plugin cp csi-sanity csi-hv-controller-0:/tmp/csi-sanity -c sanity
   kubectl -n hyperv-csi-plugin exec csi-hv-controller-0 -c sanity -- /tmp/csi-sanity --csi.endpoint=unix:///csi-ctrl/csi.sock --csi.stagingdir=/tmp/stage --csi.mountdir=/tmp/mnt --ginkgo.skip="Node Service"
   ```

   - Expect 2 failures: creating a volume from a snapshot or from another volume returns `ABORTED` while the copy runs, by design. The clone is left in the PV store as `sanity-controller-vol-from-vol-*`, because csi-sanity never got its ID: delete it with `DELETE $url/volume/<DiskIdentifier>`.
   - The Node tests are skipped: they need both sockets from one container. Tests 4 and 5 cover the Node service through kubelet.
   - An ephemeral container can't be removed. It stays listed until the pod is recreated.
