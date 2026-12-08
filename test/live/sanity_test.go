//go:build windows && live

package live

import (
	"context"
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2" //nolint:revive // Ginkgo DSL
	. "github.com/onsi/gomega"    //nolint:revive // Gomega DSL
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/rand"
)

// expectedSanityFailures are the csi-sanity tests that fail by design:
// CreateVolume from a source returns ABORTED while it copies, and the
// provisioner retries, but csi-sanity takes it as a failure.
var expectedSanityFailures = []string{
	"should create volume from an existing source snapshot",
	"should create volume from an existing source volume",
}

// junitReport is the part of a JUnit report that the spec reads.
type junitReport struct {
	Suites []struct {
		Cases []struct {
			Name    string    `xml:"name,attr"`
			Status  string    `xml:"status,attr"`
			Failure *struct{} `xml:"failure"`
			Error   *struct{} `xml:"error"`
		} `xml:"testcase"`
	} `xml:"testsuite"`
}

// buildSanity builds csi-sanity for Linux from the csi-test in go.mod.
func buildSanity(ctx context.Context) string {
	out := filepath.Join(GinkgoT().TempDir(), "csi-sanity")

	cmd := exec.CommandContext(ctx, "go", "build", "-o", out, "github.com/kubernetes-csi/csi-test/v5/cmd/csi-sanity")
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0")
	output, err := cmd.CombinedOutput()
	Expect(err).NotTo(HaveOccurred(), "building csi-sanity: %s", output)
	return out
}

// addSanityContainer adds an ephemeral container to the controller pod, with
// the pod's socket folder mounted: from any other pod, connecting to the
// controller's socket times out. An ephemeral container can't be removed,
// so it sleeps for no longer than a run needs.
func addSanityContainer(ctx context.Context) string {
	name := "sanity-" + rand.String(5)

	pod, err := env.kube.CoreV1().Pods(env.driverNS).Get(ctx, controllerPodName(), metav1.GetOptions{})
	Expect(err).NotTo(HaveOccurred())

	uid, noEscalation := int64(65534), false
	pod.Spec.EphemeralContainers = append(pod.Spec.EphemeralContainers, corev1.EphemeralContainer{
		EphemeralContainerCommon: corev1.EphemeralContainerCommon{
			Name:    name,
			Image:   podImage,
			Command: []string{"sleep", "3600"},
			SecurityContext: &corev1.SecurityContext{
				RunAsUser:                &uid,
				RunAsGroup:               &uid,
				RunAsNonRoot:             new(true),
				AllowPrivilegeEscalation: &noEscalation,
				Capabilities:             &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
			},
			VolumeMounts: []corev1.VolumeMount{{Name: "socket-dir", MountPath: "/csi-ctrl"}},
		},
	})

	_, err = env.kube.CoreV1().Pods(env.driverNS).UpdateEphemeralContainers(ctx, pod.Name, pod, metav1.UpdateOptions{})
	Expect(err).NotTo(HaveOccurred())

	Eventually(func() (bool, error) {
		p, err := env.kube.CoreV1().Pods(env.driverNS).Get(ctx, pod.Name, metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		for i := range p.Status.EphemeralContainerStatuses {
			if s := &p.Status.EphemeralContainerStatuses[i]; s.Name == name {
				return s.State.Running != nil, nil
			}
		}
		return false, nil
	}).WithContext(ctx).WithTimeout(2*time.Minute).WithPolling(2*time.Second).Should(BeTrue(), "the sanity container isn't running")

	return name
}

// sanitySpecs is test 9: CSI spec compliance with csi-sanity.
func sanitySpecs() {
	Describe("9 csi-sanity", Label("Sanity", "Slow"), func() {

		It("passes all but the tests that expect a copy to be synchronous", func(ctx SpecContext) {
			binary := buildSanity(ctx)
			container := addSanityContainer(ctx)

			f, err := os.Open(binary)
			Expect(err).NotTo(HaveOccurred())
			defer func() { _ = f.Close() }()

			_, errOut, err := execWithStdin(ctx, env.driverNS, controllerPodName(), container, f,
				"sh", "-c", "cat > /tmp/csi-sanity && chmod +x /tmp/csi-sanity")
			Expect(err).NotTo(HaveOccurred(), "copying csi-sanity: %s", errOut)

			// csi-sanity exits non-zero for the expected failures: the report
			// tells which tests failed.
			out, _, _ := execIn(ctx, env.driverNS, controllerPodName(), container,
				"/tmp/csi-sanity",
				"--csi.endpoint=unix:///csi-ctrl/csi.sock",
				"--csi.stagingdir=/tmp/stage",
				"--csi.mountdir=/tmp/mnt",
				"--ginkgo.skip=Node Service",
				"--ginkgo.no-color",
				"--ginkgo.junit-report=/tmp/junit.xml")
			GinkgoWriter.Println(out)

			report, errOut, err := execIn(ctx, env.driverNS, controllerPodName(), container, "cat", "/tmp/junit.xml")
			Expect(err).NotTo(HaveOccurred(), "csi-sanity wrote no report: %s", errOut)

			var junit junitReport
			Expect(xml.Unmarshal([]byte(report), &junit)).To(Succeed())

			var failed []string
			passed := 0
			for _, s := range junit.Suites {
				for _, c := range s.Cases {
					switch {
					case c.Failure != nil || c.Error != nil:
						failed = append(failed, c.Name)
					case c.Status == "passed":
						passed++
					}
				}
			}
			GinkgoWriter.Printf("csi-sanity: %d passed, %d failed\n", passed, len(failed))

			matchers := make([]any, 0, len(expectedSanityFailures))
			for _, f := range expectedSanityFailures {
				matchers = append(matchers, ContainSubstring(f))
			}
			Expect(failed).To(ConsistOf(matchers...), "csi-sanity failures:\n%s", strings.Join(failed, "\n"))
			Expect(passed).To(BeNumerically(">", 40))
		}, NodeTimeout(30*time.Minute))
	})
}
