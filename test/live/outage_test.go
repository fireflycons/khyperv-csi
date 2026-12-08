//go:build windows && live

package live

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2" //nolint:revive // Ginkgo DSL
	. "github.com/onsi/gomega"    //nolint:revive // Gomega DSL
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// controllerReady reports whether the controller pod is ready, and its
// plugin container's restart count.
func controllerReady(ctx context.Context) (ready bool, restarts int32) {
	pod, err := env.kube.CoreV1().Pods(env.driverNS).Get(ctx, controllerPodName(), metav1.GetOptions{})
	Expect(err).NotTo(HaveOccurred())

	for i := range pod.Status.ContainerStatuses {
		if s := &pod.Status.ContainerStatuses[i]; s.Name == pluginContainer {
			restarts = s.RestartCount
		}
	}
	return podReady(pod), restarts
}

func controllerIsReady(ctx context.Context) bool {
	ready, _ := controllerReady(ctx)
	return ready
}

// startService starts the service and waits until it answers.
func startService(ctx context.Context) {
	Expect(hostDo(env.host, `Start-Service -Name khypervprovider`, nil)).To(Succeed())
	Eventually(func() error {
		_, err := env.hv.HealthCheck(ctx)
		return err
	}).WithContext(ctx).WithTimeout(time.Minute).WithPolling(2 * time.Second).Should(Succeed())
}

// outageSpecs is test 7: service restart and outage.
func outageSpecs() {
	Describe("7 service restart and outage", Label("Disruptive", "Slow"), Ordered, func() {

		BeforeAll(func(ctx SpecContext) {
			Expect(controllerIsReady(ctx)).To(BeTrue(), "the controller must be ready to start with")

			// Whatever happens, leave the service running.
			DeferCleanup(startService, NodeTimeout(2*time.Minute))
		})

		It("restarts too quickly for the controller's readiness to notice", func(ctx SpecContext) {
			Expect(hostDo(env.host, `Restart-Service -Name khypervprovider`, nil)).To(Succeed())

			// The probe runs every 30 s and fails the pod after 3 failures.
			Consistently(func() bool {
				return controllerIsReady(ctx)
			}).WithContext(ctx).WithTimeout(100 * time.Second).WithPolling(2 * time.Second).Should(BeTrue())
		}, NodeTimeout(3*time.Minute))

		It("makes the controller unready, not restarted, during an outage, and recovers", func(ctx SpecContext) {
			_, restartsBefore := controllerReady(ctx)

			Expect(hostDo(env.host, `Stop-Service -Name khypervprovider`, nil)).To(Succeed())
			stopped := time.Now()

			Eventually(func() bool {
				return controllerIsReady(ctx)
			}).WithContext(ctx).WithTimeout(150 * time.Second).WithPolling(2 * time.Second).Should(BeFalse())
			GinkgoWriter.Printf("unready %v after the stop\n", time.Since(stopped).Round(time.Second))

			_, restarts := controllerReady(ctx)
			Expect(restarts).To(Equal(restartsBefore), "the controller was restarted")

			startService(ctx)
			started := time.Now()

			Eventually(func() bool {
				return controllerIsReady(ctx)
			}).WithContext(ctx).WithTimeout(90 * time.Second).WithPolling(2 * time.Second).Should(BeTrue())
			GinkgoWriter.Printf("ready %v after the start\n", time.Since(started).Round(time.Second))

			_, restarts = controllerReady(ctx)
			Expect(restarts).To(Equal(restartsBefore), "the controller was restarted")
		}, NodeTimeout(8*time.Minute))

		It("provisions a volume after the outage", func(ctx SpecContext) {
			pvc := createPVC(ctx, "after", scDefault, "1Gi")
			createPod(ctx, "after", pvc.Name, podOptions{})
			waitPodRunning(ctx, "after")
		})
	})
}
