package terraform

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	akslab "github.com/yuhnix/akslab"
	"github.com/yuhnix/akslab/internal/execx"
	"github.com/yuhnix/akslab/internal/providers"
)

const (
	sub   = "00000000-0000-0000-0000-000000000001"
	group = "rg-akslab-abcdefgh23"
	rgID  = "/subscriptions/" + sub + "/resourceGroups/" + group
)

var policy = providers.ChangePolicy{SubscriptionID: sub, ResourceGroup: group}

func plan(changes string) []byte {
	return []byte(`{"format_version":"1.2","resource_changes":[` + changes + `]}`)
}

func TestInspectPlan(t *testing.T) {
	ok := plan(`{"address":"aks","mode":"managed","change":{"actions":["create"],"after":{"resource_group_name":"` + group + `"},"after_unknown":{"id":true}}},
		{"address":"role","mode":"managed","change":{"actions":["create"],"after":{},"after_unknown":{"scope":true}}},
		{"address":"same","mode":"managed","change":{"actions":["no-op"],"after":{}}}`)
	sum, err := InspectPlan(ok, policy)
	if err != nil || len(sum.Creates) != 2 {
		t.Fatalf("%+v %v", sum, err)
	}
	for name, change := range map[string]string{
		"delete":              `{"address":"x","mode":"managed","change":{"actions":["delete"],"after":null}}`,
		"replace":             `{"address":"x","mode":"managed","change":{"actions":["delete","create"],"after":{"resource_group_name":"` + group + `"}}}`,
		"update":              `{"address":"x","mode":"managed","change":{"actions":["update"],"after":{"resource_group_name":"` + group + `"}}}`,
		"other group":         `{"address":"x","mode":"managed","change":{"actions":["create"],"after":{"resource_group_name":"rg-production"}}}`,
		"subscription scope":  `{"address":"x","mode":"managed","change":{"actions":["create"],"after":{"scope":"/subscriptions/` + sub + `"}}}`,
		"group prefix trick":  `{"address":"x","mode":"managed","change":{"actions":["create"],"after":{"scope":"` + rgID + `x"}}}`,
		"unknown destination": `{"address":"x","mode":"managed","change":{"actions":["create"],"after":{"name":"y"}}}`,
	} {
		if _, err := InspectPlan(plan(change), policy); !errors.Is(err, providers.ErrUnsafePlan) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	if _, err := InspectPlan([]byte(`{}`), policy); err == nil {
		t.Error("empty document accepted")
	}
}

func TestInspectState(t *testing.T) {
	state := func(id string) []byte {
		return []byte(`{"values":{"root_module":{"child_modules":[{"resources":[{"address":"a","mode":"managed","values":{"id":"` + id + `"}}]}]}}}`)
	}
	if err := InspectState(state(rgID+"/providers/x"), policy); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", "/subscriptions/" + sub + "/resourceGroups/rg-production/providers/x"} {
		if err := InspectState(state(id), policy); !errors.Is(err, providers.ErrUnsafePlan) {
			t.Errorf("%q: got %v", id, err)
		}
	}
}

// fakeTerraform records commands and answers like the real tool.
type fakeTerraform struct {
	commands []execx.Cmd
	planJSON []byte
}

func (f *fakeTerraform) Run(_ context.Context, c execx.Cmd) ([]byte, error) {
	f.commands = append(f.commands, c)
	switch {
	case c.Args[0] == "version":
		return []byte(`{"terraform_version":"1.17.3"}`), nil
	case c.Args[0] == "show" && len(c.Args) == 3:
		return f.planJSON, nil
	case c.Args[0] == "show":
		return []byte(`{"values":{"root_module":{}}}`), nil
	case c.Args[0] == "output":
		return []byte(`{"schemaVersion":1}`), nil
	}
	return nil, nil
}

func TestAdapterAppliesOnlyTheInspectedPlan(t *testing.T) {
	fake := &fakeTerraform{planJSON: plan("")}
	a := &Adapter{Assets: akslab.Assets, Exec: fake}
	req := providers.Request{WorkDir: t.TempDir(), Module: "scenarios/aks-001-acr-auth/terraform", ResourceGroup: group, Policy: policy, Inputs: map[string]any{"nodeVmSize": "x"}}
	if err := a.Preflight(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Plan(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Apply(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, c := range fake.commands {
		lines = append(lines, strings.Join(c.Args, " "))
		if c.Args[0] != "version" && c.Env["TF_DATA_DIR"] == "" {
			t.Errorf("%v shares a data directory", c.Args)
		}
	}
	all := strings.Join(lines, "\n")
	if !strings.Contains(all, "init -input=false -no-color -lockfile=readonly") || !strings.Contains(all, planFile) || strings.Contains(all, "auto-approve") {
		t.Fatal(all)
	}
	dir := filepath.Join(req.WorkDir, "src", req.Module)
	raw, err := os.ReadFile(filepath.Join(dir, varsFile))
	var vars map[string]any
	if err != nil || json.Unmarshal(raw, &vars) != nil || vars["node_vm_size"] != "x" {
		t.Fatalf("%s %v", raw, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".terraform.lock.hcl")); err != nil {
		t.Fatal("provider lock file is not shipped:", err)
	}
	if _, err := os.Stat(filepath.Join(req.WorkDir, "src/infra/terraform/modules/acr/main.tf")); err != nil {
		t.Fatal(err)
	}
}

func TestDestroyWithoutStateIsANoOp(t *testing.T) {
	fake := &fakeTerraform{}
	a := &Adapter{Assets: akslab.Assets, Exec: fake}
	if err := a.Destroy(context.Background(), providers.Request{WorkDir: t.TempDir()}); err != nil || len(fake.commands) != 0 {
		t.Fatalf("%v %v", err, fake.commands)
	}
}
