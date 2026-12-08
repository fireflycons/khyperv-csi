//go:build windows && live

package live

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/google/uuid"
	. "github.com/onsi/ginkgo/v2" //nolint:revive // Ginkgo DSL
	. "github.com/onsi/gomega"    //nolint:revive // Gomega DSL
	"google.golang.org/grpc/codes"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/fireflycons/hypervcsi/internal/models/rest"
)

// missingSpecs is test 6: a node VM or disk disappears while a volume is
// attached. Deleting a VM is destructive, so this goes through the REST API.
func missingSpecs() {
	Describe("6 missing VM or disk", Label("Missing"), Ordered, func() {
		var volumeID, ownVM, otherVM string

		BeforeAll(func(ctx SpecContext) {
			pvc := createPVC(ctx, "attached", scDefault, "1Gi")
			createPod(ctx, "attached", pvc.Name, podOptions{})
			pod := waitPodRunning(ctx, "attached")
			volumeID = boundPV(ctx, pvc.Name).Spec.CSI.VolumeHandle
			ownVM = nodeVMID(ctx, pod.Spec.NodeName)

			csiNodes, err := env.kube.StorageV1().CSINodes().List(ctx, metav1.ListOptions{})
			Expect(err).NotTo(HaveOccurred())
			for i := range csiNodes.Items {
				for _, d := range csiNodes.Items[i].Spec.Drivers {
					if d.Name == driverName && !strings.EqualFold(d.NodeID, ownVM) {
						otherVM = d.NodeID
					}
				}
			}
			Expect(otherVM).NotTo(BeEmpty(), "test 6 needs two nodes with the driver")
		})

		It("detaches from a VM that doesn't exist", func(ctx SpecContext) {
			status, body := call(ctx, http.MethodDelete, "/attachment/"+uuid.NewString()+"/volume/"+volumeID, "")
			Expect(status).To(Equal(http.StatusNoContent), fmtErr(status, body))
		})

		It("refuses to attach a disk that another VM holds", func(ctx SpecContext) {
			status, body := call(ctx, http.MethodPut, "/attachment/"+otherVM+"/volume/"+volumeID, "")
			Expect(status).To(Equal(http.StatusPreconditionFailed), fmtErr(status, body))

			var e rest.Error
			Expect(json.Unmarshal([]byte(body), &e)).To(Succeed())
			Expect(e.Code).To(Equal(codes.FailedPrecondition))
			Expect(e.Message).To(ContainSubstring("Disk is attached to another VM"))
		})

		It("detaches from a VM that doesn't hold the disk, leaving it attached", func(ctx SpecContext) {
			status, body := call(ctx, http.MethodDelete, "/attachment/"+otherVM+"/volume/"+volumeID, "")
			Expect(status).To(Equal(http.StatusNoContent), fmtErr(status, body))

			vol := storeVolume(ctx, volumeID)
			Expect(vol.Host).NotTo(BeNil(), "the disk was detached")
			Expect(strings.EqualFold(*vol.Host, ownVM)).To(BeTrue(), "the disk is on %s", *vol.Host)
		})
	})
}
