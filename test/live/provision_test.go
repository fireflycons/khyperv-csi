//go:build windows && live

package live

import (
	"context"
	"net/http"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2" //nolint:revive // Ginkgo DSL
	. "github.com/onsi/gomega"    //nolint:revive // Gomega DSL
	corev1 "k8s.io/api/core/v1"

	"github.com/fireflycons/hypervcsi/internal/models"
)

// storeVolume returns the PV store's entry for a volume ID.
func storeVolume(ctx context.Context, volumeID string) *models.GetVHDResponse {
	vols, err := env.hv.ListVolumes(ctx, 0, "")
	Expect(err).NotTo(HaveOccurred())

	for _, v := range vols.Volumes {
		if strings.EqualFold(v.DiskIdentifier, volumeID) {
			return v
		}
	}
	Fail("volume " + volumeID + " is not in the PV store")
	return nil
}

// provisionSpecs is test 4: provision and mount.
func provisionSpecs() {
	Describe("4 provision and mount", Label("Provision"), Ordered, func() {
		var (
			pv               *corev1.PersistentVolume
			pod              *corev1.Pod
			pendingWithNoPod bool
		)

		BeforeAll(func(ctx SpecContext) {
			pvc := createPVC(ctx, "xfs", scXFS, "1Gi")

			// WaitForFirstConsumer: nothing happens until a pod uses it
			time.Sleep(10 * time.Second)
			pendingWithNoPod = pvcPhase(ctx, pvc.Name) == corev1.ClaimPending

			createPod(ctx, "xfs", pvc.Name, podOptions{})
			pod = waitPodRunning(ctx, "xfs")
			pv = boundPV(ctx, pvc.Name)
		})

		It("binds the PVC only when a pod uses it", func() {
			Expect(pendingWithNoPod).To(BeTrue())
		})

		It("pins the PV to the Hyper-V host", func() {
			Expect(pv.Spec.NodeAffinity).NotTo(BeNil())
			Expect(pv.Spec.NodeAffinity.Required).NotTo(BeNil())

			var values []string
			for _, term := range pv.Spec.NodeAffinity.Required.NodeSelectorTerms {
				for _, e := range term.MatchExpressions {
					if e.Key == topologyKey {
						values = append(values, e.Values...)
					}
				}
			}
			Expect(values).To(ConsistOf(env.hostLabel))
		})

		It("mounts an xfs filesystem from the disk's SCSI ID", func(ctx SpecContext) {
			out := sh(ctx, "xfs", "df -T /data")
			Expect(out).To(ContainSubstring("xfs"))
			Expect(out).To(ContainSubstring("/dev/disk/by-id/scsi-3"))
		})

		It("stores the disk as <pv>;<id>.vhdx, attached to the pod's VM", func(ctx SpecContext) {
			id := pv.Spec.CSI.VolumeHandle
			vmID := nodeVMID(ctx, pod.Spec.NodeName)

			vol := storeVolume(ctx, id)
			Expect(vol.Name).To(Equal(pv.Name))
			Expect(strings.ToLower(vol.Path)).To(HaveSuffix(strings.ToLower(`\` + pv.Name + ";" + id + ".vhdx")))
			Expect(vol.Host).NotTo(BeNil(), "the service lists no host for the volume")
			Expect(strings.EqualFold(*vol.Host, vmID)).To(BeTrue(), "listed on %s, not on %s", *vol.Host, vmID)

			attached, err := hostOne[int](env.host, `
@(Get-VM -Id $a.VM | Get-VMHardDiskDrive | Where-Object { $_.Path -eq $a.Path }).Count`,
				map[string]string{"VM": vmID, "Path": vol.Path})
			Expect(err).NotTo(HaveOccurred())
			Expect(attached).To(Equal(1), "%s is not attached to VM %s", vol.Path, vmID)
		})

		It("mounts a read-only volume read-only", func(ctx SpecContext) {
			createPod(ctx, "ro", "xfs", podOptions{readOnly: true, nodeName: pod.Spec.NodeName})
			roPod := waitPodRunning(ctx, "ro")

			_, errOut, err := execIn(ctx, env.ns, "ro", "main", "touch", "/data/ro-test")
			Expect(err).To(HaveOccurred(), "the pod could write to a read-only volume")
			Expect(errOut).To(ContainSubstring("Read-only file system"))

			// The pod's own mount is read-only either way: kubelet makes it so.
			// The driver's mount on the node must be read-only too.
			mount := "/var/lib/kubelet/pods/" + string(roPod.UID) + "/volumes/kubernetes.io~csi/" + pv.Name + "/mount"
			out, errOut, err := execIn(ctx, env.driverNS, nodePluginPod(ctx, pod.Spec.NodeName), pluginContainer,
				"grep", " "+mount+" ", "/proc/mounts")
			Expect(err).NotTo(HaveOccurred(), "the driver's mount isn't in /proc/mounts: %s", errOut)

			fields := strings.Fields(out)
			Expect(len(fields)).To(BeNumerically(">=", 4), out)
			Expect(strings.Split(fields[3], ",")).To(ContainElement("ro"), out)
		})
	})

	Describe("4 fixed volume", Label("Provision", "Fixed"), Ordered, func() {
		var (
			pv         *corev1.PersistentVolume
			pendingFor time.Duration
			slowest    time.Duration
		)

		BeforeAll(func(ctx SpecContext) {
			class := env.ns + "-fixed"
			createStorageClass(ctx, class, map[string]string{"vhdType": "fixed"}, true)
			pvc := createPVC(ctx, "fixed", class, *flagFixedSize)
			createPod(ctx, "fixed", pvc.Name, podOptions{})

			// While the disk is written, the service must go on answering.
			start := time.Now()
			for pvcPhase(ctx, pvc.Name) == corev1.ClaimPending {
				Expect(time.Since(start)).To(BeNumerically("<", 5*time.Minute), "the fixed volume isn't ready")

				t := time.Now()
				status, body := call(ctx, http.MethodGet, "/volumes", "")
				Expect(status).To(Equal(http.StatusOK), fmtErr(status, body))
				slowest = max(slowest, time.Since(t))

				time.Sleep(2 * time.Second)
			}
			pendingFor = time.Since(start)
			GinkgoWriter.Printf("pending for %v; slowest /volumes %v\n", pendingFor, slowest)

			pv = boundPV(ctx, pvc.Name)
			waitPodRunning(ctx, "fixed")
		}, NodeTimeout(10*time.Minute))

		It("writes the disk in the background, while the service answers", func() {
			Expect(pendingFor).To(BeNumerically(">", 10*time.Second), "too quick to show it was written in the background")
			// An idle listing takes up to about 3 s on the test host. A service
			// held up by the write would take as long as the write.
			Expect(slowest).To(BeNumerically("<", 10*time.Second))
		})

		It("makes a fixed VHDX", func(ctx SpecContext) {
			vol := storeVolume(ctx, pv.Spec.CSI.VolumeHandle)

			vhdType, err := hostOne[string](env.host, `(Get-VHD -Path $a.Path).VhdType.ToString()`,
				map[string]string{"Path": vol.Path})
			Expect(err).NotTo(HaveOccurred())
			Expect(vhdType).To(Equal("Fixed"))
		})

		It("refuses to expand it", func(ctx SpecContext) {
			size := pv.Spec.Capacity[corev1.ResourceStorage]
			size.Add(size) // double it
			resizePVC(ctx, "fixed", size.String())

			Eventually(func() []string {
				return eventMessages(ctx, env.ns, "PersistentVolumeClaim", "fixed")
			}).WithContext(ctx).WithTimeout(2 * time.Minute).WithPolling(5 * time.Second).Should(
				ContainElement(ContainSubstring("FailedPrecondition")))
		})
	})
}
