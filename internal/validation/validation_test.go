package validation

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	akslab "github.com/yuhnix/akslab"
	"github.com/yuhnix/akslab/internal/azure"
	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/kubernetes"
	"github.com/yuhnix/akslab/internal/schema"
	"github.com/yuhnix/akslab/internal/session"
)

const (
	rgID    = "/subscriptions/00000000-0000-0000-0000-000000000001/resourceGroups/rg-akslab-abcdefgh23"
	acrID   = rgID + "/providers/Microsoft.ContainerRegistry/registries/acr"
	ns      = "akslab-app"
	refused = "failed to authorize: failed to fetch anonymous token: unexpected status: 401 Unauthorized"
)

func init() { kubernetes.PollInterval = time.Millisecond }

func role(name, scope string, actions ...string) azure.Grant {
	return azure.Grant{RoleName: name, Scope: scope, Permissions: []azure.Permissions{{Actions: actions}}}
}

var acrPull = role("AcrPull", acrID, "Microsoft.ContainerRegistry/registries/pull/read")

// lab simulates one session. Mutations describe what the learner did.
type lab struct {
	registry azure.Registry
	tokens   []string
	grants   []azure.Grant
	azureErr error

	image       string
	replicas    int32
	podSecrets  []corev1.LocalObjectReference
	saSecrets   []corev1.LocalObjectReference
	secrets     []runtime.Object
	probeStalls bool
}

func (l *lab) GetRegistry(context.Context, string) (*azure.Registry, error) {
	return &l.registry, l.azureErr
}
func (l *lab) ListRegistryTokens(context.Context, string) ([]string, error) {
	return l.tokens, l.azureErr
}
func (l *lab) EffectiveGrants(context.Context, string, string) ([]azure.Grant, bool, error) {
	return l.grants, true, l.azureErr
}

func (l *lab) Read(context.Context, string, string, any) error { return azure.ErrNotFound }
func (l *lab) RunShell(context.Context, string, string) (string, error) {
	return "", errors.New("no VM")
}

func (l *lab) canPull() bool {
	for _, g := range l.grants {
		if g.GivesPull() {
			return true
		}
	}
	return l.registry.Properties.AnonymousPull || len(l.podSecrets)+len(l.saSecrets) > 0
}

func podStatus(ok bool, image string) corev1.PodStatus {
	if ok {
		return corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{ImageID: image, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}}}}
	}
	return corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "ErrImagePull", Message: refused}}}}}
}

func scenario(t *testing.T) *catalog.Scenario {
	t.Helper()
	c, err := catalog.Load(akslab.Assets)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := c.Get("aks-001")
	return s
}

func run(t *testing.T, mutate func(*lab)) (Report, *fake.Clientset) {
	t.Helper()
	sc := scenario(t)
	img, _ := sc.Image("inventory")
	l := &lab{image: img.PrivateRef("acr.azurecr.io"), replicas: 2}
	mutate(l)

	meta := metav1.ObjectMeta{Name: "inventory-api", Namespace: ns, Generation: 1}
	labels := map[string]string{"app": "inventory"}
	ready := int32(0)
	if l.canPull() || !strings.HasPrefix(l.image, "acr.azurecr.io") {
		ready = l.replicas
	}
	objects := append([]runtime.Object{
		&corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: "inventory-api", Namespace: ns}, ImagePullSecrets: l.saSecrets},
		&appsv1.Deployment{ObjectMeta: meta, Spec: appsv1.DeploymentSpec{Replicas: &l.replicas, Selector: &metav1.LabelSelector{MatchLabels: labels},
			Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{ServiceAccountName: "inventory-api", ImagePullSecrets: l.podSecrets, Containers: []corev1.Container{{Name: "api", Image: l.image}}}}},
			Status: appsv1.DeploymentStatus{ObservedGeneration: 1, ReadyReplicas: ready, UpdatedReplicas: l.replicas}},
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "p1", Namespace: ns, Labels: labels}, Status: podStatus(ready > 0, l.image)},
	}, l.secrets...)
	kube := fake.NewClientset(objects...)
	// Behave like a kubelet for the probe Pod.
	kube.PrependReactor("create", "pods", func(a k8stesting.Action) (bool, runtime.Object, error) {
		pod := a.(k8stesting.CreateAction).GetObject().(*corev1.Pod)
		pod.Spec.ImagePullSecrets = l.saSecrets // admission injects these
		if !l.probeStalls {
			pod.Status = podStatus(l.canPull(), pod.Spec.Containers[0].Image)
		}
		return false, nil, nil
	})

	for i := range sc.Spec.Validation.Checks {
		if l.probeStalls {
			sc.Spec.Validation.Checks[i].Params.TimeoutSeconds = 0
		}
	}
	rep := Run(context.Background(), Target{Scenario: sc, Azure: l, Kube: kube, Outputs: session.Outputs{
		SessionID: "abcdefgh23", AKS: session.AKS{KubeletObjectID: "k"}, Resources: map[string]session.Resource{"acr": {ResourceID: acrID, Name: "acr", LoginServer: "acr.azurecr.io"}}}})
	raw, _ := json.Marshal(rep)
	if err := schema.ValidateJSON(schema.Report, raw); err != nil {
		t.Fatalf("report does not match its schema: %v", err)
	}
	pods, _ := kube.CoreV1().Pods(ns).List(context.Background(), metav1.ListOptions{LabelSelector: "akslab.io/pull-probe=true"})
	if len(pods.Items) != 0 {
		t.Error("the pull probe was not removed")
	}
	return rep, kube
}

func states(r Report) string {
	var out []string
	for _, c := range r.Checks {
		out = append(out, string(c.State))
	}
	return strings.Join(out, " ")
}

func TestScenarioOutcomes(t *testing.T) {
	dockerSecret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "acr-creds", Namespace: ns}, Type: corev1.SecretTypeDockerConfigJson, Data: map[string][]byte{".dockerconfigjson": []byte("supersecretvalue")}}
	for _, tc := range []struct {
		name   string
		mutate func(*lab)
		want   string // role, deployment, fresh pull, secure authentication
		score  int
	}{
		{"before repair", func(*lab) {}, "FAIL FAIL FAIL PASS", 15},
		{"reference repair", func(l *lab) { l.grants = []azure.Grant{acrPull} }, "PASS PASS PASS PASS", 100},
		{"equivalent custom role", func(l *lab) {
			l.grants = []azure.Grant{role("Puller", strings.ToLower(acrID), "Microsoft.ContainerRegistry/registries/pull/read")}
		}, "PASS PASS PASS PASS", 100},
		{"unrelated role is ignored", func(l *lab) {
			l.grants = []azure.Grant{acrPull, role("Metrics", rgID, "Microsoft.Insights/metrics/action")}
		}, "PASS PASS PASS PASS", 100},
		{"contributor on group", func(l *lab) { l.grants = []azure.Grant{role("Contributor", rgID, "*")} }, "FAIL PASS PASS FAIL", 55},
		{"reader on group", func(l *lab) { l.grants = []azure.Grant{role("Reader", rgID, "*/read")} }, "FAIL PASS PASS FAIL", 55},
		{"acrpull on group", func(l *lab) {
			g := acrPull
			g.Scope = rgID
			l.grants = []azure.Grant{g}
		}, "FAIL PASS PASS FAIL", 55},
		{"push rights as well", func(l *lab) {
			l.grants = []azure.Grant{acrPull, role("AcrPush", acrID, "Microsoft.ContainerRegistry/registries/pull/read", "Microsoft.ContainerRegistry/registries/push/write")}
		}, "FAIL PASS PASS FAIL", 55},
		{"admin user", func(l *lab) { l.grants = []azure.Grant{acrPull}; l.registry.Properties.AdminUserEnabled = true }, "PASS PASS PASS FAIL", 85},
		{"anonymous pull", func(l *lab) { l.registry.Properties.AnonymousPull = true }, "FAIL PASS PASS FAIL", 55},
		{"registry token", func(l *lab) { l.grants = []azure.Grant{acrPull}; l.tokens = []string{"t"} }, "PASS PASS PASS FAIL", 85},
		{"pull secret on deployment", func(l *lab) {
			l.podSecrets = []corev1.LocalObjectReference{{Name: "acr-creds"}}
			l.secrets = []runtime.Object{dockerSecret}
		}, "FAIL PASS PASS FAIL", 55},
		{"pull secret on service account", func(l *lab) { l.saSecrets = []corev1.LocalObjectReference{{Name: "acr-creds"}} }, "FAIL PASS FAIL FAIL", 25},
		{"public image", func(l *lab) { l.image = "mcr.microsoft.com/dotnet/samples:aspnetapp" }, "FAIL FAIL FAIL PASS", 15},
		{"scaled down", func(l *lab) { l.grants = []azure.Grant{acrPull}; l.replicas = 1 }, "PASS FAIL PASS PASS", 75},
		{"other role mode", func(l *lab) {
			l.grants = []azure.Grant{acrPull}
			l.registry.Properties.RoleAssignmentMode = "AbacRepositoryPermissions"
		}, "FAIL PASS PASS PASS", 70},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rep, _ := run(t, tc.mutate)
			if got := states(rep); got != tc.want || rep.Score != tc.score {
				t.Errorf("got %s %d, want %s %d", got, rep.Score, tc.want, tc.score)
			}
			if rep.Complete != (tc.score == 100) {
				t.Error("completion does not match the score")
			}
			raw, _ := json.Marshal(rep)
			if strings.Contains(string(raw), "supersecretvalue") {
				t.Error("secret value in report")
			}
		})
	}
}

func TestFeedbackBeforeRepairDoesNotSpoil(t *testing.T) {
	rep, _ := run(t, func(*lab) {})
	raw, _ := json.Marshal(rep)
	for _, spoiler := range []string{"AcrPull", "managed identity", "object ID", "az role"} {
		if strings.Contains(string(raw), spoiler) {
			t.Errorf("feedback mentions %q", spoiler)
		}
	}
}

// ERROR means "unknown" and must never count as FAIL or PASS.
func TestOperationalProblemsAreErrors(t *testing.T) {
	rep, _ := run(t, func(l *lab) { l.azureErr = &azure.Error{Status: 403, Code: "AuthorizationFailed"} })
	if rep.Checks[0].State != Error || rep.Checks[0].ErrorCategory != "authorization" || rep.Complete {
		t.Fatalf("%+v", rep.Checks[0])
	}
	rep, _ = run(t, func(l *lab) { l.grants = []azure.Grant{acrPull}; l.probeStalls = true })
	probe := rep.Checks[2]
	if probe.State != Error || probe.ErrorCategory != "timeout" || probe.Points != 0 || rep.Complete {
		t.Fatalf("%+v", probe)
	}
}

func TestDependenciesSkip(t *testing.T) {
	sc := scenario(t)
	sc.Spec.Validation.Checks[1].DependsOn = []string{"kubelet-registry-role"}
	r := runOne(context.Background(), Target{Scenario: sc}, sc.Spec.Validation.Checks[1], map[string]State{"kubelet-registry-role": Fail})
	if r.State != Skipped || r.Points != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestCategorize(t *testing.T) {
	if got := categorize(errors.New("x")); got != "internal" {
		t.Error(got)
	}
	if got := categorize(context.DeadlineExceeded); got != "timeout" {
		t.Error(got)
	}
}
