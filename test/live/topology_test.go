//go:build windows && live

package live

import (
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2" //nolint:revive // Ginkgo DSL
	. "github.com/onsi/gomega"    //nolint:revive // Gomega DSL
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// capacityTolerance allows for the provisioner publishing capacity only
// every minute, while other volumes change the free space.
const capacityTolerance = 2 << 30

// topologySpecs is test 3: topology and capacity.
func topologySpecs() {
	Describe("3 topology and capacity", Label("Topology"), func() {

		It("gives every node of the driver the host topology key", func(ctx SpecContext) {
			csiNodes, err := env.kube.StorageV1().CSINodes().List(ctx, metav1.ListOptions{})
			Expect(err).NotTo(HaveOccurred())

			found := 0
			for i := range csiNodes.Items {
				for _, d := range csiNodes.Items[i].Spec.Drivers {
					if d.Name != driverName {
						continue
					}
					found++
					Expect(d.TopologyKeys).To(ContainElement(topologyKey), "CSINode %s", csiNodes.Items[i].Name)
				}
			}
			Expect(found).To(BeNumerically(">", 0))
		})

		It("publishes one capacity per StorageClass that matches the service's", func(ctx SpecContext) {
			classes, err := env.kube.StorageV1().StorageClasses().List(ctx, metav1.ListOptions{})
			Expect(err).NotTo(HaveOccurred())

			capacities, err := env.kube.StorageV1().CSIStorageCapacities(env.driverNS).List(ctx, metav1.ListOptions{})
			Expect(err).NotTo(HaveOccurred())

			free, err := env.hv.GetCapacity(ctx)
			Expect(err).NotTo(HaveOccurred())

			for i := range classes.Items {
				sc := &classes.Items[i]
				if sc.Provisioner != driverName || strings.HasPrefix(sc.Name, env.ns) {
					continue
				}

				By(sc.Name)
				count := 0
				for j := range capacities.Items {
					c := &capacities.Items[j]
					if c.StorageClassName != sc.Name {
						continue
					}
					count++

					Expect(c.Capacity).NotTo(BeNil())
					Expect(c.Capacity.Value()).To(BeNumerically("~", free.AvailableCapacity, capacityTolerance))
					if c.MaximumVolumeSize != nil {
						Expect(c.MaximumVolumeSize.Cmp(*c.Capacity)).To(BeNumerically("<=", 0), "maximumVolumeSize is larger than the capacity")
					}
				}
				Expect(count).To(Equal(1), "CSIStorageCapacity objects for %s", sc.Name)
			}
		})

		It("doesn't provision a volume larger than the free space", func(ctx SpecContext) {
			free, err := env.hv.GetCapacity(ctx)
			Expect(err).NotTo(HaveOccurred())

			// 100 GiB more than is free
			size := resource.NewQuantity(free.AvailableCapacity+100<<30, resource.BinarySI).String()
			started := time.Now()

			pvc := createPVC(ctx, "huge", scDefault, size)
			createPod(ctx, "huge", pvc.Name, podOptions{})

			Eventually(func() []string {
				return eventMessages(ctx, env.ns, "Pod", "huge")
			}).WithContext(ctx).WithTimeout(2 * time.Minute).WithPolling(5 * time.Second).Should(
				ContainElement(ContainSubstring("did not have enough free storage")))

			Expect(pvcPhase(ctx, pvc.Name)).To(BeEquivalentTo("Pending"))
			Expect(controllerLog(ctx, started)).NotTo(ContainSubstring("create volume called"))
		})
	})
}
