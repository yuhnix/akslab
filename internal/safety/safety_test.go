package safety

import (
	"errors"
	"strings"
	"testing"
	"time"
)

const (
	sub    = "00000000-0000-0000-0000-000000000001"
	tenant = "00000000-0000-0000-0000-000000000002"
)

func identity() Identity {
	id := "abcdefgh23"
	return Identity{SessionID: id, SubscriptionID: sub, TenantID: tenant, ResourceGroupName: ResourceGroupName(id),
		NodeResourceGroupName: NodeResourceGroupName(id), Nonce: strings.Repeat("a", 32)}
}

func TestSessionIDsAreValidAndUnique(t *testing.T) {
	seen := map[string]bool{}
	for range 1000 {
		id := NewSessionID()
		if !ValidSessionID(id) || seen[id] {
			t.Fatalf("bad or duplicate ID %q", id)
		}
		seen[id] = true
	}
}

func TestIdentityValidate(t *testing.T) {
	if err := identity().Validate(sub, tenant); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*Identity){
		"other subscription": func(i *Identity) { i.SubscriptionID = tenant },
		"other tenant":       func(i *Identity) { i.TenantID = sub },
		"production group":   func(i *Identity) { i.ResourceGroupName = "rg-production" },
		"control group":      func(i *Identity) { i.ResourceGroupName = ControlResourceGroup },
		"foreign node group": func(i *Identity) { i.NodeResourceGroupName = "MC_prod" },
		"no nonce":           func(i *Identity) { i.Nonce = "" },
		"bad id":             func(i *Identity) { i.SessionID = "../../x" },
	} {
		t.Run(name, func(t *testing.T) {
			i := identity()
			mutate(&i)
			if err := i.Validate(sub, tenant); !errors.Is(err, ErrOwnership) {
				t.Fatalf("want ownership error, got %v", err)
			}
		})
	}
}

func TestVerifySessionGroup(t *testing.T) {
	i := identity()
	good := map[string]string{TagManaged: "true", TagSession: i.SessionID, TagNonce: i.Nonce}
	if err := i.VerifySessionGroup(i.ResourceGroupName, good); err != nil {
		t.Fatal(err)
	}
	for _, tags := range []map[string]string{nil, {TagManaged: "true", TagSession: i.SessionID}, {TagManaged: "true", TagSession: i.SessionID, TagNonce: "x"}} {
		if err := i.VerifySessionGroup(i.ResourceGroupName, tags); !errors.Is(err, ErrOwnership) {
			t.Fatalf("tags %v accepted", tags)
		}
	}
}

func TestVerifyNodeGroup(t *testing.T) {
	i := identity()
	cluster := ResourceGroupID(sub, strings.ToUpper(i.ResourceGroupName)) + "/providers/Microsoft.ContainerService/managedClusters/aks"
	if err := i.VerifyNodeGroup(i.NodeResourceGroupName, cluster); err != nil {
		t.Fatal(err)
	}
	for _, managedBy := range []string{"", ResourceGroupID(sub, "rg-production") + "/providers/Microsoft.ContainerService/managedClusters/aks"} {
		if err := i.VerifyNodeGroup(i.NodeResourceGroupName, managedBy); !errors.Is(err, ErrOwnership) {
			t.Fatalf("managedBy %q accepted", managedBy)
		}
	}
}

func TestInScope(t *testing.T) {
	if !InScope("/subscriptions/A/resourceGroups/rg-x/providers/y", "/subscriptions/a/resourcegroups/RG-X/") {
		t.Error("case-insensitive child rejected")
	}
	if InScope("/subscriptions/a/resourceGroups/rg-x-nodes", "/subscriptions/a/resourceGroups/rg-x") {
		t.Error("sibling with a common prefix accepted")
	}
	if InScope("/anything", "") {
		t.Error("empty scope matched")
	}
}

func TestPolicy(t *testing.T) {
	p := Policy{AllowedRegions: []string{"westeurope"}, AllowedVMSkus: []string{"Standard_D4as_v5"}, MaxTTL: 4 * time.Hour}
	ok := LaunchRequest{Region: "westeurope", VMSku: "Standard_D4as_v5", ScenarioSkus: []string{"Standard_D4as_v5"}, TTL: 2 * time.Hour, ScenarioMaxTTL: 4 * time.Hour}
	if err := p.Check(ok); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*LaunchRequest){
		"region":    func(r *LaunchRequest) { r.Region = "eastus" },
		"sku":       func(r *LaunchRequest) { r.VMSku = "Standard_NC24" },
		"long ttl":  func(r *LaunchRequest) { r.TTL = 5 * time.Hour },
		"short ttl": func(r *LaunchRequest) { r.TTL = time.Minute },
		"expensive": func(r *LaunchRequest) { r.Expensive = true },
	} {
		r := ok
		mutate(&r)
		if err := p.Check(r); !errors.Is(err, ErrPolicy) {
			t.Errorf("%s: want policy error, got %v", name, err)
		}
	}
}

func TestExpensiveIsReportedOnlyAlone(t *testing.T) {
	p := Policy{AllowedRegions: []string{"westeurope"}, AllowedVMSkus: []string{"Standard_D4as_v5"}, MaxTTL: 4 * time.Hour}
	r := LaunchRequest{Region: "westeurope", VMSku: "Standard_D4as_v5", ScenarioSkus: []string{"Standard_D4as_v5"}, TTL: 2 * time.Hour, ScenarioMaxTTL: 4 * time.Hour, Expensive: true}
	if err := p.Check(r); !errors.Is(err, ErrExpensive) {
		t.Errorf("got %v", err)
	}
	r.Region = "eastus"
	if err := p.Check(r); errors.Is(err, ErrExpensive) || !errors.Is(err, ErrPolicy) {
		t.Errorf("another objection is hidden: %v", err)
	}
}

func TestRedact(t *testing.T) {
	for _, in := range []string{
		"Authorization: Bearer abcdefghijklmnop1234",
		`{"access_token":"supersecretvalue"}`,
		"https://x.blob.core.windows.net/a?sv=1&sig=supersecretvalue&se=2",
		"password = supersecretvalue",
		"token: Supersecretvalue1",
		"token=supersecretvalue-supersecretvalue",
		"eyJhbGciOiJSUzI1NiJ9.eyJzdWIiOiJzdXBlcnNlY3JldHZhbHVlIn0.abc",
		"-----BEGIN RSA PRIVATE KEY-----\nsupersecretvalue\n-----END RSA PRIVATE KEY-----",
	} {
		out := Redact(in)
		if strings.Contains(strings.ToLower(out), "supersecretvalue") || strings.Contains(out, "abcdefghijklmnop1234") || !strings.Contains(out, "REDACTED") {
			t.Errorf("not redacted: %q", out)
		}
	}
	for _, s := range []string{"deployment inventory-api is not ready", "failed to fetch anonymous token: unexpected status from GET request: 401 Unauthorized"} {
		if Redact(s) != s {
			t.Errorf("ordinary text changed: %q", Redact(s))
		}
	}
}

func TestSmallSizes(t *testing.T) {
	for size, want := range map[string]string{
		"Standard_D4as_v5": "Standard_D2as_v5", "Standard_D4as_v6": "Standard_D2as_v6", "Standard_D2as_v6": "Standard_D2as_v6", "Standard_NC24": "Standard_NC24",
	} {
		if got := SmallSize(size); got != want {
			t.Errorf("%s: %s", size, got)
		}
	}
	approved := []string{"Standard_D4as_v6"}
	for size, want := range map[string]bool{"Standard_D4as_v6": true, "standard_d2as_v6": true, "Standard_D8as_v6": false, "Standard_D2as_v5": false} {
		if SizeApproved(approved, size) != want {
			t.Errorf("%s", size)
		}
	}
}

func TestVaultName(t *testing.T) {
	if n := VaultName(NewSessionID()); len(n) > 24 || !strings.HasPrefix(n, "kv-") {
		t.Errorf("%q is not a valid vault name", n)
	}
}
