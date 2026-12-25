package azure

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
)

const (
	sub    = "00000000-0000-0000-0000-000000000001"
	tenant = "00000000-0000-0000-0000-000000000002"
	oid    = "00000000-0000-0000-0000-00000000000a"
	acrID  = "/subscriptions/" + sub + "/resourceGroups/rg-akslab-abcdefgh23/providers/Microsoft.ContainerRegistry/registries/acr"
)

type fakeCred struct{ claims string }

func (f fakeCred) GetToken(context.Context, policy.TokenRequestOptions) (azcore.AccessToken, error) {
	c := f.claims
	if c == "" {
		c = `{"oid":"` + oid + `","tid":"` + tenant + `","idtyp":"user"}`
	}
	return azcore.AccessToken{Token: "e30." + base64.RawURLEncoding.EncodeToString([]byte(c)) + ".sig", ExpiresOn: time.Now().Add(time.Hour)}, nil
}

func client(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	c, err := New(fakeCred{}, sub, tenant, Options{Endpoint: srv.URL, Transport: srv.Client(), PollFrequency: time.Millisecond, RetryDelay: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func reply(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func TestRequestsOutsideTheSubscriptionAreRefused(t *testing.T) {
	c := client(t, func(http.ResponseWriter, *http.Request) { t.Error("request was sent") })
	for _, path := range []string{"/subscriptions/" + tenant + "/resourceGroups/rg", "/providers/Microsoft.Management/managementGroups/x", "/subscriptions/" + sub + "x/resourceGroups/rg"} {
		if err := c.Do(context.Background(), http.MethodDelete, path, "v", nil, nil, nil); err == nil {
			t.Errorf("%s accepted", path)
		}
	}
}

func TestWhoami(t *testing.T) {
	c := client(t, nil)
	p, err := c.Whoami(context.Background())
	if err != nil || p.ObjectID != oid || p.Type != "User" {
		t.Fatalf("%+v %v", p, err)
	}
	c.cred = fakeCred{`{"oid":"x","tid":"` + tenant + `","idtyp":"app"}`}
	if p, _ := c.Whoami(context.Background()); p.Type != "ServicePrincipal" {
		t.Fatalf("%+v", p)
	}
	c.cred = fakeCred{`{"oid":"x","tid":"` + sub + `"}`}
	if _, err := c.Whoami(context.Background()); err == nil {
		t.Fatal("token of another tenant accepted")
	}
}

func TestThrottlingIsRetriedAndErrorsAreTyped(t *testing.T) {
	calls := 0
	c := client(t, func(w http.ResponseWriter, _ *http.Request) {
		if calls++; calls < 3 {
			reply(w, 429, `{}`)
			return
		}
		reply(w, 403, `{"error":{"code":"AuthorizationFailed","message":"no","details":[{"code":"Inner","message":"password=supersecretvalue"}]}}`)
	})
	_, err := c.GetResourceGroup(context.Background(), "rg")
	if calls != 3 || !IsStatus(err, 403) || !strings.Contains(err.Error(), "Inner") || strings.Contains(err.Error(), "supersecretvalue") {
		t.Fatalf("calls %d, err %v", calls, err)
	}
}

func TestCreateResourceGroupNeverAdopts(t *testing.T) {
	exists := true
	var created map[string]any
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPut:
			_ = json.NewDecoder(r.Body).Decode(&created)
			reply(w, 201, `{}`)
		case exists:
			reply(w, 200, `{"name":"rg"}`)
		default:
			reply(w, 404, `{"error":{"code":"ResourceGroupNotFound"}}`)
		}
	})
	if err := c.CreateResourceGroup(context.Background(), "rg", "westeurope", nil); err == nil || created != nil {
		t.Fatal("existing group adopted")
	}
	exists = false
	if err := c.CreateResourceGroup(context.Background(), "rg", "westeurope", map[string]string{"a": "b"}); err != nil || created["tags"].(map[string]any)["a"] != "b" {
		t.Fatalf("%v %v", created, err)
	}
}

func TestLongRunningOperations(t *testing.T) {
	polls := 0
	var srvURL string
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/whatIf"):
			w.Header().Set("Location", srvURL+"/subscriptions/"+sub+"/operationresults/1")
			w.WriteHeader(202)
		case strings.HasSuffix(r.URL.Path, "/operationresults/1"):
			if polls++; polls < 3 {
				w.Header().Set("Location", srvURL+r.URL.Path)
				w.WriteHeader(202)
				return
			}
			reply(w, 200, `{"status":"Succeeded","properties":{"changes":[{"resourceId":"/x","changeType":"Create"}]}}`)
		case strings.HasSuffix(r.URL.Path, "/operationStatuses/2"):
			reply(w, 200, `{"status":"Failed","error":{"code":"DeploymentFailed","message":"quota exceeded"}}`)
		case r.Method == http.MethodPut:
			w.Header().Set("Azure-AsyncOperation", srvURL+"/subscriptions/"+sub+"/operationStatuses/2")
			reply(w, 201, `{"properties":{"provisioningState":"Accepted"}}`)
		}
	})
	srvURL = c.endpoint
	changes, err := c.WhatIf(context.Background(), "rg", "d", json.RawMessage(`{}`), map[string]any{"a": 1})
	if err != nil || len(changes) != 1 || changes[0].Type != "Create" {
		t.Fatalf("%v %v", changes, err)
	}
	if _, err := c.Deploy(context.Background(), "rg", "d", json.RawMessage(`{}`), nil); err == nil || !strings.Contains(err.Error(), "quota exceeded") {
		t.Fatalf("got %v", err)
	}
}

func TestPublishRunbook(t *testing.T) {
	var uploaded, first, srvURL string
	links := map[string]string{"other": "SomeoneElses"} // job schedule ID to runbook
	used := map[string]bool{}                           // Azure refuses an ID for ever
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		if first == "" {
			first = r.Method + " " + path.Base(r.URL.Path)
		}
		id := path.Base(r.URL.Path)
		switch {
		case strings.HasSuffix(r.URL.Path, "/draft/content"):
			raw, _ := io.ReadAll(r.Body)
			uploaded = string(raw)
			w.Header().Set("Location", srvURL+"/subscriptions/"+sub+"/op")
			w.WriteHeader(202)
		case strings.HasSuffix(r.URL.Path, "/publish"):
			w.Header().Set("Location", srvURL+"/subscriptions/"+sub+"/op")
			w.WriteHeader(202)
		case id == "jobSchedules":
			var items []string
			for id, book := range links {
				items = append(items, `{"properties":{"jobScheduleId":"`+id+`","runbook":{"name":"`+book+`"}}}`)
			}
			reply(w, 200, `{"value":[`+strings.Join(items, ",")+`]}`)
		case strings.Contains(r.URL.Path, "/jobSchedules/") && r.Method == http.MethodDelete:
			delete(links, id)
			reply(w, 200, `{}`)
		case strings.Contains(r.URL.Path, "/jobSchedules/"):
			if used[id] {
				reply(w, 409, `{"code":"Conflict","message":"A jobSchedule with same id already exists."}`)
				return
			}
			used[id], links[id] = true, RunbookName
			reply(w, 201, `{}`)
		default:
			reply(w, 200, `{}`)
		}
	})
	srvURL = c.endpoint
	account := "/subscriptions/" + sub + "/resourceGroups/rg-akslab-control/providers/Microsoft.Automation/automationAccounts/aa"
	for range 3 {
		if err := c.PublishRunbook(context.Background(), account, "westeurope", "env", "hourly", []byte("Write-Output hi"), map[string]string{"Mode": "Sweep"}); err != nil {
			t.Fatal(err)
		}
	}
	if uploaded != "Write-Output hi" || first != "PUT "+RunbookName {
		t.Fatalf("%q %q", uploaded, first)
	}
	if len(links) != 2 || links["other"] == "" {
		t.Errorf("want one link of ours and the other one untouched: %v", links)
	}
}

func TestMatchAction(t *testing.T) {
	for _, tc := range []struct {
		pattern, action string
		want            bool
	}{
		{"*", "Microsoft.X/y/read", true},
		{"*/read", "Microsoft.ContainerRegistry/registries/pull/read", true},
		{"*/read", "Microsoft.ContainerRegistry/registries/push/write", false},
		{"Microsoft.ContainerRegistry/registries/*", "microsoft.containerregistry/registries/pull/read", true},
		{"Microsoft.ContainerRegistry/*/read", "Microsoft.ContainerRegistry/registries/pull/read", true},
		{"Microsoft.Authorization/*/Delete", "Microsoft.Authorization/roleAssignments/write", false},
		{"Microsoft.Compute/*", "Microsoft.ComputeX/y", false},
		{"a/read", "a/read", true},
	} {
		if got := matchAction(tc.pattern, tc.action); got != tc.want {
			t.Errorf("%s vs %s: %v", tc.pattern, tc.action, got)
		}
	}
}

func TestEffectiveGrants(t *testing.T) {
	roles := map[string]string{
		RoleAcrPull:     `{"properties":{"roleName":"AcrPull","permissions":[{"actions":["Microsoft.ContainerRegistry/registries/pull/read"]}]}}`,
		RoleContributor: `{"properties":{"roleName":"Contributor","permissions":[{"actions":["*"],"notActions":["Microsoft.Authorization/*/Write"]}]}}`,
	}
	assignment := func(scope, role string) string {
		return `{"properties":{"scope":"` + scope + `","roleDefinitionId":"/x/roleDefinitions/` + role + `","principalId":"p"}}`
	}
	groupLookup := true
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		if i := strings.LastIndex(r.URL.Path, "/roleDefinitions/"); i >= 0 {
			reply(w, 200, roles[r.URL.Path[i+len("/roleDefinitions/"):]])
			return
		}
		if strings.HasPrefix(r.URL.Query().Get("$filter"), "assignedTo") && !groupLookup {
			reply(w, 403, `{"error":{"code":"GraphDenied"}}`)
			return
		}
		reply(w, 200, `{"value":[`+strings.Join([]string{
			assignment(strings.ToUpper(acrID), RoleAcrPull),
			assignment("/subscriptions/"+sub, RoleContributor),
			assignment(acrID+"-other", RoleContributor), // a sibling must not count
		}, ",")+`]}`)
	})
	grants, complete, err := c.EffectiveGrants(context.Background(), acrID, "p")
	if err != nil || !complete || len(grants) != 2 {
		t.Fatalf("%+v %v %v", grants, complete, err)
	}
	if !grants[0].PullOnly() || grants[1].PullOnly() || !grants[1].GivesPull() || grants[1].Allows("Microsoft.Authorization/roleAssignments/write") {
		t.Fatalf("%+v", grants)
	}
	groupLookup = false
	if _, complete, err := c.EffectiveGrants(context.Background(), acrID, "p"); err != nil || complete {
		t.Fatalf("incomplete inspection not reported: %v %v", complete, err)
	}
}

func TestMissingActions(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, _ *http.Request) {
		reply(w, 200, `{"value":[{"actions":["*"],"notActions":["Microsoft.Authorization/*/Write"]}]}`)
	})
	missing, err := c.MissingActions(context.Background(), []string{"Microsoft.ContainerService/managedClusters/write", "Microsoft.Authorization/roleAssignments/write"})
	if err != nil || !slices.Equal(missing, []string{"Microsoft.Authorization/roleAssignments/write"}) {
		t.Fatalf("Contributor alone must not be enough: %v %v", missing, err)
	}
}

func TestSkuAndQuota(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/skus") {
			reply(w, 200, `{"value":[{"resourceType":"disks","name":"Standard_D4as_v5"},{"resourceType":"virtualMachines","name":"Standard_D4as_v5","family":"standardDASv5Family","capabilities":[{"name":"vCPUs","value":"4"}],"restrictions":[{"type":"Zone","reasonCode":"NotAvailableForSubscription"}]}]}`)
			return
		}
		reply(w, 200, `{"value":[{"currentValue":4,"limit":10,"name":{"value":"standardDASv5Family"}},{"currentValue":4,"limit":10,"name":{"value":"cores"}}]}`)
	})
	sku, err := c.VMSku(context.Background(), "westeurope", "Standard_D4as_v5")
	if err != nil || sku.VCPUs != 4 || len(sku.Restrictions) != 0 {
		t.Fatalf("%+v %v", sku, err)
	}
	family, total, err := c.ComputeQuota(context.Background(), "westeurope", sku.Family)
	if err != nil || family.Free() != 6 || total.Free() != 6 {
		t.Fatalf("%+v %+v %v", family, total, err)
	}
	if _, err := c.VMSku(context.Background(), "westeurope", "Standard_X"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestImportRequiresDigest(t *testing.T) {
	c := client(t, func(http.ResponseWriter, *http.Request) { t.Error("request was sent") })
	if c.ImportImage(context.Background(), acrID, "mcr.microsoft.com/x:latest", "r", "1") == nil {
		t.Fatal("unpinned image accepted")
	}
	if c.VerifyImage(context.Background(), "evil.example.com", "r", "sha256:x") == nil {
		t.Fatal("foreign registry host accepted")
	}
}
