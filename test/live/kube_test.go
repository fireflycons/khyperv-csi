//go:build windows && live

package live

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	. "github.com/onsi/ginkgo/v2" //nolint:revive // Ginkgo DSL
	. "github.com/onsi/gomega"    //nolint:revive // Gomega DSL
	"google.golang.org/grpc/codes"
	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/remotecommand"

	"github.com/fireflycons/hypervcsi/internal/models/rest"
)

const (
	podImage = "busybox:1.36"

	// The chart's StorageClasses
	scDefault = "hv-block-storage"
	scRetain  = "hv-block-storage-retain"
	scXFS     = "hv-block-storage-xfs"

	// Timeouts for the slow steps
	bindTimeout   = 3 * time.Minute
	deleteTimeout = 5 * time.Minute
)

// createPVC makes a PVC in the run's namespace and deletes it after the spec
// or container, waiting until its volume is gone from the PV store.
func createPVC(ctx context.Context, name, storageClass, size string) *corev1.PersistentVolumeClaim {
	return createPVCFrom(ctx, name, storageClass, size, nil)
}

// createPVCFrom makes a PVC with a data source: a VolumeSnapshot to restore,
// or a PVC to clone.
func createPVCFrom(ctx context.Context, name, storageClass, size string, source *corev1.TypedLocalObjectReference) *corev1.PersistentVolumeClaim {
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: env.ns},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			StorageClassName: &storageClass,
			DataSource:       source,
			Resources: corev1.VolumeResourceRequirements{
				Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse(size)},
			},
		},
	}

	pvc, err := env.kube.CoreV1().PersistentVolumeClaims(env.ns).Create(ctx, pvc, metav1.CreateOptions{})
	Expect(err).NotTo(HaveOccurred())

	DeferCleanup(deletePVC, name, NodeTimeout(deleteTimeout))
	return pvc
}

// deletePVC deletes a PVC and, if it was bound to a PV that is deleted with
// it, waits until the volume has gone from the PV store.
func deletePVC(ctx SpecContext, name string) {
	if *flagKeep && CurrentSpecReport().Failed() {
		return
	}

	pvc, err := env.kube.CoreV1().PersistentVolumeClaims(env.ns).Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return
	}
	Expect(err).NotTo(HaveOccurred())

	err = env.kube.CoreV1().PersistentVolumeClaims(env.ns).Delete(ctx, name, metav1.DeleteOptions{})
	if !apierrors.IsNotFound(err) {
		Expect(err).NotTo(HaveOccurred())
	}

	if pvc.Spec.VolumeName == "" {
		return
	}

	pv, err := env.kube.CoreV1().PersistentVolumes().Get(ctx, pvc.Spec.VolumeName, metav1.GetOptions{})
	if apierrors.IsNotFound(err) || (err == nil && pv.Spec.PersistentVolumeReclaimPolicy != corev1.PersistentVolumeReclaimDelete) {
		return
	}
	Expect(err).NotTo(HaveOccurred())

	waitVolumeGone(ctx, pv.Spec.CSI.VolumeHandle)
}

// waitVolumeGone waits until the volume is no longer in the PV store. The
// provisioner retries a delete until the disk has been detached.
func waitVolumeGone(ctx context.Context, volumeID string) {
	Eventually(func() bool {
		_, err := env.hv.GetVolume(ctx, volumeID)
		return isNotFound(err)
	}).WithContext(ctx).WithTimeout(deleteTimeout).WithPolling(5*time.Second).Should(BeTrue(), "volume %s is still in the PV store", volumeID)
}

// isNotFound reports whether the REST client's error is NOT_FOUND.
func isNotFound(err error) bool {
	var restErr *rest.Error
	return errors.As(err, &restErr) && restErr.Code == codes.NotFound
}

// podOptions are what a test pod can vary.
type podOptions struct {
	readOnly bool
	nodeName string
	command  string
}

// createPod makes a busybox pod that mounts the PVC at /data, and deletes it
// after the spec or container.
func createPod(ctx context.Context, name, pvcName string, opts podOptions) *corev1.Pod {
	command := opts.command
	if command == "" {
		command = "sleep 86400"
	}

	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: env.ns},
		Spec: corev1.PodSpec{
			NodeName:                      opts.nodeName,
			TerminationGracePeriodSeconds: new(int64),
			Containers: []corev1.Container{{
				Name:         "main",
				Image:        podImage,
				Command:      []string{"sh", "-c", command},
				VolumeMounts: []corev1.VolumeMount{{Name: "data", MountPath: "/data"}},
			}},
			Volumes: []corev1.Volume{{
				Name: "data",
				VolumeSource: corev1.VolumeSource{
					PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
						ClaimName: pvcName,
						ReadOnly:  opts.readOnly,
					},
				},
			}},
		},
	}

	pod, err := env.kube.CoreV1().Pods(env.ns).Create(ctx, pod, metav1.CreateOptions{})
	Expect(err).NotTo(HaveOccurred())

	DeferCleanup(deletePod, name, NodeTimeout(deleteTimeout))
	return pod
}

// deletePod deletes a pod and waits until it has gone, and with it the
// node's use of its volumes.
func deletePod(ctx SpecContext, name string) {
	if *flagKeep && CurrentSpecReport().Failed() {
		return
	}

	err := env.kube.CoreV1().Pods(env.ns).Delete(ctx, name, metav1.DeleteOptions{})
	if apierrors.IsNotFound(err) {
		return
	}
	Expect(err).NotTo(HaveOccurred())

	Eventually(func() bool {
		_, err := env.kube.CoreV1().Pods(env.ns).Get(ctx, name, metav1.GetOptions{})
		return apierrors.IsNotFound(err)
	}).WithContext(ctx).WithTimeout(deleteTimeout).WithPolling(2*time.Second).Should(BeTrue(), "pod %s is still there", name)
}

// waitPodRunning waits until the pod runs, and returns it.
func waitPodRunning(ctx context.Context, name string) *corev1.Pod {
	return waitPodRunningWithin(ctx, name, bindTimeout)
}

// waitPodRunningWithin waits as long as given until the pod runs: longer for
// a volume that is copied before it can be used.
func waitPodRunningWithin(ctx context.Context, name string, timeout time.Duration) *corev1.Pod {
	var pod *corev1.Pod
	Eventually(func() (corev1.PodPhase, error) {
		var err error
		pod, err = env.kube.CoreV1().Pods(env.ns).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return "", err
		}
		return pod.Status.Phase, nil
	}).WithContext(ctx).WithTimeout(timeout).WithPolling(2*time.Second).Should(Equal(corev1.PodRunning), "pod %s isn't running", name)
	return pod
}

// boundPV waits until the PVC is bound, and returns its PV.
func boundPV(ctx context.Context, pvcName string) *corev1.PersistentVolume {
	var pvc *corev1.PersistentVolumeClaim
	Eventually(func() (corev1.PersistentVolumeClaimPhase, error) {
		var err error
		pvc, err = env.kube.CoreV1().PersistentVolumeClaims(env.ns).Get(ctx, pvcName, metav1.GetOptions{})
		if err != nil {
			return "", err
		}
		return pvc.Status.Phase, nil
	}).WithContext(ctx).WithTimeout(bindTimeout).WithPolling(2*time.Second).Should(Equal(corev1.ClaimBound), "PVC %s isn't bound", pvcName)

	pv, err := env.kube.CoreV1().PersistentVolumes().Get(ctx, pvc.Spec.VolumeName, metav1.GetOptions{})
	Expect(err).NotTo(HaveOccurred())
	return pv
}

// pvcPhase returns the PVC's phase.
func pvcPhase(ctx context.Context, name string) corev1.PersistentVolumeClaimPhase {
	pvc, err := env.kube.CoreV1().PersistentVolumeClaims(env.ns).Get(ctx, name, metav1.GetOptions{})
	Expect(err).NotTo(HaveOccurred())
	return pvc.Status.Phase
}

// resizePVC asks for a new size.
func resizePVC(ctx context.Context, name, size string) {
	patch := fmt.Sprintf(`{"spec":{"resources":{"requests":{"storage":%q}}}}`, size)
	_, err := env.kube.CoreV1().PersistentVolumeClaims(env.ns).Patch(ctx, name, types.MergePatchType, []byte(patch), metav1.PatchOptions{})
	Expect(err).NotTo(HaveOccurred())
}

// createStorageClass makes a StorageClass of the driver, deleted after the
// spec or container.
func createStorageClass(ctx context.Context, name string, parameters map[string]string, allowExpansion bool) {
	binding := storagev1.VolumeBindingWaitForFirstConsumer
	sc := &storagev1.StorageClass{
		ObjectMeta:           metav1.ObjectMeta{Name: name},
		Provisioner:          driverName,
		Parameters:           parameters,
		AllowVolumeExpansion: &allowExpansion,
		VolumeBindingMode:    &binding,
	}

	_, err := env.kube.StorageV1().StorageClasses().Create(ctx, sc, metav1.CreateOptions{})
	Expect(err).NotTo(HaveOccurred())

	DeferCleanup(func(ctx SpecContext) {
		err := env.kube.StorageV1().StorageClasses().Delete(ctx, name, metav1.DeleteOptions{})
		if !apierrors.IsNotFound(err) {
			Expect(err).NotTo(HaveOccurred())
		}
	})
}

// execIn runs a command in a container and returns its stdout and stderr.
func execIn(ctx context.Context, namespace, pod, container string, command ...string) (stdout, stderr string, err error) {
	return execWithStdin(ctx, namespace, pod, container, nil, command...)
}

// execWithStdin runs a command in a container with stdin from a reader, if
// it isn't nil.
func execWithStdin(ctx context.Context, namespace, pod, container string, stdin io.Reader, command ...string) (stdout, stderr string, err error) {
	req := env.kube.CoreV1().RESTClient().Post().
		Resource("pods").Namespace(namespace).Name(pod).SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{
			Container: container,
			Command:   command,
			Stdin:     stdin != nil,
			Stdout:    true,
			Stderr:    true,
		}, scheme.ParameterCodec)

	executor, err := remotecommand.NewWebSocketExecutor(env.restConfig, "GET", req.URL().String())
	if err != nil {
		return "", "", err
	}

	var out, errOut bytes.Buffer
	err = executor.StreamWithContext(ctx, remotecommand.StreamOptions{Stdin: stdin, Stdout: &out, Stderr: &errOut})
	return out.String(), errOut.String(), err
}

// sh runs a shell command in a test pod, which must succeed.
func sh(ctx context.Context, pod, command string) string {
	out, errOut, err := execIn(ctx, env.ns, pod, "main", "sh", "-c", command)
	Expect(err).NotTo(HaveOccurred(), "%s: %s", command, errOut)
	return out
}

// eventMessages returns the messages of the events about an object.
func eventMessages(ctx context.Context, namespace, kind, name string) []string {
	selector := fields.Set{"involvedObject.kind": kind, "involvedObject.name": name}.AsSelector().String()
	events, err := env.kube.CoreV1().Events(namespace).List(ctx, metav1.ListOptions{FieldSelector: selector})
	Expect(err).NotTo(HaveOccurred())

	msgs := make([]string, 0, len(events.Items))
	for i := range events.Items {
		msgs = append(msgs, events.Items[i].Reason+": "+events.Items[i].Message)
	}
	return msgs
}

// nodeVMID returns the CSI node ID, the Hyper-V VM ID, of a node.
func nodeVMID(ctx context.Context, node string) string {
	csiNode, err := env.kube.StorageV1().CSINodes().Get(ctx, node, metav1.GetOptions{})
	Expect(err).NotTo(HaveOccurred())

	for _, d := range csiNode.Spec.Drivers {
		if d.Name == driverName {
			return d.NodeID
		}
	}
	Fail("node " + node + " has no " + driverName + " driver")
	return ""
}

// nodePluginPod returns the name of the node plugin pod on a node.
func nodePluginPod(ctx context.Context, node string) string {
	pods, err := env.kube.CoreV1().Pods(env.driverNS).List(ctx, metav1.ListOptions{
		FieldSelector: fields.OneTermEqualSelector("spec.nodeName", node).String(),
	})
	Expect(err).NotTo(HaveOccurred())

	for i := range pods.Items {
		if refs := pods.Items[i].OwnerReferences; len(refs) > 0 && refs[0].Kind == "DaemonSet" {
			return pods.Items[i].Name
		}
	}
	Fail("no node plugin pod on " + node)
	return ""
}

// controllerLog returns the plugin container's log since a time.
func controllerLog(ctx context.Context, since time.Time) string {
	t := metav1.NewTime(since)
	stream, err := env.kube.CoreV1().Pods(env.driverNS).GetLogs(controllerPodName(), &corev1.PodLogOptions{
		Container: pluginContainer,
		SinceTime: &t,
	}).Stream(ctx)
	Expect(err).NotTo(HaveOccurred())
	defer func() { _ = stream.Close() }()

	b, err := io.ReadAll(stream)
	Expect(err).NotTo(HaveOccurred())
	return string(b)
}
