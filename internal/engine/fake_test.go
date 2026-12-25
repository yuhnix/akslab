package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	k8s "k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	akslab "github.com/yuhnix/akslab"
	"github.com/yuhnix/akslab/internal/azure"
	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/config"
	"github.com/yuhnix/akslab/internal/kubernetes"
	"github.com/yuhnix/akslab/internal/pricing"
	"github.com/yuhnix/akslab/internal/providers"
	"github.com/yuhnix/akslab/internal/registry"
	"github.com/yuhnix/akslab/internal/safety"
	"github.com/yuhnix/akslab/internal/store"
)

const (
	sub     = "00000000-0000-0000-0000-000000000001"
	tenant  = "00000000-0000-0000-0000-000000000002"
	kubelet = "00000000-0000-0000-0000-00000000000a"
	janitor = "00000000-0000-0000-0000-00000000000b"
	fqdn    = "aks.hcp.westeurope.azmk8s.io"
)

// world is a simulated subscription. Deleting a group takes two reads to finish.
type world struct {
	mu            sync.Mutex
	groups        map[string]*azure.ResourceGroup
	deleting      map[string]int
	grants        []azure.Grant
	missing       []string
	quota         int
	providerState string
	stuck         bool // deletion never finishes
	nodeSurvives  bool // AKS forgets its node group
	adminEnabled  bool
	private       bool   // the API server is private
	unbuilt       bool   // the learner has no cluster yet
	vmProbe       string // what the management VM reports
	purgeErr      error
	reg           *registry.Memory
	order         []string // observable order of Azure writes
}

func (w *world) log(format string, args ...any) {
	w.order = append(w.order, fmt.Sprintf(format, args...))
}

func (w *world) Whoami(context.Context) (azure.Principal, error) {
	return azure.Principal{ObjectID: "00000000-0000-0000-0000-00000000000c", Type: "User", TenantID: tenant}, nil
}
func (w *world) GetSubscription(context.Context) (azure.Subscription, error) {
	return azure.Subscription{ID: sub, TenantID: tenant, Name: "lab", State: "Enabled"}, nil
}
func (w *world) ProviderState(context.Context, string) (string, error) { return w.providerState, nil }
func (w *world) MissingActions(context.Context, []string) ([]string, error) {
	return w.missing, nil
}
func (w *world) VMSku(_ context.Context, _, name string) (*azure.SkuInfo, error) {
	vcpus := 4
	if strings.Contains(name, "_D2") {
		vcpus = 2
	}
	return &azure.SkuInfo{Name: name, Family: "f", VCPUs: vcpus}, nil
}
func (w *world) ComputeQuota(context.Context, string, string) (azure.Quota, azure.Quota, error) {
	return azure.Quota{Name: "f", Limit: w.quota}, azure.Quota{Name: "cores", Limit: w.quota}, nil
}
func (w *world) KubernetesVersion(_ context.Context, _ string, previousMinor bool) (string, error) {
	if previousMinor {
		return "1.33", nil
	}
	return "1.34", nil
}
func (w *world) DefenderForContainers(context.Context) (bool, error) { return true, nil }
func (w *world) Read(ctx context.Context, path, _ string, out any) error {
	switch {
	case strings.HasSuffix(path, "/resourcegroups"):
		var all []*azure.ResourceGroup
		for _, g := range w.groups {
			all = append(all, g)
		}
		raw, err := json.Marshal(map[string]any{"value": all})
		if err != nil {
			return err
		}
		return json.Unmarshal(raw, out)
	case strings.HasSuffix(path, "/resources"):
		return nil // an empty group
	}
	k, err := w.GetCluster(ctx, path)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(k)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}
func (w *world) RunShell(context.Context, string, string) (string, error) {
	w.log("probe from VM")
	return w.vmProbe, nil
}
func (w *world) PutVaultSecret(_ context.Context, _, name, _ string) error {
	w.log("store secret %s", name)
	return nil
}
func (w *world) PurgeVault(_ context.Context, _, name, group string) error {
	w.log("purge %s of %s", strings.TrimRight(name, "abcdefghijklmnopqrstuvwxyz0123456789"), kind(group[strings.LastIndex(group, "/")+1:]))
	return w.purgeErr
}

func (w *world) GetResourceGroup(_ context.Context, name string) (*azure.ResourceGroup, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if n, ok := w.deleting[name]; ok && !w.stuck {
		if n == 0 {
			delete(w.groups, name)
			delete(w.deleting, name)
			if !w.nodeSurvives {
				delete(w.groups, name+"-nodes")
			}
		} else {
			w.deleting[name]--
		}
	}
	g, ok := w.groups[name]
	if !ok {
		return nil, &azure.Error{Status: 404, Code: "ResourceGroupNotFound"}
	}
	return g, nil
}

func (w *world) CreateResourceGroup(_ context.Context, name, _ string, tags map[string]string) error {
	w.log("create %s", kind(name))
	w.groups[name] = &azure.ResourceGroup{Name: name, Tags: tags}
	return nil
}

func (w *world) DeleteResourceGroup(_ context.Context, name string) error {
	w.log("delete %s", kind(name))
	w.deleting[name] = 1
	return nil
}

func (w *world) ListSessionResources(context.Context, string) ([]azure.GenericResource, error) {
	return nil, nil
}
func (w *world) CancelDeployments(context.Context, string) error { return nil }
func (w *world) AssignRole(_ context.Context, scope, role, principal, _, _, _ string) error {
	if principal != janitor || role != azure.RoleContributor {
		return errors.New("unexpected role assignment")
	}
	w.log("authorize janitor on %s", kind(scope[strings.LastIndex(scope, "/")+1:]))
	return nil
}

func kind(name string) string {
	switch {
	case strings.HasSuffix(name, "-nodes"):
		return "node group"
	case name == safety.ControlResourceGroup:
		return "control group"
	}
	return "session group"
}

func (w *world) GetCluster(_ context.Context, id string) (*azure.Cluster, error) {
	if w.unbuilt {
		return nil, &azure.Error{Status: 404, Code: "ResourceNotFound"}
	}
	group := strings.Split(id, "/")[4]
	raw := fmt.Sprintf(`{"id":%q,"properties":{"provisioningState":"Succeeded","fqdn":%[2]q,"privateFQDN":%[2]q,"nodeResourceGroup":%[3]q,"disableLocalAccounts":true,"apiServerAccessProfile":{"enablePrivateCluster":%[4]t},"identityProfile":{"kubeletidentity":{"objectId":%[5]q}}}}`, id, fqdn, group+"-nodes", w.private, kubelet)
	var c azure.Cluster
	return &c, json.Unmarshal([]byte(raw), &c)
}

func (w *world) UserKubeconfig(context.Context, string) ([]byte, error) {
	return []byte(`{"apiVersion":"v1","kind":"Config","current-context":"c","clusters":[{"name":"k","cluster":{"server":"https://` + fqdn + `:443","certificate-authority-data":"Y2E="}}],"contexts":[{"name":"c","context":{"cluster":"k","user":"u"}}],"users":[{"name":"u","user":{}}]}`), nil
}
func (w *world) KubernetesToken(context.Context) (string, error) { return "t", nil }

func (w *world) GetRegistry(_ context.Context, id string) (*azure.Registry, error) {
	r := &azure.Registry{ID: id, Name: "acr"}
	r.Properties.LoginServer, r.Properties.AdminUserEnabled = "acr.azurecr.io", w.adminEnabled
	return r, nil
}
func (w *world) ListRegistryTokens(context.Context, string) ([]string, error) { return nil, nil }
func (w *world) EffectiveGrants(context.Context, string, string) ([]azure.Grant, bool, error) {
	return w.grants, true, nil
}
func (w *world) ImportImage(context.Context, string, string, string, string) error {
	w.log("import image")
	return nil
}
func (w *world) VerifyImage(context.Context, string, string, string) error { return nil }

func (w *world) PublishRunbook(_ context.Context, _, _, _, _ string, _ []byte, params map[string]string) error {
	w.log("publish %s", params["Mode"])
	return nil
}
func (w *world) RunRunbook(_ context.Context, _, _ string, params map[string]string) (string, error) {
	w.log("run %s", params["Mode"])
	if w.reg.Beat == nil {
		w.reg.Beat = &registry.Heartbeat{}
	}
	w.reg.Beat.RunbookVersion = params["RunbookVersion"]
	if params["Mode"] == "DryRun" {
		w.reg.Beat.LastDryRunAt = time.Now()
	} else {
		w.reg.Beat.LastSweepAt = time.Now()
	}
	return "", nil
}
func (w *world) RemoveSubscriptionRole(context.Context, string, string) error {
	w.log("remove role")
	return nil
}
func (w *world) RemoveBudget(context.Context, string) error { return nil }

// backend is a simulated provisioner.
type backend struct {
	w        *world
	planErr  error
	applyErr error
	onApply  func()
	mutate   func(map[string]any)
	destroys int
}

func (b *backend) Preflight(context.Context) error { return nil }
func (b *backend) Plan(context.Context, providers.Request) (providers.PlanSummary, error) {
	b.w.log("plan")
	return providers.PlanSummary{Creates: []string{"aks", "acr"}}, b.planErr
}

func (b *backend) Apply(ctx context.Context, req providers.Request) (json.RawMessage, error) {
	b.w.log("apply")
	if b.onApply != nil {
		b.onApply()
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if b.applyErr != nil {
		return nil, b.applyErr
	}
	in := req.Inputs
	if req.Policy.AllowSubscriptionScope {
		control := safety.ResourceGroupID(sub, req.ResourceGroup)
		return json.Marshal(map[string]any{"schemaVersion": 1, "subscriptionId": sub, "tenantId": tenant, "resourceGroupName": req.ResourceGroup,
			"automationAccountId": control + "/providers/Microsoft.Automation/automationAccounts/aa", "runtimeEnvironmentName": "e", "scheduleName": "s", "janitorPrincipalId": janitor,
			"storageAccountId": control + "/providers/Microsoft.Storage/storageAccounts/" + in["storageAccountName"].(string), "tableEndpoint": "https://x.table.core.windows.net/", "tableName": "akslabsessions"})
	}
	rg, node := in["resourceGroupName"].(string), in["nodeResourceGroupName"].(string)
	scope := safety.ResourceGroupID(sub, rg)
	cluster := scope + "/providers/Microsoft.ContainerService/managedClusters/aks"
	b.w.groups[node] = &azure.ResourceGroup{Name: node, ManagedBy: cluster}
	out := map[string]any{"schemaVersion": 1, "sessionId": in["sessionId"], "subscriptionId": sub, "tenantId": tenant, "resourceGroupName": rg, "nodeResourceGroupName": node,
		"aks":       map[string]any{"resourceId": cluster, "name": "aks", "kubeletObjectId": kubelet},
		"resources": map[string]any{"acr": map[string]any{"resourceId": scope + "/providers/Microsoft.ContainerRegistry/registries/acr12", "name": "acr12", "loginServer": "acr.azurecr.io"}}}
	if b.mutate != nil {
		b.mutate(out)
	}
	return json.Marshal(out)
}

func (b *backend) Destroy(_ context.Context, req providers.Request) error {
	for name, v := range req.Inputs { // Terraform validates every variable again
		if v == "" {
			return fmt.Errorf("input %s is empty", name)
		}
	}
	b.destroys++
	return nil
}

type flatPrices struct{ price float64 }

func (f flatPrices) Prices(_ context.Context, currency, filter string) ([]pricing.Price, time.Time, error) {
	var out []pricing.Price
	for _, unit := range []string{"1 Hour", "1 Minute", "1/Day", "1/Month", "1 GB", "1 GB/Month"} {
		out = append(out, pricing.Price{CurrencyCode: currency, Type: "Consumption", UnitOfMeasure: unit, RetailPrice: f.price, MeterID: unit})
	}
	return out, time.Now(), nil
}

// cluster simulates kubelets: Pods fail to pull until the kubelet has a grant.
func cluster(w *world) *fake.Clientset {
	node := func(name string) *corev1.Node {
		return &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: name}, Status: corev1.NodeStatus{Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}}}}
	}
	status := func(image string) corev1.PodStatus {
		for _, g := range w.grants {
			if g.GivesPull() {
				return corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{ImageID: image, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}}}}
			}
		}
		return corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "ErrImagePull", Message: "failed to authorize: 401 Unauthorized"}}}}}
	}
	c := fake.NewClientset(node("a"), node("b"))
	c.PrependReactor("list", "pods", func(a k8stesting.Action) (bool, runtime.Object, error) {
		return true, &corev1.PodList{Items: []corev1.Pod{{ObjectMeta: metav1.ObjectMeta{Name: "p", Namespace: a.GetNamespace(), Labels: map[string]string{"app.kubernetes.io/name": "inventory-api"}}, Status: status("x")}}}, nil
	})
	c.PrependReactor("create", "pods", func(a k8stesting.Action) (bool, runtime.Object, error) {
		pod := a.(k8stesting.CreateAction).GetObject().(*corev1.Pod)
		pod.Status = status(pod.Spec.Containers[0].Image)
		return false, nil, nil
	})
	return c
}

type rig struct {
	*Engine
	w       *world
	backend *backend
	reg     *registry.Memory
	kube    *fake.Clientset
	said    []string
	clock   time.Time
}

func newRig(t *testing.T) *rig {
	t.Helper()
	kubernetes.PollInterval = time.Millisecond
	lookPath = func(name string) (string, error) { return "/bin/" + name, nil }
	cat, err := catalog.Load(akslab.Assets)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reg := registry.NewMemory()
	w := &world{groups: map[string]*azure.ResourceGroup{}, deleting: map[string]int{}, quota: 100, providerState: "Registered", reg: reg}
	b := &backend{w: w}
	r := &rig{w: w, backend: b, reg: reg, kube: cluster(w), clock: time.Now()}
	_, runbook, err := Runbook(akslab.Assets)
	if err != nil {
		t.Fatal(err)
	}
	reg.Beat = &registry.Heartbeat{LastSweepAt: r.clock, LastDryRunAt: r.clock, RunbookVersion: runbook}
	cfg := config.Default(sub, tenant, "westeurope")
	cfg.Bootstrap = config.Bootstrap{Backend: "bicep", Location: "westeurope", TableEndpoint: "https://x", JanitorPrincipalID: janitor}
	r.Engine = &Engine{
		Config: cfg, Catalog: cat, Assets: akslab.Assets, Store: st, Cloud: w, Registry: reg, Prices: flatPrices{0.1},
		Provisioners: map[string]providers.Provisioner{"terraform": b, "bicep": b},
		Report:       func(m string) { r.said = append(r.said, m) }, Poll: time.Millisecond,
		Now:          func() time.Time { return r.clock },
		ConnectKube:  func(kubernetes.Endpoint, kubernetes.TokenFunc) (k8s.Interface, error) { return r.kube, nil },
		OpenRegistry: func(config.Bootstrap) (registry.Registry, error) { return reg, nil },
	}
	return r
}

func (r *rig) scenario(t *testing.T) *catalog.Scenario {
	t.Helper()
	sc, err := r.Catalog.Get("aks-001")
	if err != nil {
		t.Fatal(err)
	}
	return sc
}
