package kubernetes

import (
	"context"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/tools/clientcmd"
)

const fqdn = "aks-x.hcp.westeurope.azmk8s.io"

func kubeconfig(server, user string) []byte {
	return []byte(`{"apiVersion":"v1","kind":"Config","current-context":"c","clusters":[{"name":"k","cluster":{"server":"` + server + `","certificate-authority-data":"Y2E="}}],
		"contexts":[{"name":"c","context":{"cluster":"k","user":"u"}}],"users":[{"name":"u","user":` + user + `}]}`)
}

func TestParseEndpoint(t *testing.T) {
	ep, err := ParseEndpoint(kubeconfig("https://"+fqdn+":443", `{}`), fqdn)
	if err != nil || string(ep.CA) != "ca" {
		t.Fatalf("%+v %v", ep, err)
	}
	for name, raw := range map[string][]byte{
		"other cluster":      kubeconfig("https://prod.hcp.westeurope.azmk8s.io:443", `{}`),
		"plain http":         kubeconfig("http://"+fqdn, `{}`),
		"static credentials": kubeconfig("https://"+fqdn, `{"token":"abc"}`),
	} {
		if _, err := ParseEndpoint(raw, fqdn); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := ParseEndpoint(kubeconfig("https://"+fqdn, `{}`), ""); err == nil {
		t.Error("missing FQDN accepted")
	}
}

func TestLearnerKubeconfigHasNoCredentials(t *testing.T) {
	raw, err := LearnerKubeconfig(Endpoint{Server: "https://" + fqdn, CA: []byte("ca")}, "abcdefgh23", "akslab-app", "tenant", "server")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := clientcmd.Load(raw)
	if err != nil {
		t.Fatal(err)
	}
	u := cfg.AuthInfos["akslab-abcdefgh23"]
	if u.Token != "" || u.Exec == nil || u.Exec.Command != "kubelogin" || cfg.Contexts[cfg.CurrentContext].Namespace != "akslab-app" {
		t.Fatalf("%+v", u)
	}
	if _, err := ParseEndpoint(raw, fqdn); err != nil {
		t.Fatal(err)
	}
}

func TestRender(t *testing.T) {
	out, err := Render([]byte("image: ${image.a}"), map[string]string{"image.a": "x@sha256:1"})
	if err != nil || string(out) != "image: x@sha256:1" {
		t.Fatalf("%s %v", out, err)
	}
	if _, err := Render([]byte("${secret}"), nil); err == nil {
		t.Fatal("unknown placeholder accepted")
	}
}

func TestDecodeRestrictsKindsAndNamespaces(t *testing.T) {
	for name, m := range map[string]string{
		"cluster role":    "apiVersion: rbac.authorization.k8s.io/v1\nkind: ClusterRole\nmetadata: {name: x}",
		"secret":          "apiVersion: v1\nkind: Secret\nmetadata: {name: x, namespace: akslab-app}",
		"other namespace": "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: x, namespace: kube-system}",
		"no namespace":    "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: x}",
		"foreign ns":      "apiVersion: v1\nkind: Namespace\nmetadata: {name: default}",
	} {
		if _, err := Decode([]byte(m), "akslab-app"); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestClassifyPullError(t *testing.T) {
	for message, want := range map[string]PullStatus{
		`failed to pull and unpack image "x.azurecr.io/inventory/api@sha256:1": failed to resolve reference: failed to authorize: failed to fetch anonymous token: unexpected status from GET request to https://x.azurecr.io/oauth2/token: 401 Unauthorized`: PullUnauthorized,
		`failed to resolve reference "x": pull access denied, repository does not exist or may require authorization: server message: insufficient_scope: authorization failed`:                                                                               PullUnauthorized,
		`rpc error: code = NotFound desc = failed to pull and unpack image "x": failed to resolve reference "x": x: not found`:                                                                                                                                PullMissing,
		`failed to do request: Head "https://x.azurecr.io/v2/": dial tcp: lookup x.azurecr.io: no such host, failed`:                                                                                                                                          PullOther,
		`failed to do request: net/http: TLS handshake timeout`: PullOther,
		`Back-off pulling image "x"`:                            PullUnknown,
	} {
		if got := ClassifyPullError(message); got != want {
			t.Errorf("%q: got %d, want %d", message, got, want)
		}
	}
}

func TestPullFailureUsesEvents(t *testing.T) {
	labels := map[string]string{"app": "a"}
	pod := func(name string) *corev1.Pod {
		return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "n", Labels: labels}, Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{
			{State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "ImagePullBackOff", Message: `Back-off pulling image "x"`}}}}}}
	}
	event := func(name string) *corev1.Event {
		return &corev1.Event{ObjectMeta: metav1.ObjectMeta{Name: "e-" + name, Namespace: "n"}, InvolvedObject: corev1.ObjectReference{Name: name}, Reason: "Failed", Message: "Failed to pull image: 401 Unauthorized"}
	}
	dep := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "d", Namespace: "n"}, Spec: appsv1.DeploymentSpec{Selector: &metav1.LabelSelector{MatchLabels: labels}}}
	got, msg, err := PullFailure(context.Background(), fake.NewClientset(dep, pod("a"), pod("b"), event("a"), event("b")), "n", "d")
	if err != nil || got != PullUnauthorized || !strings.Contains(msg, "401") {
		t.Fatalf("%v %q %v", got, msg, err)
	}
	if got, _, _ := PullFailure(context.Background(), fake.NewClientset(dep, pod("a"), pod("b"), event("a")), "n", "d"); got != PullUnknown {
		t.Fatal("disagreeing Pods must not give a verdict")
	}
}

func TestWaitForNodesIsBounded(t *testing.T) {
	PollInterval = time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	err := WaitForNodes(ctx, fake.NewClientset(), 2)
	if err == nil || !strings.Contains(err.Error(), "0 of 2") {
		t.Fatal(err)
	}
}
