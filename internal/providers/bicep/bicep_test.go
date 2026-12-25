package bicep

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	akslab "github.com/yuhnix/akslab"
	"github.com/yuhnix/akslab/internal/azure"
	"github.com/yuhnix/akslab/internal/execx"
	"github.com/yuhnix/akslab/internal/providers"
)

const (
	sub  = "00000000-0000-0000-0000-000000000001"
	rgID = "/subscriptions/" + sub + "/resourceGroups/rg-akslab-abcdefgh23"
)

var policy = providers.ChangePolicy{SubscriptionID: sub, ResourceGroup: "rg-akslab-abcdefgh23"}

func TestInspectChanges(t *testing.T) {
	sum, err := InspectChanges([]azure.Change{{ResourceID: rgID + "/a", Type: "Create"}, {ResourceID: "/other", Type: "Ignore"}, {ResourceID: "[x]", Type: "Unsupported"}}, policy)
	if err != nil || len(sum.Creates) != 1 || len(sum.Warnings) != 1 {
		t.Fatalf("%+v %v", sum, err)
	}
	for name, c := range map[string]azure.Change{
		"delete":      {ResourceID: rgID + "/a", Type: "Delete"},
		"modify":      {ResourceID: rgID + "/a", Type: "Modify"},
		"other group": {ResourceID: "/subscriptions/" + sub + "/resourceGroups/rg-production/a", Type: "Create"},
		"unknown":     {ResourceID: rgID + "/a", Type: "Surprise"},
	} {
		if _, err := InspectChanges([]azure.Change{c}, policy); !errors.Is(err, providers.ErrUnsafePlan) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestBootstrapPolicy(t *testing.T) {
	p := policy
	p.AllowSubscriptionScope, p.AllowUpdate = true, true
	ok := azure.Change{ResourceID: "/subscriptions/" + sub + "/providers/Microsoft.Authorization/roleDefinitions/x", Type: "Create"}
	if _, err := InspectChanges([]azure.Change{ok}, p); err != nil {
		t.Fatal(err)
	}
	other := azure.Change{ResourceID: "/subscriptions/" + sub + "/resourceGroups/rg-production/x", Type: "Modify"}
	if _, err := InspectChanges([]azure.Change{other}, p); !errors.Is(err, providers.ErrUnsafePlan) {
		t.Fatal("bootstrap may touch other resource groups")
	}
}

type fakeAz struct{}

func (fakeAz) Run(context.Context, execx.Cmd) ([]byte, error) { return []byte(`{"resources":[]}`), nil }

type fakeARM struct {
	params    map[string]any
	cancelled bool
}

func (f *fakeARM) WhatIf(_ context.Context, _, _ string, _ json.RawMessage, p map[string]any) ([]azure.Change, error) {
	f.params = p
	return nil, nil
}

func (f *fakeARM) Deploy(context.Context, string, string, json.RawMessage, map[string]any) (map[string]json.RawMessage, error) {
	return map[string]json.RawMessage{"akslab": json.RawMessage(`{}`)}, nil
}

func (f *fakeARM) CancelDeployments(context.Context, string) error {
	f.cancelled = true
	return azure.ErrNotFound
}

func TestAdapter(t *testing.T) {
	arm := &fakeARM{}
	a := &Adapter{Assets: akslab.Assets, Exec: fakeAz{}, ARM: arm}
	req := providers.Request{WorkDir: t.TempDir(), Module: "scenarios/aks-001-acr-auth/bicep/main.bicep", Policy: policy, Inputs: map[string]any{"location": "x", "tenantId": "t", "subscriptionId": "s", "resourceGroupName": "r"}}
	if _, err := a.Plan(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if len(arm.params) != 1 || arm.params["location"] != "x" {
		t.Fatalf("scope inputs must not become parameters: %v", arm.params)
	}
	if out, err := a.Apply(context.Background(), req); err != nil || string(out) != "{}" {
		t.Fatalf("%s %v", out, err)
	}
	if err := a.Destroy(context.Background(), req); err != nil || !arm.cancelled {
		t.Fatal(err)
	}
}
