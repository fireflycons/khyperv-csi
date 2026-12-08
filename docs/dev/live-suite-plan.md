# Plan: a Ginkgo suite for the live tests

This plan automates the live tests in [live-testing.md](live-testing.md) as a Ginkgo suite. The suite runs from a Windows workstation against an installed service and chart. The suite is built in `test/live`; run it with `make test-live`.

## Goal and scope

- One command runs tests 1 to 9 of live-testing.md and reports each check as a spec.
- **Inputs:**
  - a kubeconfig, defaulting to the usual loading rules (`$KUBECONFIG`, then `~/.kube/config`);
  - a clixml credential for the Hyper-V host.
- The suite finds everything else for itself: the service URL, API key and CA from the cluster, and the host name from the nodes' topology label.
- **Not in scope:**
  - Installing the service or the chart. The suite checks that both are present and fails fast if not.
  - Running in CI, which has no Hyper-V.
  - The test 6 check of a VolumeAttachment left over from an earlier install. It needs a reinstall, so it stays manual.

## Constraints

- **Windows only.** `Export-Clixml` protects the password with DPAPI, so only the same user on the same machine can read it. The suite gets its host access from Windows PowerShell, which loads the credential and opens a PSSession.
- **csi-sanity runs inside the controller pod,** as an ephemeral container. From any other pod, connecting to the controller's socket times out (see test 9 in live-testing.md). So csi-sanity's Node tests can't run; tests 4 and 5 cover the Node service through kubelet.
- **Serial and ordered.** The tests share one host and one driver, and several stop the service. No parallel runs, and no randomized order.

## Layout

- `test/live/`, in this module. Each file has `//go:build windows && live`, so `make test`, lint and the release builds never compile it.
- It reuses `internal/hyperv` (the REST client, which has no build tag) and `internal/windows/powershell` (the long-lived shell) through ordinary imports.
- `go mod tidy` adds `k8s.io/client-go` at the version that matches `apimachinery v0.37.3`. Ginkgo and Gomega move from indirect to direct.
- Run with `go test -tags live -timeout 2h ./test/live -args --cred <path> …`, or with `make test-live`.

| File | Holds |
|---|---|
| `suite_test.go` | Flags, `TestLive`, `BeforeSuite` discovery and `AfterSuite` sweep |
| `host_test.go` | The host session: run a script block on the host, return JSON |
| `kube_test.go` | client-go helpers: PVCs, pods, waits, pod exec, events |
| `rest_test.go` | The REST client, plus raw HTTP for the security checks |
| `install_test.go`, `api_test.go`, … | One file per test in live-testing.md |
| `sanity_test.go` | csi-sanity in an ephemeral container |

## Inputs

| Flag | Default | Use |
|---|---|---|
| `--kubeconfig` | client-go loading rules | Cluster |
| `--cred` | required | Path to the clixml credential |
| `--host` | the nodes' `hyperv.csi.fireflycons.io/host` label | Hyper-V host for remoting |
| `--release`, `--namespace` | `hyperv`, `hyperv-csi-plugin` | The chart release |
| `--fixed-size` | `20Gi` | Large enough that the fixed disk takes long enough to check `/volumes` meanwhile |
| `--snapshot-fill` | `3Gi` | Data written before snapshots, so each copy takes about a minute |
| `--keep` | false | Leave a failed spec's resources for inspection |

By default every spec runs. A label filter narrows a run, for example `--ginkgo.label-filter='!Disruptive'` for a quick pass that never stops the service.

## Discovery (BeforeSuite)

1. Build the kube client and list nodes. Each node must have the host label, and every node must have the same value.
2. Read the controller StatefulSet from the release's namespace:
   - the service URL from the plugin container's `URL` env;
   - the API key from the Secret named in its `API_KEY` `secretKeyRef`;
   - the CA from the Secret behind the `ca-cert` volume.

   That avoids hard-coding chart names. The controller pod must be ready.
3. Start one `powershell.exe` runner (`internal/windows/powershell`).
   - Set `$cred = Import-Clixml` and `$s = New-PSSession` once.
   - Every host call is then `Invoke-Command -Session $s { … } | ConvertTo-Json -Compress`, which saves the 1–2 s each new session costs.
   - Pass values through `$using:` variables set from Go, never by pasting them into script text.
4. Read the service's install details on the host:
   - the image path from `Win32_Service`;
   - the PV store from the service's `--directory` argument.
5. Create the namespace `hvlive-<random>` for this run.

`AfterSuite`:
- deletes the namespace and waits for its PVs to go;
- deletes, through REST, any volume left whose name belongs to this run or starts with `sanity-`;
- removes the PSSession.

With `--keep` it leaves everything and prints what remains.

## Specs

Each container is `Ordered`. Each spec deletes its resources with `DeferCleanup`, which waits for the VHDX to go. Timings are from the 2026-12-08 run.

### Test 1: service install — label `Install`
- `sc.exe qc khypervprovider` has no `--api-key`.
- `Get-Acl` on the key file, and on `ca.key` and `server.key` if they exist: only SYSTEM and Administrators have access.
- `Get-WinEvent` finds "starting khypervprovider service" from source `khypervprovider`.

### Test 2: API security — label `API`
These use raw `net/http` with the discovered CA. The REST client would hide status codes.
- `/volumes` returns 403 with no key or a wrong key, and 200 with the key, with a `volumes` field.
- Injection is refused with 400. Afterwards, `Test-Path` on the host finds no marker file. Also refused with 400:
  - a quote or a backtick in a volume name;
  - a node or volume ID that isn't a UUID;
  - a bad `vhdType`.
- `/healthz` and `/` answer without a key.
- An out-of-range `nexttoken` returns 500 with gRPC code 10 in the body.

### Test 3: topology and capacity — label `Topology`
- Every CSINode lists the topology key.
- There is one CSIStorageCapacity per StorageClass. Its capacity matches `GET /capacity`, and `maximumVolumeSize` is no larger.
- A PVC larger than the free space, with a pod, stays `Pending` with the "did not have enough free storage" event. The controller log shows no CreateVolume for it.

### Test 4: provision and mount — label `Provision`
- **xfs:** a PVC on `hv-block-storage-xfs` stays `Pending` until its pod is scheduled.
  - The PV's `nodeAffinity` names the host.
  - Exec `df -T` in the pod shows `xfs` on `/dev/disk/by-id/scsi-3…`.
  - `GET /volumes` lists the VHDX with `Host` equal to the pod's node VM ID.
  - On the host, the VHDX named `<pv>;<DiskIdentifier>.vhdx` is attached to that VM.
- **Read-only:**
  - A pod with `readOnly: true` can't write to the volume.
  - Exec in that node's plugin pod finds the driver's mount `ro` in `/proc/mounts`.
- **Fixed**, label `Fixed`, about 45 s:
  - Create a StorageClass with `vhdType: fixed` and a PVC of `--fixed-size`.
  - While it's `Pending`, `GET /volumes` answers in under 3 s.
  - When it's bound, `Get-VHD` shows `VhdType` Fixed.
  - Patching its size fails with `FailedPrecondition` in the resizer's event.

### Test 5: expand and clean up — label `Expand`, about 2 min
- Expand a mounted PVC by 1Gi. The VHDX grows at once, and `df` in the pod shows the new size within 2 minutes.
- Delete the pod and the PVC. The VolumeAttachment goes, and so does the VHDX.
- **Retain:** the PV is left `Released` and the VHDX kept, detached. Cleanup deletes the PV and the volume through REST.

### Test 6: missing VM or disk — label `Missing`
These are REST calls on a volume attached to one node.
- `DELETE` from a random VM ID returns 204.
- `PUT` to the other node returns 412 `FAILED_PRECONDITION`.
- `DELETE` from the other node returns 204, and the volume stays attached to its own node.

### Test 7: restart and outage — labels `Disruptive`, `Slow`, about 3 min
- `Restart-Service` leaves the controller ready throughout. Poll readiness every 2 s.
- Stop the service for 100 s:
  - the controller's `Ready` condition goes false within 90 s;
  - its restart count doesn't change.
- Start it again:
  - readiness recovers within 40 s;
  - a new PVC with a pod is provisioned.
- `DeferCleanup` always starts the service again, even after a failure.

### Test 8: snapshots, restore and clone — labels `Snapshot`, `Disruptive`, `Slow`, about 15 min
`BeforeAll` skips the container unless:
- the `hv-snapshot` VolumeSnapshotClass exists;
- `vssadmin` works on the host (it needs Windows Server).

Snapshot objects go through the dynamic client, so no external-snapshotter client dependency is needed.

**Setup:** a writer pod fills `--snapshot-fill`, then loops appending to `/data/log`.

**Specs:**
- **Snapshot:**
  - becomes `readyToUse`;
  - its file appears in `snapshots\`;
  - `.copying` ends up empty;
  - `GET /snapshots` names the source volume.
- **Copy runs in the background:** while the copy runs, `GET /volumes` answers in under 3 s.
- **Restore** into a bigger PVC:
  - the new disk has a DiskIdentifier of its own;
  - `df` in the pod shows the bigger size;
  - `md5sum` of the synced files matches the source.
- **Smaller restore:** a restore smaller than the source gets a `ProvisioningFailed` event.
- **Clone:**
  1. Read the last line of `/data/log`, then `sync` (`l=$(tail -1 /data/log); sync; echo "$l"`).
  2. Clone the PVC.
  3. The clone's log contains that line.
- **Restart mid-copy:**
  1. Wait for a file in `.copying`.
  2. Run `Restart-Service`.
  3. The snapshot becomes ready, and its `snapshotHandle` is unchanged.
- **Kill mid-copy:**
  1. Wait for `.copying`.
  2. `Stop-Process -Force` the service, then start it.
  3. The event log reports the removal of the shadow copies, and `vssadmin list shadows` shows none.
- **Kill during a restore, then delete its PVC:**
  1. Kill the service during the restore's copy.
  2. Delete the PVC while the service is down, then start it.
  3. The event log reports "removed copies left incomplete", and in the end nothing is left in the PV store.

Waiting for a file in `.copying`, not for a fixed time, keeps the kill specs reliable across disk speeds.

### Test 9: csi-sanity — label `Sanity`, about 6 min
1. Build csi-sanity in `BeforeAll`, into a temp folder: `CGO_ENABLED=0 GOOS=linux go build github.com/kubernetes-csi/csi-test/v5/cmd/csi-sanity`, at the version in `go.mod`.
2. Add an ephemeral container through the pod's `ephemeralcontainers` subresource:
   - busybox;
   - UID 65534;
   - restricted;
   - `socket-dir` mounted at `/csi-ctrl`.
   This is the same as the `kubectl debug` command in live-testing.md.
3. Copy the binary into it by exec with `cat > /tmp/csi-sanity` from stdin, so the suite needs no tar.
4. Exec csi-sanity with `--ginkgo.skip="Node Service" --ginkgo.junit-report=/tmp/junit.xml`, then read the JUnit file back.
5. Expect the failures to be exactly these two: CreateVolume from an existing source snapshot, and from an existing source volume. Report each other failure as a spec failure with its message.
6. Cleanup deletes the `sanity-controller-vol-from-vol-*` volume through REST.

## Tooling and docs

- **Make:** add a `test-live` target (Windows) that passes `CRED`, `KUBECONFIG` and `LABELS` through. With no `LABELS`, it runs every spec.
- **CI:** add `GOOS=windows go vet -tags live ./test/live/...` to the lint job. The suite never runs in CI, but it must still compile.
- **live-testing.md:** the Tests section says to run the suite first, with the manual steps kept as the reference for what each spec checks. Point CLAUDE.md's Commands list at `make test-live`.
- Keep host names, credential paths and keys out of the committed code and docs: they come from flags and discovery.

## Steps

Run each step against the live cluster before starting the next.

1. **Skeleton:** flags, discovery, the host session, cleanup sweep, and tests 1 and 2.
   - Verify: a full run passes.
   - Verify: a run with a wrong `--cred` fails in `BeforeSuite` with a clear message.
2. **Tests 3, 4 and 5**, including read-only, fixed and retain.
   - Verify: they pass, and the PV store and namespace are empty afterwards.
3. **Tests 6 and 7.**
   - Verify: they pass, and the service is running at the end even when a spec is forced to fail.
4. **Test 8.**
   - Verify: two runs in a row both pass, and `vssadmin list shadows` shows nothing afterwards.
5. **Test 9.**
   - Verify: 50 passed and 2 expected failures, reported as one passing spec.
6. **Tooling and docs.**
   - Verify: `make test-live` works, and CI vets the package.

## Decisions

Made by the user on 2026-12-08:

1. **Same module:** the suite lives in this module behind the `live` build tag. It is not a nested module.
2. **Everything runs by default:** a plain `make test-live` runs all specs, including the disruptive tests 7 and 8 (about 30 minutes in all). `LABELS` narrows a run.
3. **Windows only:** no Linux credential input and no Go WinRM client.
