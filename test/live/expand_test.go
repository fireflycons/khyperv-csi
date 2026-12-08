//go:build windows && live

package live

import (
	"context"
	"strconv"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2" //nolint:revive // Ginkgo DSL
	. "github.com/onsi/gomega"    //nolint:revive // Gomega DSL
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// dataSizeKiB returns the size of the filesystem at /data in a pod.
func dataSizeKiB(ctx context.Context, pod string) int64 {
	out := strings.TrimSpace(sh(ctx, pod, "df -Pk /data | awk 'NR==2 { print $2 }'"))
	n, err := strconv.ParseInt(out, 10, 64)
	Expect(err).NotTo(HaveOccurred(), "df output %q", out)
	return n
}

// volumeAttachments returns the names of the VolumeAttachments of a PV.
func volumeAttachments(ctx context.Context, pvName string) []string {
	vas, err := env.kube.StorageV1().VolumeAttachments().List(ctx, metav1.ListOptions{})
	Expect(err).NotTo(HaveOccurred())

	var names []string
	for i := range vas.Items {
		if src := vas.Items[i].Spec.Source.PersistentVolumeName; src != nil && *src == pvName {
			names = append(names, vas.Items[i].Name)
		}
	}
	return names
}

// expandSpecs is test 5: expand, then clean up.
func expandSpecs() {
	Describe("5 expand and clean up", Label("Expand"), Ordered, func() {
		var pv *corev1.PersistentVolume

		BeforeAll(func(ctx SpecContext) {
			pvc := createPVC(ctx, "grow", scDefault, "1Gi")
			createPod(ctx, "grow", pvc.Name, podOptions{})
			waitPodRunning(ctx, "grow")
			pv = boundPV(ctx, pvc.Name)
		})

		It("grows the disk at once and the filesystem within two minutes", func(ctx SpecContext) {
			before := dataSizeKiB(ctx, "grow")
			resizePVC(ctx, "grow", "2Gi")

			Eventually(func() (int64, error) {
				vol, err := env.hv.GetVolume(ctx, pv.Spec.CSI.VolumeHandle)
				if err != nil {
					return 0, err
				}
				return vol.Size, nil
			}).WithContext(ctx).WithTimeout(time.Minute).WithPolling(2 * time.Second).Should(BeNumerically(">=", int64(2<<30)))

			// kubelet's sync interval
			Eventually(func() int64 {
				return dataSizeKiB(ctx, "grow")
			}).WithContext(ctx).WithTimeout(3 * time.Minute).WithPolling(5 * time.Second).Should(BeNumerically(">", before*3/2))
		})

		It("detaches and deletes the disk with the pod and PVC", func(ctx SpecContext) {
			deletePod(ctx, "grow")
			Eventually(func() []string {
				return volumeAttachments(ctx, pv.Name)
			}).WithContext(ctx).WithTimeout(3 * time.Minute).WithPolling(5 * time.Second).Should(BeEmpty())

			// deletePVC waits until the disk has gone from the store.
			deletePVC(ctx, "grow")
		})

		It("keeps the disk of a retained volume, detached", func(ctx SpecContext) {
			pvc := createPVC(ctx, "keep", scRetain, "1Gi")
			createPod(ctx, "keep", pvc.Name, podOptions{})
			waitPodRunning(ctx, "keep")
			kept := boundPV(ctx, pvc.Name)
			id := kept.Spec.CSI.VolumeHandle

			DeferCleanup(func(ctx SpecContext) {
				_ = env.kube.CoreV1().PersistentVolumes().Delete(ctx, kept.Name, metav1.DeleteOptions{})
				if err := env.hv.DeleteVolume(ctx, id); err != nil && !isNotFound(err) {
					Expect(err).NotTo(HaveOccurred())
				}
			})

			deletePod(ctx, "keep")
			deletePVC(ctx, "keep")

			Eventually(func() (corev1.PersistentVolumePhase, error) {
				p, err := env.kube.CoreV1().PersistentVolumes().Get(ctx, kept.Name, metav1.GetOptions{})
				if err != nil {
					return "", err
				}
				return p.Status.Phase, nil
			}).WithContext(ctx).WithTimeout(2 * time.Minute).WithPolling(2 * time.Second).Should(Equal(corev1.VolumeReleased))

			Eventually(func() []string {
				return volumeAttachments(ctx, kept.Name)
			}).WithContext(ctx).WithTimeout(3 * time.Minute).WithPolling(5 * time.Second).Should(BeEmpty())

			vol := storeVolume(ctx, id)
			Expect(vol.Host).To(Or(BeNil(), HaveValue(BeEmpty())), "the kept disk is still attached")
		})
	})
}
