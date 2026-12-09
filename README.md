# Container Storage Interface for Hyper-V

[![CI](https://github.com/fireflycons/khyperv-csi/actions/workflows/push.yml/badge.svg?branch=master)](https://github.com/fireflycons/khyperv-csi/actions/workflows/push.yml)
[![Release](https://img.shields.io/github/v/release/fireflycons/khyperv-csi)](https://github.com/fireflycons/khyperv-csi/releases/latest)
[![Go](https://img.shields.io/github/go-mod/go-version/fireflycons/khyperv-csi)](go.mod)
[![Docker image](https://img.shields.io/docker/v/fireflycons/hyperv-csi-plugin?sort=semver&label=image)](https://hub.docker.com/r/fireflycons/hyperv-csi-plugin)
[![Docker pulls](https://img.shields.io/docker/pulls/fireflycons/hyperv-csi-plugin)](https://hub.docker.com/r/fireflycons/hyperv-csi-plugin)
[![License](https://img.shields.io/github/license/fireflycons/khyperv-csi)](LICENSE)

This provides a CSI for mounting Hyper-V virtual hard disks as persistent volumes for Kubernetes clusters running on a single Hyper-V server. This includes the Hyper-V service running on your workstation/laptop if you have it. You do not require a dedicated Windows Server.

It comprises of the following components

* A Windows service that is installed on the Hyper-V server. This provides a REST interface to the disk subsystem that is utilised by the in-cluster provider workload. This is comprised of a Go wrapper round a PowerShell module that does the interaction with the disk subsystem.
* An in-cluster CSI provisioner which calls the REST service to provision and mount VHD disks.

This code is based on the [Digital Ocean](https://github.com/digitalocean/csi-digitalocean) plugin to provide the skeleton for the controller and node drivers.

## Plugin Capabilities

The following capabilities of the [CSI Specification](https://github.com/container-storage-interface/spec/blob/master/spec.md) are supported.

### Plugin

* `CONTROLLER_SERVICE`
* `VOLUME_ACCESSIBILITY_CONSTRAINTS` - one topology segment per Hyper-V host, with the key `hyperv.csi.fireflycons.io/host`. All the VMs and disks are on one host, so every volume is accessible from every node. The segment lets Kubernetes track the host's free space.

### Controller

* `CREATE_DELETE_VOLUME`
* `PUBLISH_UNPUBLISH_VOLUME`
* `LIST_VOLUMES`
* `EXPAND_VOLUME` - with `VolumeExpansion.ONLINE`, except for [fixed disks](#fixed-disks), which can't be expanded
* `LIST_VOLUMES_PUBLISHED_NODES`
* `GET_CAPACITY` - with storage capacity tracking on Kubernetes 1.24 or later. The scheduler doesn't place a pod on a node whose host lacks the space for its new volumes.
* `CREATE_DELETE_SNAPSHOT` and `LIST_SNAPSHOTS` - see [Snapshots, Restore and Clone](#snapshots-restore-and-clone)
* `CLONE_VOLUME`

### Node

* `STAGE_UNSTAGE_VOLUME`
* `EXPAND_VOLUME` - with `VolumeExpansion.ONLINE`
* `GET_VOLUME_STATS`

### Access modes

* `ReadWriteOnce` and `ReadWriteOncePod`. A volume is a VHDX attached to one VM, so only pods on one node can use it at a time.
* `ReadOnlyMany` and `ReadWriteMany` are not supported.
* A pod can mount a volume read-only, with `readOnly: true` on its `persistentVolumeClaim` volume. Hyper-V can't attach a VHDX read-only, so the disk is still attached to the VM read-write, and only the mount is read-only: root on the node could still write to the device.
* `spec.csi.readOnly: true` on a PV has no effect: Kubernetes (tested on 1.35) doesn't pass it to the driver, and the volume is mounted read-write.

## Security

* This should not be considered a production ready solution. It is intended for use by dev/test clusters running on a single Hyper-V server.
* The REST API may be served over HTTP, or HTTPS with either a self-signed or a provided certificate. If you choose self-signed, the service installer will generate this for you.
* The REST API is secured by a simple UUID API key, which is generated and displayed on the console when you install the Windows service, and should be passed to the Helm chart that installs the cluster components.
* The installer stores the API key in `%ProgramData%\khypervprovider\apikey`, which only SYSTEM and Administrators can read. It is not put on the service's command line, where any local user could see it.

## Requirements

* A Windows machine running Hyper-V server on which you have a cluster running on Linux VMs
* Kubernetes 1.20 or later, which is the oldest version the bundled CSI sidecars support. The chart is validated against 1.20, 1.35 and 1.37. Storage capacity tracking needs 1.24 or later; the chart turns it off on older clusters.
* The Linux VMs must have at least one virtual SCSI adapter attached. This is where the PVs will be mounted.
* The Linux VMs must support the Hyper-V Data Exchange (KVP) service. If you've used AWS, this provides the same sort of information as the AWS metadata service `169.254.169.254`. You can verify this by checking the following at each node VM's terminal:
    * Directory `/var/lib/hyperv` exists.
    * This directory contains one or more files with names `.kvp_pool_X` where `X` is a number.

    Most modern distros support this out of the box and is provided by Linux Integration Services for Hyper-V (LIS). See [here](https://learn.microsoft.com/en-gb/windows-server/virtualization/hyper-v/Supported-Linux-and-FreeBSD-virtual-machines-for-Hyper-V-on-Windows).

    If your worker nodes do not have this, then you have the following options:

    * Rebuild the cluster completely on compatible VMs.
    * Deploy new nodes that do support the KVP service, migrate your workloads there and delete the old nodes.
    * See if it is possible to install the missing services for your kernel version and distro. Your favourite AI LLM can probably help with this.
* For snapshots, restore and clone:
    * The cluster needs the snapshot CRDs and the snapshot-controller from [external-snapshotter](https://github.com/kubernetes-csi/external-snapshotter), which this chart doesn't install. See [Snapshots, Restore and Clone](#snapshots-restore-and-clone).
    * Snapshots and clones need the service to run on Windows Server, because they copy the disk from a VSS shadow copy, which client Windows can't create on request. Restoring a snapshot needs no shadow copy.
* For XFS volumes, the node kernel must be 5.15 or later. The driver formats XFS with the xfsprogs `lts_5.15` profile, so newer kernels can mount the volumes too.

## Installation

Installation artifacts are as follows
* Windows Service binary and Helm chart - Download from this repository's [releases](https://github.com/fireflycons/khyperv-csi/releases) page.
* Image for cluster - On [Dockerhub](https://hub.docker.com/r/fireflycons/hyperv-csi-plugin).

### 1. Install the REST Service

1. Extract `khypervprovider.exe` to a directory on your Hyper-V server
1. If you are going to use provided certificates, copy the certificate and key to the same directory.
1. Open a Windows PowerShell prompt in the directory where you copied the above files.
1. Run `.\khypervprovider install -h` to see available installation options.
1. Choose an installation method
    1. No SSL
        1. Execute `.\khypervprovider install`, optionally providing a port number if you don't want the default. API will be served over unsecured HTTP.
    1. Self signed certificates
        1. Execute `.\khypervprovider install --ssl`, optionally providing a port number if you don't want the default.
        1. The installer generates a CA and a server certificate, with names you can set with `--ca-name` and `--cert-name`. It writes them and their keys to the directory containing `khypervprovider.exe`, which the service reads them from, so keep the files there. The keys are readable only by SYSTEM and Administrators. The cluster needs `ca.crt`.
    1. Provided certificate
        1. Execute `.\khypervprovider install --cert <path> --key <path>`, specifying the paths to the server cert and key files and optionally providing a port number if you don't want the default.

Unless you have specified a directory in which to store VHD files with `--directory`, when the service first starts, it will examine all local disks and pick the one with the most free space on which to store persistent volume disks. It will create a directory `Kubernetes Persistent Volumes` at the root of this disk. Volume provisioning will fail when the free space on the disk where the volume store has been created drops below 5GB. If specifying your own directory, it is advisable to pick one that is not the same directory being used by Hyper-V to store other VHDs, such as those created when you provisioned your cluster.

The service writes to the Windows Application event log, under source `khypervprovider`. At the default `--log-level` of 4 (info), it logs changes, such as volumes created, attached or deleted, and errors. Install with `--log-level 5` (debug) to log every API call as well. To change the level of an installed service without reinstalling it, which would make a new API key, change its command line and restart it, in PowerShell as Administrator:

```powershell
$svc = Get-CimInstance Win32_Service -Filter "Name='khypervprovider'"
$path = ($svc.PathName -replace ' --log-level \d+', '') + ' --log-level 5'   # leave off the last part to go back to the default
$svc | Invoke-CimMethod -MethodName Change -Arguments @{ PathName = $path }
Restart-Service khypervprovider
```

When the installation completes it will print the API key and the URL of the REST endpoint both of which will be required when installing the in-cluster provisioner.

The installer does not open a firewall port. If Windows Firewall is enabled on the Hyper-V server, allow inbound TCP on the service's port (8080 unless you chose another) from your cluster nodes, for example `New-NetFirewallRule -DisplayName khypervprovider -Direction Inbound -Protocol TCP -LocalPort 8080 -RemoteAddress <node subnet> -Action Allow`.

The API key is stored in `%ProgramData%\khypervprovider\apikey`, readable only by SYSTEM and Administrators. If you lose the key, an administrator can read it from there. `khypervprovider remove` deletes the file.

Services installed by earlier versions have the key on the service command line (`--api-key`), where any local user can read it with `sc qc khypervprovider`. They keep working, as the service still accepts `--api-key`. To move the key into the protected file, run `khypervprovider remove`, then `install` again. This generates a new key, so update the `controller.apiKey` value of the Helm release to match.

You can verify the operation of the service by browsing its Swagger UI. Take the endpoint URL printed by the installation and paste to your browser.

See also [full command line documentation](./docs/khypervprovider.exe/).

### 2. Install the CSI Driver Plugin

1. On a machine that has Helm and kubectl present, download and untar the helm chart.
1. Ensure you have the relevant outputs from the REST service installation. They are used for the chart install as follows:
    | Value                    | Required    | Description                                                        |
    |--------------------------|-------------|--------------------------------------------------------------------|
    | `.controller.apiKey`     | Yes         | API key to access Windows Service (generated by service installer) |
    | `.controller.serviceUrl` | Yes         | URL to access Windows Service (generated by service installer)     |
    | `.controller.caCert`     | Conditional | Path to CA cert in PEM format. Required if self-signed cert was created by service installer or the server certificate was issued by a CA not known to the worker nodes.      |
    | `.image.repository`      | No          | Default `fireflycons/hyperv-csi-plugin`                            |
    | `.image.tag`             | No          | Default `.Chart.appVersion`                                        |
    | `.controller.resources`, `.node.resources`, `.sidecars.resources` | No | Requests and memory limits for the plugin and sidecar containers. No CPU limits are set |
    | `.controller.supportsSnapshot` | No | Default `true`. Install the snapshotter sidecar and the VolumeSnapshotClass `hv-snapshot`, if the cluster has the snapshot CRDs |
    | `.defaultStorageClass` | No | Default `true`. Make `hv-block-storage` the cluster's default StorageClass. Set `false` if the cluster already has a default |

The controller pod runs as an unprivileged user (65534) with a read-only root filesystem, and all its containers drop every capability. The node plugin container is privileged, as CSI node plugins must be: it formats block devices under `/dev` and mounts them into pod volumes on the host. The node-driver-registrar runs as root without capabilities, because it creates its socket in the kubelet's root-owned plugin registry.

See also [full command line documentation](./docs/hyperv-csi-plugin/).

The chart's StorageClasses use `volumeBindingMode: WaitForFirstConsumer`, so the scheduler can check free space before a volume is created. A new PVC stays `Pending` until a pod that uses it is scheduled.

### Upgrading from 0.2 or earlier

Earlier charts created the StorageClasses with `Immediate` binding, and Kubernetes doesn't allow a StorageClass's binding mode to be changed. Delete them before upgrading, or `helm upgrade` fails:

```sh
kubectl delete storageclass hv-block-storage hv-block-storage-retain hv-block-storage-xfs hv-block-storage-xfs-retain
```

Deleting a StorageClass doesn't affect the PVCs and PVs that were created from it.

## StorageClass Parameters

The chart's StorageClasses create dynamic VHDX disks with Hyper-V's defaults. To create disks with other properties, make a StorageClass with any of these parameters:

| Parameter            | Values                                  | Hyper-V default |
|----------------------|-----------------------------------------|-----------------|
| `vhdType`            | `dynamic` or `fixed`                    | `dynamic`       |
| `blockSize`          | A power of two from `1Mi` to `256Mi`    | `32Mi`          |
| `logicalSectorSize`  | `512` or `4096`                         | `512`           |
| `physicalSectorSize` | `512` or `4096`                         | `4096`          |

* Sizes are in bytes, optionally with a `Ki` or `Mi` suffix.
* `logicalSectorSize` cannot be larger than `physicalSectorSize`.
* An unknown parameter, or a value out of range, leaves the PVC Pending with an `InvalidArgument` event.
* `blockSize` applies only to dynamic disks.

### Fixed disks

A fixed VHDX takes its full size on the host from the start. On NTFS, Hyper-V writes zeros over the whole file when it creates one, at about 2 seconds a GB. The service does that in the background, so that other volumes aren't held up: the PVC stays `Pending`, and the provisioner logs `Aborted` and retries, until the disk is ready.

A fixed volume can't be expanded, because Hyper-V would write zeros over the new space in the same way. Set `allowVolumeExpansion: false` on a fixed StorageClass; otherwise a resize fails with `FailedPrecondition`.

```yaml
kind: StorageClass
apiVersion: storage.k8s.io/v1
metadata:
  name: hv-block-storage-fixed
provisioner: hyperv.csi.fireflycons.io
parameters:
  vhdType: fixed
allowVolumeExpansion: false
volumeBindingMode: WaitForFirstConsumer
```

```yaml
kind: StorageClass
apiVersion: storage.k8s.io/v1
metadata:
  name: hv-block-storage-4k
provisioner: hyperv.csi.fireflycons.io
parameters:
  logicalSectorSize: "4096"
  blockSize: 1Mi
allowVolumeExpansion: true
```

## Snapshots, Restore and Clone

A snapshot is a copy of a volume's VHDX, stored in the `snapshots` folder of the PV store. A new volume can be restored from a snapshot, or cloned from an existing PVC.

### Setting up

The cluster needs the snapshot CRDs and the snapshot-controller. Install them from the external-snapshotter release that matches the chart's snapshotter sidecar (`csiVersions.snapshotter`, v8.2.0 by default):

```sh
kubectl kustomize https://github.com/kubernetes-csi/external-snapshotter/client/config/crd?ref=v8.2.0 | kubectl apply -f -
kubectl -n kube-system kustomize https://github.com/kubernetes-csi/external-snapshotter/deploy/kubernetes/snapshot-controller?ref=v8.2.0 | kubectl apply -f -
```

The chart adds the snapshotter sidecar and the VolumeSnapshotClass `hv-snapshot` only if the cluster has the CRDs when you install it. If you install the CRDs later, run `helm upgrade` again.

### Taking a snapshot

```yaml
apiVersion: snapshot.storage.k8s.io/v1
kind: VolumeSnapshot
metadata:
  name: data-snap
spec:
  volumeSnapshotClassName: hv-snapshot
  source:
    persistentVolumeClaimName: data
```

* Snapshots are **crash-consistent**. The disk is copied from a VSS shadow copy of the host's volume, which captures it at one moment, as if the VM had lost power: data that the VM had not yet written to disk, such as writes an application hasn't synced, is missing. The filesystem in the VM isn't frozen, and applications aren't asked to flush their writes. Stop or quiesce applications such as databases first if you need more than that.
* The copy runs in the background. The VolumeSnapshot reports `readyToUse: false` until it is done, which takes as long as copying the VHDX file on the host.
* The service makes one copy at a time. Other snapshots, restores and clones wait their turn, while all the other volume operations carry on as usual.
* A snapshot takes as much space as its VHDX file, and there must be room for it in the PV store as for a new volume.

### Restoring a snapshot, and cloning a volume

```yaml
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: data-restored
spec:
  storageClassName: hv-block-storage
  accessModes: [ReadWriteOnce]
  resources:
    requests:
      storage: 20Gi
  dataSource:
    apiGroup: snapshot.storage.k8s.io
    kind: VolumeSnapshot
    name: data-snap
```

To clone a volume instead, use `dataSource: {kind: PersistentVolumeClaim, name: data}`. Kubernetes requires the source PVC to be in the same namespace and of the same StorageClass. The source can be in use.

* The new volume is a copy of the source's VHDX file, with a new disk identifier. The PVC stays `Pending` until the copy is done.
* The requested size must be at least the source's size. If it is larger, the disk is grown, and the filesystem is grown when the volume is first mounted.
* A copy keeps the source's block and sector sizes. StorageClass parameters are ignored for a volume with a source.
* A clone is crash-consistent, as a snapshot is.
* Don't delete a VolumeSnapshot while a PVC is being restored from it. Kubernetes keeps the snapshot until the PVC is provisioned, but external-provisioner won't finish provisioning from a snapshot that is being deleted, so the PVC stays `Pending`. If you then delete the PVC, the restored VHDX is left in the PV store, named after the PVC (`pvc-<uid>;<id>.vhdx`), and you must delete it by hand. The snapshot itself goes at snapshot-controller's next resync, which can take 15 minutes.

## License

This project is licensed under the MIT License: see [LICENSE](LICENSE).

The in-cluster driver includes code adapted from DigitalOcean's [csi-digitalocean](https://github.com/digitalocean/csi-digitalocean), which is licensed under the Apache License 2.0. Those files, in [internal/linux/driver](internal/linux/driver), keep their Apache 2.0 license headers and say what was changed. The license text is in [LICENSES/Apache-2.0.txt](LICENSES/Apache-2.0.txt).
