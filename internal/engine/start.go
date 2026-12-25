package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	k8s "k8s.io/client-go/kubernetes"

	"github.com/yuhnix/akslab/internal/azure"
	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/fault"
	"github.com/yuhnix/akslab/internal/kubernetes"
	"github.com/yuhnix/akslab/internal/pricing"
	"github.com/yuhnix/akslab/internal/providers"
	"github.com/yuhnix/akslab/internal/registry"
	"github.com/yuhnix/akslab/internal/safety"
	"github.com/yuhnix/akslab/internal/schema"
	"github.com/yuhnix/akslab/internal/session"
	"github.com/yuhnix/akslab/internal/store"
)

// LaunchPlan is everything the user must see before approving a session.
type LaunchPlan struct {
	Scenario          *catalog.Scenario
	Backend           string
	TTL               time.Duration
	Location          string
	VMSize            string
	KubernetesVersion string
	Subscription      azure.Subscription
	Operator          azure.Principal
	Estimate          *pricing.Estimate
	MonthSoFarEUR     float64
	OverSessionLimit  bool
	OverMonthlyBudget bool
	Findings          []Finding
}

// Estimate prices a scenario without touching the subscription.
func (e *Engine) Estimate(ctx context.Context, sc *catalog.Scenario, ttl time.Duration) (*pricing.Estimate, error) {
	profile, err := pricing.LoadProfile(e.Assets, sc.Spec.Pricing.Profile)
	if err != nil {
		return nil, err
	}
	pre := sc.Spec.Prerequisites
	values := map[string]string{
		"nodeVmSize": e.vmSize(sc), "nodeCount": strconv.Itoa(pre.MinimumSystemNodes),
		"smallVmSize": safety.SmallSize(e.vmSize(sc)), "smallNodeCount": strconv.Itoa(pre.AdditionalNodes),
	}
	for k, v := range sc.Spec.Pricing.Assumptions {
		values[k] = strconv.FormatFloat(v, 'f', -1, 64)
	}
	return pricing.Calculate(ctx, e.Prices, pricing.Request{Profile: profile, Region: e.Config.Location, Duration: ttl, Values: values, Currency: e.Config.Pricing.Currency, TaxRate: e.Config.Pricing.TaxRateEstimate})
}

// CheckPolicy validates a launch against the local safety settings.
func (e *Engine) CheckPolicy(sc *catalog.Scenario, backend string, ttl time.Duration) error {
	if !slices.Contains(sc.Spec.Backends, backend) || e.Provisioners[backend] == nil && !sc.Spec.StartsEmpty {
		return fmt.Errorf("backend %q is not available; choose %s", backend, strings.Join(sc.Spec.Backends, " or "))
	}
	profile, err := pricing.LoadProfile(e.Assets, sc.Spec.Pricing.Profile)
	if err != nil {
		return err
	}
	return e.Config.Policy().Check(safety.LaunchRequest{
		Region: e.Config.Location, VMSku: e.vmSize(sc), ScenarioSkus: sc.Spec.Prerequisites.ApprovedNodeSkus,
		TTL: ttl, ScenarioMaxTTL: time.Duration(sc.Spec.Limits.MaximumTTLMinutes) * time.Minute, Expensive: profile.Expensive,
	})
}

// PrepareStart runs every check and prices the session. It writes nothing.
func (e *Engine) PrepareStart(ctx context.Context, sc *catalog.Scenario, backend string, ttl time.Duration) (*LaunchPlan, error) {
	if err := e.CheckPolicy(sc, backend, ttl); err != nil {
		return nil, err
	}
	if err := e.noActiveSession(ctx, ""); err != nil {
		return nil, err
	}
	est, err := e.Estimate(ctx, sc, ttl)
	if err != nil {
		return nil, err
	}
	e.say("Checking tools, permissions, quota and the expiry service")
	p := &LaunchPlan{Scenario: sc, Backend: backend, TTL: ttl, Location: e.Config.Location, VMSize: e.vmSize(sc), Estimate: est}
	p.Findings = e.Doctor(ctx, sc, []string{backend})
	if err := Blockers(p.Findings); err != nil {
		return nil, err
	}
	if p.Subscription, err = e.Cloud.GetSubscription(ctx); err != nil {
		return nil, err
	}
	if p.Operator, err = e.Cloud.Whoami(ctx); err != nil {
		return nil, err
	}
	if p.KubernetesVersion, err = e.Cloud.KubernetesVersion(ctx, p.Location, sc.Spec.Prerequisites.KubernetesVersion == "previousMinor"); err != nil {
		return nil, err
	}
	if p.MonthSoFarEUR, err = e.Store.MonthEstimate(e.now()); err != nil {
		return nil, err
	}
	p.OverSessionLimit = est.Total > e.Config.Safety.MaxEstimatedSessionCost
	p.OverMonthlyBudget = p.MonthSoFarEUR+est.Total > e.Config.Safety.PlannedMonthlyBudgetEUR
	return p, nil
}

// noActiveSession checks this workstation and the cloud registry.
func (e *Engine) noActiveSession(ctx context.Context, self string) error {
	if s, err := e.Store.Active(); err == nil && s.ID != self {
		return fmt.Errorf("%w: %s is %s; run `akslab status` or `akslab destroy`", ErrActiveSession, s.ID, s.State)
	} else if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if e.Registry == nil {
		return nil // reported as a blocker by Doctor
	}
	open, err := e.Registry.ListOpen(ctx)
	if err != nil {
		return err
	}
	for _, r := range open {
		if r.SessionID != self {
			return fmt.Errorf("%w: %s is %s in the cloud registry; run `akslab cleanup --dry-run`", ErrActiveSession, r.SessionID, r.Phase)
		}
	}
	return nil
}

// Start provisions an approved plan. Any failure after registration triggers
// cleanup; the returned session shows how far that got.
func (e *Engine) Start(ctx context.Context, p *LaunchPlan) (*session.Session, error) {
	unlock, err := e.Store.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := e.noActiveSession(ctx, ""); err != nil {
		return nil, err
	}

	now := e.now().UTC().Truncate(time.Second)
	s := &session.Session{
		SchemaVersion: 1, ID: safety.NewSessionID(), Nonce: safety.NewNonce(), State: session.Planned,
		ScenarioID: p.Scenario.Metadata.ID, ScenarioVersion: p.Scenario.Metadata.Version, ScenarioHash: p.Scenario.Hash,
		Backend: p.Backend, SubscriptionID: e.Config.Safety.SubscriptionID, TenantID: e.Config.Safety.TenantID,
		Location: p.Location, NodeVMSize: p.VMSize, KubernetesVersion: p.KubernetesVersion, CreatedAt: now, ExpiresAt: now.Add(p.TTL), EstimatedCostEUR: p.Estimate.Total,
	}
	if err := e.Store.Save(s); err != nil {
		return nil, err
	}
	if err := e.register(ctx, s); err != nil {
		// Nothing exists in Azure yet, so the session can simply end here.
		return s, errors.Join(err, e.abandon(s, err.Error()))
	}

	work, cancel := context.WithDeadline(ctx, s.ExpiresAt)
	defer cancel()
	if err := e.provision(work, s, p); err != nil {
		return s, e.failAndClean(ctx, s, err)
	}
	return s, nil
}

// register writes the cloud record first and then checks for competitors, so two
// workstations can never both proceed.
func (e *Engine) register(ctx context.Context, s *session.Session) error {
	rec := &registry.Record{Identity: s.Identity(), ScenarioID: s.ScenarioID, Backend: s.Backend, Location: s.Location, Phase: registry.Registered, CreatedAt: s.CreatedAt, ExpiresAt: s.ExpiresAt}
	e.step(s, "Registering session %s with the expiry service", s.ID)
	if err := e.Registry.Insert(ctx, rec); err != nil {
		return err
	}
	if err := e.noActiveSession(ctx, s.ID); err != nil {
		rec.Phase = registry.Destroyed
		return errors.Join(err, e.Registry.Update(context.WithoutCancel(ctx), rec))
	}
	return nil
}

func (e *Engine) abandon(s *session.Session, reason string) error {
	return errors.Join(e.move(s, session.Destroying, reason), e.finish(s, reason))
}

func (e *Engine) provision(ctx context.Context, s *session.Session, p *LaunchPlan) error {
	if err := e.move(s, session.Provisioning, ""); err != nil {
		return err
	}
	id := s.Identity()
	e.step(s, "Creating resource group %s", id.ResourceGroupName)
	if err := e.Cloud.CreateResourceGroup(ctx, id.ResourceGroupName, s.Location, tags(s)); err != nil {
		return err
	}
	if err := e.authorizeJanitor(ctx, id.ResourceGroupName, s.Nonce); err != nil {
		return err
	}

	if p.Scenario.Spec.StartsEmpty {
		return e.handOver(ctx, s, p)
	}

	req, err := e.request(s, p)
	if err != nil {
		return err
	}
	backend := e.Provisioners[s.Backend]
	e.step(s, "Planning infrastructure with %s", s.Backend)
	sum, err := backend.Plan(ctx, req)
	if err != nil {
		return err
	}
	for _, w := range sum.Warnings {
		_ = e.Store.Log(s, w)
	}
	e.step(s, "Creating %d resources; an AKS cluster usually takes 5 to 10 minutes", len(sum.Creates))
	raw, err := backend.Apply(ctx, req)
	if err != nil {
		return err
	}
	out, err := e.verifyOutputs(ctx, s, p.Scenario, raw)
	if err != nil {
		return err
	}
	s.Outputs = out
	if err := e.authorizeJanitor(ctx, id.NodeResourceGroupName, s.Nonce); err != nil {
		return err
	}
	if err := e.updateRegistry(ctx, s.ID, func(r *registry.Record) { r.Phase, r.ClusterID = registry.Active, out.AKS.ResourceID }); err != nil {
		return err
	}

	if err := e.move(s, session.SettingUp, ""); err != nil {
		return err
	}
	if !p.Scenario.Spec.PrivateCluster {
		e.step(s, "Waiting for cluster access and nodes")
	}
	kube, err := e.connect(ctx, s, p.Scenario, true)
	if err != nil {
		return err
	}
	if kube != nil {
		nodes, cancel := context.WithTimeout(ctx, 15*time.Minute)
		defer cancel()
		if err := kubernetes.WaitForNodes(nodes, kube, p.Scenario.Spec.Prerequisites.MinimumSystemNodes); err != nil {
			return err
		}
	}
	return e.setUp(ctx, s, p.Scenario, kube)
}

// handOver ends the setup of a scenario in which the learner builds the cluster.
// The names are fixed beforehand, so that every later step and check knows them.
func (e *Engine) handOver(ctx context.Context, s *session.Session, p *LaunchPlan) error {
	id, prefix := s.Identity(), safety.NamePrefix(s.ID)
	group := safety.ResourceGroupID(s.SubscriptionID, id.ResourceGroupName)
	resource := func(kind, name string) session.Resource {
		return session.Resource{ResourceID: group + "/providers/" + kind + "/" + name, Name: name}
	}
	vnet := resource("Microsoft.Network/virtualNetworks", "vnet-"+prefix)
	cluster := resource("Microsoft.ContainerService/managedClusters", "aks-"+prefix)
	s.Outputs = &session.Outputs{
		SchemaVersion: 1, SessionID: s.ID, SubscriptionID: s.SubscriptionID, TenantID: s.TenantID,
		ResourceGroupName: id.ResourceGroupName, NodeResourceGroupName: id.NodeResourceGroupName,
		AKS: session.AKS{ResourceID: cluster.ResourceID, Name: cluster.Name},
		Resources: map[string]session.Resource{
			"vnet": vnet, "subnet": {ResourceID: vnet.ResourceID + "/subnets/snet-nodes", Name: "snet-nodes"},
			"identity": resource("Microsoft.ManagedIdentity/userAssignedIdentities", "id-aks-"+prefix),
		},
	}
	if err := e.updateRegistry(ctx, s.ID, func(r *registry.Record) { r.Phase, r.ClusterID = registry.Active, cluster.ResourceID }); err != nil {
		return err
	}
	if err := e.move(s, session.SettingUp, ""); err != nil {
		return err
	}
	return e.setUp(ctx, s, p.Scenario, nil)
}

// connectBuilt connects to a cluster the learner may have built. Without a usable
// one it returns nil: the checks then explain what is missing.
func (e *Engine) connectBuilt(ctx context.Context, s *session.Session, sc *catalog.Scenario) k8s.Interface {
	cluster, err := e.Cloud.GetCluster(ctx, s.Outputs.AKS.ResourceID)
	if err != nil || cluster.Properties.ProvisioningState == "Creating" {
		return nil
	}
	// As for any other session, the expiry service must be able to remove the node
	// group if AKS leaves it behind.
	id := s.Identity()
	kubelet := cluster.Properties.IdentityProfile["kubeletidentity"].ObjectID
	if kubelet != "" && kubelet != s.Outputs.AKS.KubeletObjectID && strings.EqualFold(cluster.Properties.NodeResourceGroup, id.NodeResourceGroupName) {
		group, err := e.Cloud.GetResourceGroup(ctx, id.NodeResourceGroupName)
		if err == nil {
			err = id.VerifyNodeGroup(group.Name, group.ManagedBy)
		}
		if err == nil {
			err = e.authorizeJanitor(ctx, id.NodeResourceGroupName, s.Nonce)
		}
		if err != nil {
			e.step(s, "The node resource group could not be registered yet: %v", err)
		} else {
			s.Outputs.AKS.KubeletObjectID = kubelet
		}
	}
	kube, err := e.connect(ctx, s, sc, false)
	if err != nil {
		e.step(s, "No connection to the cluster: %v", err)
		return nil
	}
	return kube
}

// setUp prepares the exercise and hands it to the learner.
func (e *Engine) setUp(ctx context.Context, s *session.Session, sc *catalog.Scenario, kube k8s.Interface) error {
	if err := fault.Run(ctx, fault.Target{Scenario: sc, Outputs: *s.Outputs, Azure: e.Cloud, Kube: kube, Location: s.Location, Report: func(m string) { e.step(s, "%s", m) }}); err != nil {
		return err
	}
	ready := e.now().UTC()
	s.ReadyAt = &ready
	if err := e.move(s, session.Ready, ""); err != nil {
		return err
	}
	e.step(s, "Session %s is ready", s.ID)
	return nil
}

func tags(s *session.Session) map[string]string {
	return map[string]string{
		safety.TagManaged: "true", safety.TagSession: s.ID, safety.TagNonce: s.Nonce, safety.TagBackend: s.Backend,
		safety.TagScenario: s.ScenarioID, safety.TagScenarioVersion: s.ScenarioVersion, safety.TagExpiresAt: s.ExpiresAt.Format(time.RFC3339),
	}
}

// authorizeJanitor lets the expiry service delete exactly one resource group. If
// that group is ever deleted and recreated by someone else, the grant is gone.
func (e *Engine) authorizeJanitor(ctx context.Context, group, nonce string) error {
	scope := safety.ResourceGroupID(e.Config.Safety.SubscriptionID, group)
	err := e.Cloud.AssignRole(ctx, scope, azure.RoleContributor, e.Config.Bootstrap.JanitorPrincipalID, "ServicePrincipal",
		safety.DeterministicGUID(scope, nonce, "janitor"), "AKSLab expiry service: delete this lab")
	if err != nil {
		return fmt.Errorf("authorize the expiry service on %s: %w", group, err)
	}
	return nil
}

// request builds the common input contract, see docs/architecture.md.
func (e *Engine) request(s *session.Session, p *LaunchPlan) (providers.Request, error) {
	dir, err := e.Store.Dir(s.ID)
	if err != nil {
		return providers.Request{}, err
	}
	id := s.Identity()
	spec := p.Scenario.Spec
	module := spec.Infrastructure.Terraform
	if s.Backend == "bicep" {
		module = spec.Infrastructure.Bicep
	}
	return providers.Request{
		WorkDir: dir + "/" + s.Backend, Module: p.Scenario.Dir + "/" + module, Name: "akslab-" + s.ID, ResourceGroup: id.ResourceGroupName,
		Policy: providers.ChangePolicy{SubscriptionID: s.SubscriptionID, ResourceGroup: id.ResourceGroupName},
		Inputs: map[string]any{
			"sessionId": s.ID, "subscriptionId": s.SubscriptionID, "tenantId": s.TenantID,
			"resourceGroupName": id.ResourceGroupName, "nodeResourceGroupName": id.NodeResourceGroupName,
			"location": s.Location, "expiresAt": s.ExpiresAt.Format(time.RFC3339), "tags": tags(s), "namePrefix": safety.NamePrefix(s.ID),
			"kubernetesVersion": p.KubernetesVersion, "nodeVmSize": p.VMSize, "systemNodeCount": spec.Prerequisites.MinimumSystemNodes,
			"nodeOsDiskSizeGb": spec.Prerequisites.NodeOSDiskSizeGB, "authorizedIpRanges": e.Config.Safety.AuthorizedIPRanges,
			"operatorObjectId": p.Operator.ObjectID, "operatorPrincipalType": p.Operator.Type,
		},
	}, nil
}

// verifyOutputs trusts nothing a backend reports until Azure confirms it.
func (e *Engine) verifyOutputs(ctx context.Context, s *session.Session, sc *catalog.Scenario, raw json.RawMessage) (*session.Outputs, error) {
	if err := schema.ValidateJSON(schema.Outputs, raw); err != nil {
		return nil, fmt.Errorf("backend output: %w", err)
	}
	var out session.Outputs
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	id := s.Identity()
	scope := safety.ResourceGroupID(s.SubscriptionID, id.ResourceGroupName)
	if out.SessionID != s.ID || !strings.EqualFold(out.SubscriptionID, s.SubscriptionID) || !strings.EqualFold(out.TenantID, s.TenantID) ||
		out.ResourceGroupName != id.ResourceGroupName || out.NodeResourceGroupName != id.NodeResourceGroupName || !safety.InScope(out.AKS.ResourceID, scope) {
		return nil, fmt.Errorf("%w: backend output does not describe session %s", safety.ErrOwnership, s.ID)
	}
	cluster, err := e.Cloud.GetCluster(ctx, out.AKS.ResourceID)
	if err != nil {
		return nil, err
	}
	switch {
	case cluster.Properties.ProvisioningState != "Succeeded":
		return nil, fmt.Errorf("cluster is in state %s", cluster.Properties.ProvisioningState)
	case !strings.EqualFold(cluster.Properties.NodeResourceGroup, id.NodeResourceGroupName):
		return nil, fmt.Errorf("%w: cluster uses node resource group %s", safety.ErrOwnership, cluster.Properties.NodeResourceGroup)
	case !strings.EqualFold(cluster.Properties.IdentityProfile["kubeletidentity"].ObjectID, out.AKS.KubeletObjectID):
		return nil, errors.New("backend reported a different kubelet identity than the cluster uses")
	case !cluster.Properties.DisableLocal:
		return nil, errors.New("cluster allows local accounts")
	case cluster.Properties.API.Private != sc.Spec.PrivateCluster:
		return nil, errors.New("the API server is not exposed as the scenario describes")
	}
	if cluster.Properties.SecurityProfile.Defender.SecurityMonitoring.Enabled {
		e.step(s, "Note: subscription policy enabled Microsoft Defender on this cluster, which is billed separately")
	}
	group, err := e.Cloud.GetResourceGroup(ctx, id.NodeResourceGroupName)
	if err != nil {
		return nil, err
	}
	if err := id.VerifyNodeGroup(group.Name, group.ManagedBy); err != nil {
		return nil, err
	}
	for name, res := range out.Resources {
		if !safety.InScope(res.ResourceID, scope) {
			return nil, fmt.Errorf("%w: resource %s is outside the session", safety.ErrOwnership, name)
		}
		if res.LoginServer == "" {
			continue
		}
		reg, err := e.Cloud.GetRegistry(ctx, res.ResourceID)
		if err != nil {
			return nil, err
		}
		if !strings.EqualFold(reg.Properties.LoginServer, res.LoginServer) || reg.Properties.AdminUserEnabled || reg.Properties.AnonymousPull || !reg.ClassicRBAC() {
			return nil, fmt.Errorf("registry %s does not have the expected baseline; a subscription policy may have changed it", reg.Name)
		}
	}
	return &out, nil
}

// connect verifies the cluster endpoint against ARM and returns a client, or nil
// for a private cluster, which this workstation cannot reach.
func (e *Engine) connect(ctx context.Context, s *session.Session, sc *catalog.Scenario, writeKubeconfig bool) (k8s.Interface, error) {
	cluster, err := e.Cloud.GetCluster(ctx, s.Outputs.AKS.ResourceID)
	if err != nil {
		return nil, err
	}
	raw, err := e.Cloud.UserKubeconfig(ctx, s.Outputs.AKS.ResourceID)
	if err != nil {
		return nil, err
	}
	ep, err := kubernetes.ParseEndpoint(raw, cluster.APIHost())
	if err != nil {
		return nil, err
	}
	if writeKubeconfig {
		cfg, err := kubernetes.LearnerKubeconfig(ep, s.ID, sc.Spec.Workload.Namespace, s.TenantID, azure.AKSServerAppID)
		if err != nil {
			return nil, err
		}
		if err := store.WriteFileAtomic(e.Store.KubeconfigPath(s.ID), cfg); err != nil {
			return nil, err
		}
	}
	if sc.Spec.PrivateCluster {
		return nil, nil
	}
	return e.ConnectKube(ep, e.Cloud.KubernetesToken)
}

// failAndClean records a failure and cleans up even when ctx was cancelled.
func (e *Engine) failAndClean(ctx context.Context, s *session.Session, cause error) error {
	if err := e.move(s, session.Failed, safety.Redact(cause.Error())); err != nil {
		return errors.Join(cause, err)
	}
	e.step(s, "Start failed: %v", cause)
	e.say("Cleaning up. Interrupting again stops AKSLab; the expiry service then finishes at %s", s.ExpiresAt.Format(time.RFC3339))
	if err := e.destroyLocked(context.WithoutCancel(ctx), s, DefaultCleanupWait); err != nil {
		return errors.Join(cause, err)
	}
	e.say("Cleanup verified: no session resources remain")
	return cause
}
