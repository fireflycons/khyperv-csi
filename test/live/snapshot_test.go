//go:build windows && live

package live

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2" //nolint:revive // Ginkgo DSL
	. "github.com/onsi/gomega"    //nolint:revive // Gomega DSL
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

const (
	snapshotClass = "hv-snapshot"

	// A restore or clone is copied before its pod can start.
	copyTimeout = 10 * time.Minute
)

var (
	vsGVR      = schema.GroupVersionResource{Group: "snapshot.storage.k8s.io", Version: "v1", Resource: "volumesnapshots"}
	vscGVR     = schema.GroupVersionResource{Group: "snapshot.storage.k8s.io", Version: "v1", Resource: "volumesnapshotcontents"}
	vsClassGVR = schema.GroupVersionResource{Group: "snapshot.storage.k8s.io", Version: "v1", Resource: "volumesnapshotclasses"}

	apiGroupSnapshot = "snapshot.storage.k8s.io"
)

// createSnapshot makes a VolumeSnapshot of a PVC, deleted after the spec or
// container.
func createSnapshot(ctx context.Context, name, pvcName string) {
	vs := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "snapshot.storage.k8s.io/v1",
		"kind":       "VolumeSnapshot",
		"metadata":   map[string]any{"name": name, "namespace": env.ns},
		"spec": map[string]any{
			"volumeSnapshotClassName": snapshotClass,
			"source":                  map[string]any{"persistentVolumeClaimName": pvcName},
		},
	}}

	_, err := env.dyn.Resource(vsGVR).Namespace(env.ns).Create(ctx, vs, metav1.CreateOptions{})
	Expect(err).NotTo(HaveOccurred())

	DeferCleanup(deleteSnapshot, name, NodeTimeout(deleteTimeout))
}

// deleteSnapshot deletes a VolumeSnapshot and waits until it has gone.
func deleteSnapshot(ctx SpecContext, name string) {
	if *flagKeep && CurrentSpecReport().Failed() {
		return
	}

	err := env.dyn.Resource(vsGVR).Namespace(env.ns).Delete(ctx, name, metav1.DeleteOptions{})
	if apierrors.IsNotFound(err) {
		return
	}
	Expect(err).NotTo(HaveOccurred())

	Eventually(func() bool {
		_, err := env.dyn.Resource(vsGVR).Namespace(env.ns).Get(ctx, name, metav1.GetOptions{})
		return apierrors.IsNotFound(err)
	}).WithContext(ctx).WithTimeout(deleteTimeout).WithPolling(2*time.Second).Should(BeTrue(), "VolumeSnapshot %s is still there", name)
}

// snapshotState returns whether a VolumeSnapshot is ready and the handle of
// its content, once the snapshotter has one.
func snapshotState(ctx context.Context, name string) (ready bool, handle string) {
	vs, err := env.dyn.Resource(vsGVR).Namespace(env.ns).Get(ctx, name, metav1.GetOptions{})
	Expect(err).NotTo(HaveOccurred())

	ready, _, _ = unstructured.NestedBool(vs.Object, "status", "readyToUse")
	content, _, _ := unstructured.NestedString(vs.Object, "status", "boundVolumeSnapshotContentName")
	if content == "" {
		return ready, ""
	}

	vsc, err := env.dyn.Resource(vscGVR).Get(ctx, content, metav1.GetOptions{})
	Expect(err).NotTo(HaveOccurred())
	handle, _, _ = unstructured.NestedString(vsc.Object, "status", "snapshotHandle")
	return ready, handle
}

// waitSnapshotReady waits until a VolumeSnapshot is ready, and returns its
// handle.
func waitSnapshotReady(ctx context.Context, name string) string {
	var handle string
	Eventually(func() bool {
		var ready bool
		ready, handle = snapshotState(ctx, name)
		return ready
	}).WithContext(ctx).WithTimeout(copyTimeout).WithPolling(3*time.Second).Should(BeTrue(), "VolumeSnapshot %s isn't ready", name)
	return handle
}

// waitHandle waits until a VolumeSnapshot has a handle.
func waitHandle(ctx context.Context, name string) string {
	var handle string
	Eventually(func() string {
		_, handle = snapshotState(ctx, name)
		return handle
	}).WithContext(ctx).WithTimeout(2 * time.Minute).WithPolling(time.Second).ShouldNot(BeEmpty())
	return handle
}

func snapshotSource(name string) *corev1.TypedLocalObjectReference {
	return &corev1.TypedLocalObjectReference{APIGroup: &apiGroupSnapshot, Kind: "VolumeSnapshot", Name: name}
}

// copying returns the number of copies running in the PV store: the files
// in the subfolders of .copying.
func copying() int {
	n, err := hostOne[int](env.host, `
@(Get-ChildItem -LiteralPath (Join-Path $a.Store '.copying') -Recurse -File -Force -ErrorAction SilentlyContinue).Count`,
		map[string]string{"Store": env.pvStore})
	Expect(err).NotTo(HaveOccurred())
	return n
}

// waitCopying waits until a copy is running, so that a spec can interrupt it.
func waitCopying(ctx context.Context) {
	Eventually(copying).WithContext(ctx).WithTimeout(2*time.Minute).WithPolling(time.Second).Should(
		BeNumerically(">", 0), "no copy started")
}

// snapshotFiles returns the number of files in the store's snapshots folder
// whose name has the handle.
func snapshotFiles(handle string) int {
	n, err := hostOne[int](env.host, `
@(Get-ChildItem -LiteralPath (Join-Path $a.Store 'snapshots') -Filter ('*' + $a.Handle + '*.vhdx')).Count`,
		map[string]string{"Store": env.pvStore, "Handle": handle})
	Expect(err).NotTo(HaveOccurred())
	return n
}

// shadowCopies returns the number of VSS shadow copies on the host.
func shadowCopies() int {
	n, err := hostOne[int](env.host, `
@(vssadmin list shadows | Select-String -SimpleMatch 'Shadow Copy ID:').Count`, nil)
	Expect(err).NotTo(HaveOccurred())
	return n
}

// killService kills the service's process, so that it can't clean up.
func killService() {
	Expect(hostDo(env.host, `
$svc = Get-CimInstance Win32_Service -Filter "Name='khypervprovider'"
Stop-Process -Id $svc.ProcessId -Force`)).To(Succeed())
}

// serviceLogged reports whether the service has written an event with the
// text since a time. The margin allows for the host's clock.
func serviceLogged(since time.Time, text string) bool {
	found, err := hostOne[bool](env.host, `
$events = Get-WinEvent -FilterHashtable @{
    LogName = 'Application'; ProviderName = 'khypervprovider'
    StartTime = [datetime]::Parse($a.Since).ToLocalTime().AddMinutes(-2)
} -ErrorAction SilentlyContinue
$null -ne ($events | Where-Object { $_.Message -like ('*' + $a.Text + '*') } | Select-Object -First 1)`,
		map[string]string{"Since": since.UTC().Format(time.RFC3339), "Text": text})
	Expect(err).NotTo(HaveOccurred())
	return found
}

// snapshotSpecs is test 8: snapshots, restore and clone.
func snapshotSpecs() {
	Describe("8 snapshots, restore and clone", Label("Snapshot", "Disruptive", "Slow"), Ordered, func() {
		var (
			source     *corev1.PersistentVolume
			sourceSize resource.Quantity
			handle     string
			fillMD5    string
		)

		BeforeAll(func(ctx SpecContext) {
			_, err := env.dyn.Resource(vsClassGVR).Get(ctx, snapshotClass, metav1.GetOptions{})
			if apierrors.IsNotFound(err) {
				Skip("the cluster has no VolumeSnapshotClass " + snapshotClass)
			}
			Expect(err).NotTo(HaveOccurred())

			// VSS shadow copies need Windows Server (ProductType 1 is a client).
			productType, err := hostOne[int](env.host, `(Get-CimInstance Win32_OperatingSystem).ProductType`, nil)
			Expect(err).NotTo(HaveOccurred())
			if productType == 1 {
				Skip("the host is not Windows Server, which VSS snapshots need")
			}

			// Whatever happens, leave the service running.
			DeferCleanup(startService, NodeTimeout(2*time.Minute))

			fill := resource.MustParse(*flagFill)
			sourceSize = fill.DeepCopy()
			sourceSize.Add(fill) // twice the fill, for room to churn

			pvc := createPVC(ctx, "src", scDefault, sourceSize.String())
			createPod(ctx, "src", pvc.Name, podOptions{command: fmt.Sprintf(`
dd if=/dev/urandom of=/data/fill bs=1M count=%d conv=fsync && touch /data/filled
while true; do
    date >> /data/log
    dd if=/dev/urandom of=/data/churn bs=1M count=100 conv=fsync 2>/dev/null
done`, fill.Value()>>20)})
			waitPodRunning(ctx, "src")
			source = boundPV(ctx, pvc.Name)

			Eventually(func() error {
				_, _, err := execIn(ctx, env.ns, "src", "main", "test", "-f", "/data/filled")
				return err
			}).WithContext(ctx).WithTimeout(15*time.Minute).WithPolling(10*time.Second).Should(Succeed(), "the fill wasn't written")

			fillMD5 = strings.Fields(sh(ctx, "src", "md5sum /data/fill"))[0]

			// Made here, so that it lasts for the specs that restore it: a
			// spec's cleanup runs when the spec ends. The first spec watches
			// its copy.
			createSnapshot(ctx, "snap", "src")
		}, NodeTimeout(20*time.Minute))

		It("makes a snapshot in the background, while the service answers", func(ctx SpecContext) {

			var seenNotReady bool
			var slowest time.Duration
			for {
				ready, _ := snapshotState(ctx, "snap")
				if ready {
					break
				}
				seenNotReady = true

				t := time.Now()
				status, body := call(ctx, http.MethodGet, "/volumes", "")
				Expect(status).To(Equal(http.StatusOK), fmtErr(status, body))
				slowest = max(slowest, time.Since(t))
				time.Sleep(2 * time.Second)
			}
			GinkgoWriter.Printf("slowest /volumes %v during the copy\n", slowest)

			Expect(seenNotReady).To(BeTrue(), "the snapshot was ready at once: the copy wasn't in the background")
			Expect(slowest).To(BeNumerically("<", 10*time.Second))

			_, handle = snapshotState(ctx, "snap")
			Expect(snapshotFiles(handle)).To(Equal(1), "no file for snapshot %s", handle)
			Expect(copying()).To(Equal(0), "a copy is left in .copying")
			Expect(shadowCopies()).To(Equal(0), "a shadow copy is left")

			list, err := env.hv.ListSnapshots(ctx, 0, "", "", handle)
			Expect(err).NotTo(HaveOccurred())
			Expect(list.Snapshots).To(HaveLen(1))
			Expect(strings.EqualFold(list.Snapshots[0].SourceVolumeID, source.Spec.CSI.VolumeHandle)).To(BeTrue())
		}, NodeTimeout(copyTimeout))

		It("restores the snapshot into a bigger volume, with the same data", func(ctx SpecContext) {
			Expect(handle).NotTo(BeEmpty(), "needs the snapshot")

			size := sourceSize.DeepCopy()
			size.Add(resource.MustParse("1Gi"))
			pvc := createPVCFrom(ctx, "restored", scDefault, size.String(), snapshotSource("snap"))
			createPod(ctx, "restored", pvc.Name, podOptions{})
			waitPodRunningWithin(ctx, "restored", copyTimeout)

			restored := boundPV(ctx, pvc.Name)
			Expect(strings.EqualFold(restored.Spec.CSI.VolumeHandle, source.Spec.CSI.VolumeHandle)).To(BeFalse(), "the restore has the source's disk ID")

			Expect(dataSizeKiB(ctx, "restored")).To(BeNumerically(">", dataSizeKiB(ctx, "src")))
			Expect(strings.Fields(sh(ctx, "restored", "md5sum /data/fill"))[0]).To(Equal(fillMD5))
		}, NodeTimeout(copyTimeout+5*time.Minute))

		It("refuses a restore smaller than the source", func(ctx SpecContext) {
			Expect(handle).NotTo(BeEmpty(), "needs the snapshot")

			pvc := createPVCFrom(ctx, "small", scDefault, "1Gi", snapshotSource("snap"))
			createPod(ctx, "small", pvc.Name, podOptions{})

			Eventually(func() []string {
				return eventMessages(ctx, env.ns, "PersistentVolumeClaim", "small")
			}).WithContext(ctx).WithTimeout(3 * time.Minute).WithPolling(5 * time.Second).Should(
				ContainElement(HavePrefix("ProvisioningFailed")))
		})

		It("clones a volume in use with the data synced before", func(ctx SpecContext) {
			line := strings.TrimSpace(sh(ctx, "src", `l=$(tail -1 /data/log); sync; echo "$l"`))
			Expect(line).NotTo(BeEmpty())

			pvc := createPVCFrom(ctx, "clone", scDefault, sourceSize.String(),
				&corev1.TypedLocalObjectReference{Kind: "PersistentVolumeClaim", Name: "src"})
			createPod(ctx, "clone", pvc.Name, podOptions{})
			waitPodRunningWithin(ctx, "clone", copyTimeout)

			_, errOut, err := execIn(ctx, env.ns, "clone", "main", "grep", "-qxF", line, "/data/log")
			Expect(err).NotTo(HaveOccurred(), "the clone lacks the line %q synced before it: %s", line, errOut)
		}, NodeTimeout(copyTimeout+5*time.Minute))

		It("copies a snapshot again after a restart during its copy, with the same ID", func(ctx SpecContext) {
			createSnapshot(ctx, "snap-restart", "src")
			before := waitHandle(ctx, "snap-restart")
			waitCopying(ctx)

			Expect(hostDo(env.host, `Restart-Service -Name khypervprovider`)).To(Succeed())

			after := waitSnapshotReady(ctx, "snap-restart")
			Expect(after).To(Equal(before))
			Expect(snapshotFiles(after)).To(Equal(1))
		}, NodeTimeout(copyTimeout+5*time.Minute))

		It("removes the shadow copy left by a killed service", func(ctx SpecContext) {
			createSnapshot(ctx, "snap-kill", "src")
			waitHandle(ctx, "snap-kill")
			waitCopying(ctx)

			killed := time.Now()
			killService()
			startService(ctx)

			Eventually(func() bool {
				return serviceLogged(killed, "removed shadow copies left by an earlier run")
			}).WithContext(ctx).WithTimeout(time.Minute).WithPolling(5 * time.Second).Should(BeTrue())

			waitSnapshotReady(ctx, "snap-kill")
			Expect(shadowCopies()).To(Equal(0), "a shadow copy is left")
		}, NodeTimeout(copyTimeout+5*time.Minute))

		It("removes a restore whose PVC was deleted while the service was down", func(ctx SpecContext) {
			Expect(handle).NotTo(BeEmpty(), "needs the snapshot")

			pvc := createPVCFrom(ctx, "doomed", scDefault, sourceSize.String(), snapshotSource("snap"))
			volumeName := "pvc-" + string(pvc.UID)
			sweepNames[volumeName] = true

			createPod(ctx, "doomed", pvc.Name, podOptions{})
			waitCopying(ctx)

			killed := time.Now()
			killService()
			deletePod(ctx, "doomed")
			Expect(env.kube.CoreV1().PersistentVolumeClaims(env.ns).Delete(ctx, "doomed", metav1.DeleteOptions{})).To(Succeed())
			startService(ctx)

			Eventually(func() bool {
				return serviceLogged(killed, "removed copies left incomplete by an earlier run")
			}).WithContext(ctx).WithTimeout(time.Minute).WithPolling(5 * time.Second).Should(BeTrue())

			// The provisioner goes on calling CreateVolume until the copy is
			// done, then deletes the finished volume. While it copies, the
			// volume is in .copying, where the list doesn't show it: so wait
			// for it to appear, then to go.
			appeared := false
			Eventually(func() (bool, error) {
				vols, err := env.hv.ListVolumes(ctx, 0, "")
				if err != nil {
					return false, err
				}
				present := false
				for _, v := range vols.Volumes {
					present = present || v.Name == volumeName
				}
				appeared = appeared || present
				return appeared && !present, nil
			}).WithContext(ctx).WithTimeout(copyTimeout).WithPolling(5*time.Second).Should(BeTrue(),
				"the restore didn't finish and go (appeared: %v)", appeared)
			Expect(copying()).To(Equal(0), "a copy is left in .copying")
		}, NodeTimeout(copyTimeout+5*time.Minute))

		It("deletes the snapshot's file with the VolumeSnapshot", func(ctx SpecContext) {
			Expect(handle).NotTo(BeEmpty(), "needs the snapshot")

			// The restore and clone need the snapshot no longer.
			deletePod(ctx, "restored")
			deletePVC(ctx, "restored")
			deleteSnapshot(ctx, "snap")

			Eventually(func() int {
				return snapshotFiles(handle)
			}).WithContext(ctx).WithTimeout(2 * time.Minute).WithPolling(5 * time.Second).Should(BeZero())
		}, NodeTimeout(deleteTimeout*3))
	})
}
