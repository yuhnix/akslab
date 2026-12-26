package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	akslab "github.com/yuhnix/akslab"
	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/config"
	"github.com/yuhnix/akslab/internal/engine"
	"github.com/yuhnix/akslab/internal/pricing"
	"github.com/yuhnix/akslab/internal/safety"
	"github.com/yuhnix/akslab/internal/session"
	"github.com/yuhnix/akslab/internal/store"
)

const (
	sub    = "00000000-0000-0000-0000-000000000001"
	tenant = "00000000-0000-0000-0000-000000000002"
)

type harness struct {
	st     *store.Store
	config string
	cfg    config.Config
}

// newHarness has a local store and catalog, but no cloud access at all.
func newHarness(t *testing.T) *harness {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{st: st, config: filepath.Join(t.TempDir(), "config.yaml"), cfg: config.Default(sub, tenant, "westeurope")}
	if err := config.Save(h.config, h.cfg); err != nil {
		t.Fatal(err)
	}
	return h
}

func (h *harness) run(t *testing.T, input string, args ...string) (code int, out, errOut string) {
	t.Helper()
	var o, e bytes.Buffer
	a := newApp(strings.NewReader(input), &o, &e)
	a.interactive = input != ""
	a.in = bufio.NewReader(strings.NewReader(input))
	a.newEngine = func(a *app) (*engine.Engine, error) {
		cfg, err := a.loadConfig()
		if err != nil {
			return nil, err
		}
		cat, err := catalog.Load(akslab.Assets)
		return &engine.Engine{Config: cfg, Catalog: cat, Assets: akslab.Assets, Store: h.st}, err
	}
	code = run(context.Background(), a, append([]string{"--config", h.config}, args...))
	return code, o.String(), e.String()
}

func (h *harness) readySession(t *testing.T) *session.Session {
	t.Helper()
	cat, _ := catalog.Load(akslab.Assets)
	sc, _ := cat.Get("aks-001")
	s := &session.Session{SchemaVersion: 1, ID: "abcdefgh23", Nonce: strings.Repeat("a", 32), State: session.Ready, ScenarioID: "aks-001", ScenarioHash: sc.Hash,
		SubscriptionID: sub, TenantID: tenant, Backend: "bicep", CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour),
		Outputs: &session.Outputs{ResourceGroupName: "rg-akslab-abcdefgh23", AKS: session.AKS{Name: "it's"}, Resources: map[string]session.Resource{"acr": {Name: "acr1"}}}}
	if err := h.st.Save(s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestExitCodes(t *testing.T) {
	for want, errs := range map[int][]error{
		ExitOK:             {nil},
		ExitFailure:        {errors.New("x")},
		ExitUsage:          {errUsage, catalog.ErrNotFound},
		ExitPreflight:      {engine.ErrPreflight, engine.ErrActiveSession, engine.ErrExpired, safety.ErrPolicy, pricing.ErrUnpriced, config.ErrNotInitialized, errDeclined},
		ExitValidation:     {errIncomplete},
		ExitCleanupPending: {engine.ErrCleanupPending, errors.Join(errors.New("start failed"), engine.ErrCleanupPending), safety.ErrOwnership},
	} {
		for _, err := range errs {
			if err != nil {
				err = fmt.Errorf("wrapped: %w", err)
			}
			if got := exitCode(err); got != want {
				t.Errorf("%v: %d, want %d", err, got, want)
			}
		}
	}
}

func TestUsageErrors(t *testing.T) {
	h := newHarness(t)
	for _, args := range [][]string{{"describe"}, {"describe", "nope"}, {"start", "aks-001"}, {"start", "aks-001", "--iac", "pulumi"}, {"list", "--nope"}, {"init"}, {"status", "a", "b"}, {"status", "a", "--session", "b"}} {
		if code, _, _ := h.run(t, "", args...); code != ExitUsage {
			t.Errorf("%v: exit %d", args, code)
		}
	}
}

func TestSubscriptionFlagIsAnAssertion(t *testing.T) {
	h := newHarness(t)
	if code, _, e := h.run(t, "", "status", "--subscription", tenant); code != ExitPreflight || !strings.Contains(e, "not the enrolled subscription") {
		t.Fatalf("%d %s", code, e)
	}
	if code, _, e := h.run(t, "", "status", "--subscription", sub); code != ExitOK {
		t.Fatalf("%d %s", code, e)
	}
}

func TestJSONOutputIsOneVersionedDocument(t *testing.T) {
	h := newHarness(t)
	h.readySession(t)
	for kind, args := range map[string][]string{
		"scenarios": {"list"}, "scenario": {"describe", "aks-001"}, "challenge": {"challenge"}, "context": {"context"}, "hint": {"hint"},
		"solution": {"solution", "--reveal"}, "error": {"describe", "nope"},
	} {
		_, out, _ := h.run(t, "", append(args, "--json")...)
		var doc struct {
			SchemaVersion int    `json:"schemaVersion"`
			Kind          string `json:"kind"`
		}
		if err := json.Unmarshal([]byte(out), &doc); err != nil || doc.SchemaVersion != 1 || doc.Kind != kind {
			t.Errorf("%v: %v %+v", args, err, doc)
		}
		if strings.Contains(out, strings.Repeat("a", 32)) {
			t.Errorf("%v prints the ownership nonce", args)
		}
	}
}

func TestSolutionNeedsApproval(t *testing.T) {
	h := newHarness(t)
	s := h.readySession(t)
	if code, out, _ := h.run(t, "", "solution"); code != ExitPreflight || strings.Contains(out, "AcrPull") {
		t.Fatalf("noninteractive reveal: %d", code)
	}
	if code, out, _ := h.run(t, "no\n", "solution"); code != ExitPreflight || strings.Contains(out, "AcrPull") {
		t.Fatalf("declined reveal: %d", code)
	}
	if code, out, _ := h.run(t, "reveal\n", "solution"); code != ExitOK || !strings.Contains(out, "AcrPull") {
		t.Fatalf("approved reveal: %d", code)
	}
	if got, _ := h.st.Get(s.ID); !got.SolutionRevealed {
		t.Fatal("reveal was not recorded")
	}
}

func TestDestroyNeedsApproval(t *testing.T) {
	h := newHarness(t)
	s := h.readySession(t)
	if code, _, e := h.run(t, "", "destroy"); code != ExitPreflight || !strings.Contains(e, "--yes") {
		t.Fatalf("%d %s", code, e)
	}
	if got, _ := h.st.Get(s.ID); got.State != session.Ready {
		t.Fatalf("state %s", got.State)
	}
}

func TestContextShellQuoting(t *testing.T) {
	h := newHarness(t)
	h.readySession(t)
	_, out, _ := h.run(t, "", "context", "--shell")
	if !strings.Contains(out, `export CLUSTER='it'\''s'`) || !strings.Contains(out, "export RESOURCE_GROUP='rg-akslab-abcdefgh23'") {
		t.Fatal(out)
	}
}

func TestHintsAdvanceAndStop(t *testing.T) {
	h := newHarness(t)
	h.readySession(t)
	for _, want := range []string{"Hint 1 of 3", "Hint 2 of 3", "Hint 3 of 3", "Hint 3 of 3"} {
		if _, out, _ := h.run(t, "", "hint"); !strings.Contains(out, want) {
			t.Fatalf("want %q in %s", want, out)
		} else if last := strings.HasPrefix(want, "Hint 3"); strings.Contains(out, "akslab solution") != last {
			t.Fatalf("the way to the solution belongs with the last hint only: %s", out)
		}
	}
}

func TestInitRefusesToOverwrite(t *testing.T) {
	h := newHarness(t)
	before, _ := os.ReadFile(h.config)
	if code, _, e := h.run(t, "", "init", "--subscription", tenant, "--tenant", tenant, "--yes"); code != ExitUsage || !strings.Contains(e, "already exists") {
		t.Fatalf("%d %s", code, e)
	}
	if after, _ := os.ReadFile(h.config); !bytes.Equal(before, after) {
		t.Fatal("configuration changed")
	}
}

func TestVariableNames(t *testing.T) {
	for key, want := range map[string]string{"acr": "REGISTRY", "vault": "VAULT", "managementVm": "MANAGEMENT_VM", "hubVnet": "HUB_VNET", "firewallPolicy": "FIREWALL_POLICY", "dnsZone": "DNS_ZONE"} {
		if got := variableName(key); got != want {
			t.Errorf("%s: %s, want %s", key, got, want)
		}
	}
}

// Every variable that a ticket or solution uses must come from `akslab context` or
// from the text itself.
func TestDocumentedVariablesExist(t *testing.T) {
	cat, err := catalog.Load(akslab.Assets)
	if err != nil {
		t.Fatal(err)
	}
	use, set := regexp.MustCompile(`\$\{?([A-Z][A-Z_]+)`), regexp.MustCompile(`(?m)\b([A-Z][A-Z_]+)=`)
	output := regexp.MustCompile(`(?m)^      ([a-zA-Z]+) = \{`)
	for _, sc := range cat.List() {
		known := map[string]bool{"KUBECONFIG": true, "SUBSCRIPTION_ID": true, "RESOURCE_GROUP": true, "NODE_RESOURCE_GROUP": true, "CLUSTER": true, "LOCATION": true,
			"NAMESPACE": sc.Spec.Workload.Namespace != "", "SMALL_NODE_SIZE": sc.Spec.Prerequisites.AdditionalNodes > 0}
		var tf []byte
		if sc.Spec.StartsEmpty {
			for _, name := range []string{"VNET", "SUBNET", "IDENTITY", "NODE_SIZE", "KUBERNETES_VERSION", "AUTHORIZED_IP_RANGES"} {
				known[name] = true
			}
		} else if tf, err = sc.ReadFile("terraform/outputs.tf"); err != nil {
			t.Fatal(err)
		}
		for _, m := range output.FindAllStringSubmatch(string(tf), -1) {
			known[variableName(m[1])] = true
		}
		challenge, _ := sc.Challenge()
		solution, _ := sc.Solution()
		texts := []string{challenge, solution}
		steps, _ := sc.Steps()
		for _, step := range steps {
			texts = append(texts, step.Text+step.Commands)
		}
		for _, text := range texts {
			for _, m := range set.FindAllStringSubmatch(text, -1) {
				known[m[1]] = true
			}
			for _, m := range use.FindAllStringSubmatch(text, -1) {
				if !known[m[1]] {
					t.Errorf("%s uses $%s, which is not set", sc.Metadata.ID, m[1])
				}
			}
		}
	}
}
