//go:build windows && live

// Package live runs the live tests of docs/dev/live-testing.md against an
// installed service and chart. See docs/dev/live-suite-plan.md.
package live

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2" //nolint:revive // Ginkgo DSL
	. "github.com/onsi/gomega"    //nolint:revive // Gomega DSL
	"github.com/sirupsen/logrus"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/rand"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/fireflycons/hypervcsi/internal/hyperv"
)

const (
	topologyKey      = "hyperv.csi.fireflycons.io/host"
	driverName       = "hyperv.csi.fireflycons.io"
	pluginContainer  = "csi-hv-plugin"
	serviceName      = "khypervprovider"
	sanityNamePrefix = "sanity-"
)

var (
	flagKubeconfig = flag.String("kubeconfig", "", "kubeconfig of the test cluster; client-go's loading rules if empty")
	flagCred       = flag.String("cred", "", "clixml credential (Export-Clixml) of an administrator on the Hyper-V host")
	flagHost       = flag.String("host", "", "Hyper-V host to reach by PowerShell remoting; the nodes' "+topologyKey+" label if empty")
	flagNamespace  = flag.String("namespace", "hyperv-csi-plugin", "namespace of the chart release")
	flagFixedSize  = flag.String("fixed-size", "20Gi", "size of the fixed volume: big enough that writing it takes a while")
	flagFill       = flag.String("snapshot-fill", "3Gi", "data written before the snapshot tests, so that each copy takes a while")
	flagKeep       = flag.Bool("keep", false, "leave the run's resources in place for inspection")
)

// environment is what BeforeSuite discovers, shared by all specs.
type environment struct {
	kube       kubernetes.Interface
	dyn        dynamic.Interface
	restConfig *rest.Config

	// The host and its service
	host        *hostSession
	hostName    string // for remoting
	hostLabel   string // the nodes' topology label
	servicePath string // the service's command line
	serviceDir  string // folder of the service's exe
	pvStore     string

	// The REST service
	serviceURL string
	apiKey     string
	httpClient *http.Client
	hv         hyperv.Client

	// The driver
	driverNS      string
	controllerSts *appsv1.StatefulSet

	// This run
	ns string
}

var env environment

// sweepNames are volumes that a spec may leave behind without a PV, such as a
// restore whose PVC was deleted before it was done.
var sweepNames = map[string]bool{}

func TestLive(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "khyperv-csi live suite")
}

// The specs live in one ordered container, so they run in the order of the
// tests in live-testing.md. ContinueOnFailure keeps a failure from skipping
// the specs after it.
var _ = Describe("Live", Ordered, ContinueOnFailure, func() {
	installSpecs()
	apiSpecs()
	topologySpecs()
	provisionSpecs()
	expandSpecs()
	missingSpecs()
	outageSpecs()
	snapshotSpecs()
	sanitySpecs()
})

var _ = BeforeSuite(func(ctx SpecContext) {
	Expect(*flagCred).NotTo(BeEmpty(), "--cred is required")

	discoverCluster(ctx)
	discoverService(ctx)
	discoverHost()
	createRunNamespace(ctx)
}, NodeTimeout(5*time.Minute))

var _ = AfterSuite(func(ctx SpecContext) {
	if *flagKeep {
		GinkgoWriter.Printf("--keep: leaving namespace %s and its volumes\n", env.ns)
		closeHost()
		return
	}

	// Without the run's namespace there is nothing of the run's to remove,
	// and an empty prefix would match every volume in the store.
	if env.ns != "" {
		deleteNamespace(ctx, env.ns)
		sweepVolumes(ctx)
	}

	closeHost()
}, NodeTimeout(10*time.Minute))

func discoverCluster(ctx context.Context) {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	rules.ExplicitPath = *flagKubeconfig

	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, &clientcmd.ConfigOverrides{}).ClientConfig()
	Expect(err).NotTo(HaveOccurred(), "loading the kubeconfig")

	env.restConfig = cfg
	env.kube, err = kubernetes.NewForConfig(cfg)
	Expect(err).NotTo(HaveOccurred())
	env.dyn, err = dynamic.NewForConfig(cfg)
	Expect(err).NotTo(HaveOccurred())

	nodes, err := env.kube.CoreV1().Nodes().List(ctx, metav1.ListOptions{LabelSelector: topologyKey})
	Expect(err).NotTo(HaveOccurred(), "listing nodes: is the cluster reachable?")
	Expect(nodes.Items).NotTo(BeEmpty(), "no node has the %s label: is the chart installed?", topologyKey)

	for i := range nodes.Items {
		n := &nodes.Items[i]
		host := n.Labels[topologyKey]
		if env.hostLabel == "" {
			env.hostLabel = host
		}
		Expect(host).To(Equal(env.hostLabel), "node %s has another Hyper-V host", n.Name)
	}

	env.hostName = env.hostLabel

	if *flagHost != "" {
		env.hostName = *flagHost
	}

	env.driverNS = *flagNamespace
}

// discoverService reads the service URL, API key and CA from the controller
// StatefulSet, so that no chart name is hard-coded.
func discoverService(ctx context.Context) {
	sets, err := env.kube.AppsV1().StatefulSets(env.driverNS).List(ctx, metav1.ListOptions{})
	Expect(err).NotTo(HaveOccurred())

	for i := range sets.Items {
		if pluginContainerOf(&sets.Items[i].Spec.Template.Spec) != nil {
			env.controllerSts = &sets.Items[i]
		}
	}
	Expect(env.controllerSts).NotTo(BeNil(), "no controller StatefulSet in namespace %s", env.driverNS)

	pod, err := env.kube.CoreV1().Pods(env.driverNS).Get(ctx, controllerPodName(), metav1.GetOptions{})
	Expect(err).NotTo(HaveOccurred())
	Expect(podReady(pod)).To(BeTrue(), "the controller pod %s is not ready", pod.Name)

	podSpec := &env.controllerSts.Spec.Template.Spec
	plugin := pluginContainerOf(podSpec)

	for i := range plugin.Env {
		e := &plugin.Env[i]
		switch e.Name {
		case "URL":
			env.serviceURL = strings.TrimSuffix(e.Value, "/")
		case "API_KEY":
			Expect(e.ValueFrom).NotTo(BeNil())
			Expect(e.ValueFrom.SecretKeyRef).NotTo(BeNil())
			env.apiKey = secretValue(ctx, e.ValueFrom.SecretKeyRef.Name, e.ValueFrom.SecretKeyRef.Key)
		}
	}
	Expect(env.serviceURL).NotTo(BeEmpty(), "the plugin has no URL")
	Expect(env.apiKey).NotTo(BeEmpty(), "the plugin has no API key")

	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	for i := range podSpec.Volumes {
		v := &podSpec.Volumes[i]
		if v.Name == "ca-cert" && v.Secret != nil {
			pool := x509.NewCertPool()
			Expect(pool.AppendCertsFromPEM([]byte(secretValue(ctx, v.Secret.SecretName, "ca.crt")))).To(BeTrue(), "bad CA certificate")
			tlsConfig.RootCAs = pool
		}
	}

	env.httpClient = &http.Client{
		Timeout:   2 * time.Minute,
		Transport: &http.Transport{TLSClientConfig: tlsConfig},
	}

	logger := logrus.New()
	logger.Out = GinkgoWriter
	env.hv, err = hyperv.NewClient(env.serviceURL, env.httpClient, env.apiKey, logger.WithField("client", "live"))
	Expect(err).NotTo(HaveOccurred())

	_, err = env.hv.HealthCheck(ctx)
	Expect(err).NotTo(HaveOccurred(), "the service at %s doesn't answer", env.serviceURL)
}

var directoryArg = regexp.MustCompile(`--directory\s+(?:"([^"]+)"|(\S+))`)

func discoverHost() {
	var err error
	env.host, err = newHostSession(*flagCred, env.hostName)
	Expect(err).NotTo(HaveOccurred(), "opening a PowerShell session to %s", env.hostName)

	svc, err := hostOne[struct {
		PathName string
		State    string
	}](env.host, `Get-CimInstance Win32_Service -Filter "Name='`+serviceName+`'" | Select-Object PathName, State`, nil)
	Expect(err).NotTo(HaveOccurred(), "service %s not found on %s", serviceName, env.hostName)
	Expect(svc.State).To(Equal("Running"))

	env.servicePath = svc.PathName
	exe := svc.PathName
	if strings.HasPrefix(exe, `"`) {
		exe = exe[1 : strings.Index(exe[1:], `"`)+1]
	} else {
		exe = strings.Fields(exe)[0]
	}
	env.serviceDir = exe[:strings.LastIndex(exe, `\`)]

	if m := directoryArg.FindStringSubmatch(svc.PathName); m != nil {
		env.pvStore = m[1] + m[2]
	} else {
		// The service chose the folder: the one on the drive with the most
		// free space. Find which drive has it.
		env.pvStore, err = hostOne[string](env.host, `
Get-PSDrive -PSProvider FileSystem |
    ForEach-Object { Join-Path $_.Root 'Kubernetes Persistent Volumes' } |
    Where-Object { Test-Path -LiteralPath $_ } |
    Select-Object -First 1`, nil)
		Expect(err).NotTo(HaveOccurred(), "finding the PV store")
	}
	Expect(env.pvStore).NotTo(BeEmpty())

	GinkgoWriter.Printf("host %s, service %s, PV store %s\n", env.hostName, env.serviceURL, env.pvStore)
}

func closeHost() {
	if env.host != nil {
		env.host.close()
	}
}

func createRunNamespace(ctx context.Context) {
	env.ns = "hvlive-" + rand.String(5)
	_, err := env.kube.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: env.ns},
	}, metav1.CreateOptions{})
	Expect(err).NotTo(HaveOccurred())
	GinkgoWriter.Printf("namespace %s\n", env.ns)
}

func deleteNamespace(ctx context.Context, name string) {
	err := env.kube.CoreV1().Namespaces().Delete(ctx, name, metav1.DeleteOptions{})
	if apierrors.IsNotFound(err) {
		return
	}
	Expect(err).NotTo(HaveOccurred())

	Eventually(func() bool {
		_, err := env.kube.CoreV1().Namespaces().Get(ctx, name, metav1.GetOptions{})
		return apierrors.IsNotFound(err)
	}).WithContext(ctx).WithTimeout(5*time.Minute).WithPolling(5*time.Second).Should(BeTrue(), "namespace %s still exists", name)
}

// sweepVolumes deletes what this run left in the PV store: volumes made
// through REST under the run's prefix, and csi-sanity's clones, which it
// never gets an ID for. A PV deleted with the namespace takes up to a
// minute to go, while its disk detaches.
func sweepVolumes(ctx context.Context) {
	Eventually(func() ([]string, error) {
		left, err := runVolumes(ctx)
		if err != nil {
			return nil, err
		}

		var errs []error
		for id, name := range left {
			if strings.HasPrefix(name, env.ns) || strings.HasPrefix(name, sanityNamePrefix) || sweepNames[name] {
				errs = append(errs, env.hv.DeleteVolume(ctx, id))
			}
		}
		if errDelete := errors.Join(errs...); errDelete != nil {
			GinkgoWriter.Printf("sweep: %v\n", errDelete)
		}

		left, err = runVolumes(ctx)
		names := make([]string, 0, len(left))
		for _, n := range left {
			names = append(names, n)
		}
		return names, err
	}).WithContext(ctx).WithTimeout(5*time.Minute).WithPolling(10*time.Second).Should(BeEmpty(), "volumes left in the PV store")
}

// runVolumes lists the volumes that belong to this run, by ID: those named
// with the run's prefix, csi-sanity's, and the PVs of the run's namespace.
func runVolumes(ctx context.Context) (map[string]string, error) {
	if env.ns == "" {
		return nil, errors.New("the run has no namespace")
	}

	vols, err := env.hv.ListVolumes(ctx, 0, "")
	if err != nil {
		return nil, err
	}

	pvs, err := env.kube.CoreV1().PersistentVolumes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}

	ours := map[string]bool{}
	for name := range sweepNames {
		ours[name] = true
	}
	for i := range pvs.Items {
		pv := &pvs.Items[i]
		if pv.Spec.ClaimRef != nil && pv.Spec.ClaimRef.Namespace == env.ns {
			ours[pv.Name] = true
		}
	}

	left := map[string]string{}
	for _, v := range vols.Volumes {
		if strings.HasPrefix(v.Name, env.ns) || strings.HasPrefix(v.Name, sanityNamePrefix) || ours[v.Name] {
			left[v.DiskIdentifier] = v.Name
		}
	}
	return left, nil
}

func pluginContainerOf(spec *corev1.PodSpec) *corev1.Container {
	for i := range spec.Containers {
		if spec.Containers[i].Name == pluginContainer {
			return &spec.Containers[i]
		}
	}
	return nil
}

func controllerPodName() string {
	return env.controllerSts.Name + "-0"
}

func secretValue(ctx context.Context, name, key string) string {
	s, err := env.kube.CoreV1().Secrets(env.driverNS).Get(ctx, name, metav1.GetOptions{})
	Expect(err).NotTo(HaveOccurred(), "reading Secret %s", name)
	v, ok := s.Data[key]
	Expect(ok).To(BeTrue(), "Secret %s has no %s", name, key)
	return string(v)
}

func podReady(pod *corev1.Pod) bool {
	for _, c := range pod.Status.Conditions {
		if c.Type == corev1.PodReady {
			return c.Status == corev1.ConditionTrue
		}
	}
	return false
}

// fmtErr makes an error message from a status and body.
func fmtErr(status int, body string) string {
	return fmt.Sprintf("HTTP %d: %s", status, body)
}
