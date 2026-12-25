// Package integration runs the real janitor runbook against simulated Azure
// endpoints. It proves the deletion rules, not Azure's behaviour.
package integration

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	sub    = "00000000-0000-0000-0000-000000000001"
	tenant = "00000000-0000-0000-0000-000000000002"
	nonce  = "0123456789abcdef0123456789abcdef"
)

type entity map[string]any

// world simulates the token endpoint, Table Storage and ARM.
type world struct {
	mu       sync.Mutex
	entities map[string]entity
	groups   map[string]map[string]any
	deleted  []string
	canceled []string
	denied   map[string]bool // groups the janitor may not delete
	throttle int             // number of 503 answers to give first
}

func newWorld() *world {
	return &world{entities: map[string]entity{}, groups: map[string]map[string]any{}, denied: map[string]bool{}}
}

func (w *world) session(id string, expires time.Time, phase string) entity {
	e := entity{"PartitionKey": "session", "RowKey": id, "SubscriptionId": sub, "TenantId": tenant, "ResourceGroupName": "rg-akslab-" + id,
		"NodeResourceGroupName": "rg-akslab-" + id + "-nodes", "Nonce": nonce, "Phase": phase, "ExpiresAt": expires.UTC().Format(time.RFC3339), "LastError": ""}
	w.entities["session/"+id] = e
	return e
}

func (w *world) group(name string, tags map[string]string, managedBy string) {
	w.groups[name] = map[string]any{"name": name, "tags": tags, "managedBy": managedBy, "properties": map[string]any{"provisioningState": "Succeeded"}}
}

func goodTags(id string) map[string]string {
	return map[string]string{"akslab-managed": "true", "akslab-session": id, "akslab-nonce": nonce}
}

func nodeOwner(id string) string {
	return "/subscriptions/" + sub + "/resourcegroups/rg-akslab-" + id + "/providers/Microsoft.ContainerService/managedClusters/aks"
}

var (
	entityPath = regexp.MustCompile(`^/table/akslabsessions\(PartitionKey='([^']+)',RowKey='([^']+)'\)$`)
	groupPath  = regexp.MustCompile(`^/subscriptions/` + sub + `/resourceGroups/([^/]+)$`)
	deployPath = regexp.MustCompile(`^/subscriptions/` + sub + `/resourceGroups/([^/]+)/providers/Microsoft.Resources/deployments(/running/cancel)?$`)
)

func (w *world) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	w.mu.Lock()
	defer w.mu.Unlock()
	reply := func(status int, body any) {
		rw.Header().Set("Content-Type", "application/json")
		rw.WriteHeader(status)
		if body != nil {
			_ = json.NewEncoder(rw).Encode(body)
		}
	}
	if r.URL.Path == "/token" {
		if r.Header.Get("X-IDENTITY-HEADER") != "id-header" {
			reply(401, nil)
			return
		}
		reply(200, map[string]string{"access_token": "token-for-" + r.URL.Query().Get("resource")})
		return
	}
	want := "Bearer token-for-https://management.azure.com/"
	if strings.HasPrefix(r.URL.Path, "/table/") {
		want = "Bearer token-for-https://storage.azure.com/"
	}
	if r.Header.Get("Authorization") != want {
		reply(401, map[string]any{"error": map[string]string{"code": "BadToken"}})
		return
	}
	if w.throttle > 0 {
		w.throttle--
		reply(503, nil)
		return
	}
	if r.URL.Path == "/table/akslabsessions()" {
		var out []entity
		for _, e := range w.entities {
			if e["PartitionKey"] == "session" && e["Phase"] != "DESTROYED" {
				c := entity{"odata.etag": fmt.Sprintf(`W/"datetime'%v'"`, e["RowKey"])}
				for k, v := range e {
					c[k] = v
				}
				out = append(out, c)
			}
		}
		slices.SortFunc(out, func(a, b entity) int { return strings.Compare(a["RowKey"].(string), b["RowKey"].(string)) })
		// Serve one record per page to exercise continuation tokens.
		i := 0
		if next := r.URL.Query().Get("NextRowKey"); next != "" {
			i = slices.IndexFunc(out, func(e entity) bool { return e["RowKey"] == next })
		}
		if i+1 < len(out) {
			rw.Header().Set("x-ms-continuation-NextPartitionKey", "session")
			rw.Header().Set("x-ms-continuation-NextRowKey", out[i+1]["RowKey"].(string))
		}
		reply(200, map[string]any{"value": out[min(i, len(out)):min(i+1, len(out))]})
		return
	}
	if m := entityPath.FindStringSubmatch(r.URL.Path); m != nil && r.Method == http.MethodPatch {
		key := m[1] + "/" + m[2]
		if m[1] == "session" && r.Header.Get("If-Match") != fmt.Sprintf(`W/"datetime'%s'"`, m[2]) {
			reply(412, nil)
			return
		}
		if w.entities[key] == nil {
			w.entities[key] = entity{"PartitionKey": m[1], "RowKey": m[2]}
		}
		raw, _ := io.ReadAll(r.Body)
		var change entity
		_ = json.Unmarshal(raw, &change)
		for k, v := range change {
			w.entities[key][k] = v
		}
		reply(204, nil)
		return
	}
	if m := deployPath.FindStringSubmatch(r.URL.Path); m != nil {
		if m[2] != "" {
			w.canceled = append(w.canceled, m[1])
			reply(204, nil)
			return
		}
		reply(200, map[string]any{"value": []any{map[string]string{"name": "running"}}})
		return
	}
	if m := groupPath.FindStringSubmatch(r.URL.Path); m != nil {
		g := w.groups[m[1]]
		switch {
		case g == nil:
			reply(404, map[string]any{"error": map[string]string{"code": "ResourceGroupNotFound"}})
		case r.Method == http.MethodGet:
			reply(200, g)
		case r.Method == http.MethodDelete && w.denied[m[1]]:
			reply(403, map[string]any{"error": map[string]string{"code": "AuthorizationFailed"}})
		case r.Method == http.MethodDelete:
			w.deleted = append(w.deleted, m[1])
			g["properties"] = map[string]any{"provisioningState": "Deleting"}
			reply(202, nil)
		}
		return
	}
	reply(400, map[string]string{"unexpected": r.Method + " " + r.URL.String()})
}

func (w *world) run(t *testing.T, mode string) string {
	t.Helper()
	pwsh, err := exec.LookPath("pwsh")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("pwsh is required in CI")
		}
		t.Skip("pwsh is not installed")
	}
	srv := httptest.NewServer(w)
	defer srv.Close()
	cmd := exec.Command(pwsh, "-NoProfile", "-NonInteractive", "-File", "../../janitor/runbook/Invoke-AksLabJanitor.ps1",
		"-SubscriptionId", sub, "-TenantId", tenant, "-TableEndpoint", srv.URL+"/table", "-TableName", "akslabsessions",
		"-RunbookVersion", "test", "-Mode", mode, "-ArmEndpoint", srv.URL, "-RetryDelaySeconds", "0")
	cmd.Env = append(os.Environ(), "IDENTITY_ENDPOINT="+srv.URL+"/token", "IDENTITY_HEADER=id-header", "POWERSHELL_TELEMETRY_OPTOUT=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return string(out)
}

func (w *world) phase(id string) any { return w.entities["session/"+id]["Phase"] }

// One sweep over many sessions covers every rule while starting pwsh only once.
func TestSweep(t *testing.T) {
	t.Parallel()
	past, future := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	w := newWorld()
	w.throttle = 2

	w.session("expired001", past, "ACTIVE")
	w.group("rg-akslab-expired001", goodTags("expired001"), "")
	w.group("rg-akslab-expired001-nodes", nil, nodeOwner("expired001"))

	w.session("running001", future, "ACTIVE")
	w.group("rg-akslab-running001", goodTags("running001"), "")

	w.session("halfway001", future, "DESTROYING")
	w.group("rg-akslab-halfway001", goodTags("halfway001"), "")

	w.session("alreadygon", past, "REGISTERED")

	w.session("badtags001", past, "ACTIVE")
	tags := goodTags("badtags001")
	tags["akslab-nonce"] = "ffffffffffffffffffffffffffffffff"
	w.group("rg-akslab-badtags001", tags, "")

	w.session("tampered01", past, "ACTIVE")["ResourceGroupName"] = "rg-production"
	w.group("rg-production", goodTags("tampered01"), "")

	w.session("foreignsub", past, "ACTIVE")["SubscriptionId"] = tenant
	w.group("rg-akslab-foreignsub", goodTags("foreignsub"), "")

	w.session("nopermissi", past, "ACTIVE")
	w.group("rg-akslab-nopermissi", goodTags("nopermissi"), "")
	w.denied["rg-akslab-nopermissi"] = true

	w.session("leftover01", past, "CLEANUP_PENDING")
	w.group("rg-akslab-leftover01-nodes", nil, nodeOwner("leftover01"))

	w.session("firstseen1", past, "ACTIVE")
	w.group("rg-akslab-firstseen1-nodes", nil, nodeOwner("firstseen1"))

	w.session("foreignnod", past, "CLEANUP_PENDING")
	w.group("rg-akslab-foreignnod-nodes", nil, "/subscriptions/"+sub+"/resourceGroups/rg-production/providers/Microsoft.ContainerService/managedClusters/prod")

	w.session("baddate001", past, "ACTIVE")["ExpiresAt"] = "yesterday"
	w.group("rg-akslab-baddate001", goodTags("baddate001"), "")

	out := w.run(t, "Sweep")

	slices.Sort(w.deleted)
	want := []string{"rg-akslab-expired001", "rg-akslab-halfway001", "rg-akslab-leftover01-nodes"}
	if !slices.Equal(w.deleted, want) {
		t.Errorf("deleted %v, want %v\n%s", w.deleted, want, out)
	}
	for id, phase := range map[string]string{
		"expired001": "CLEANUP_PENDING", "running001": "ACTIVE", "halfway001": "CLEANUP_PENDING", "alreadygon": "DESTROYED",
		"badtags001": "CONFLICT", "tampered01": "CONFLICT", "foreignsub": "CONFLICT", "nopermissi": "CLEANUP_PENDING",
		"leftover01": "CLEANUP_PENDING", "firstseen1": "CLEANUP_PENDING", "foreignnod": "CONFLICT", "baddate001": "CLEANUP_PENDING",
	} {
		if got := w.phase(id); got != phase {
			t.Errorf("%s: phase %v, want %s", id, got, phase)
		}
	}
	beat := w.entities["janitor/heartbeat"]
	if beat["LastSweepAt"] == nil || beat["RunbookVersion"] != "test" || beat["SessionsSeen"] != float64(12) || beat["Failures"] != float64(6) {
		t.Errorf("heartbeat %v\n%s", beat, out)
	}
	if !slices.Contains(w.canceled, "rg-akslab-expired001") {
		t.Error("running deployments were not cancelled")
	}
	if strings.Contains(out, "token-for") || strings.Contains(out, nonce) {
		t.Error("the log contains a token or nonce")
	}
}

func TestDryRunChangesNothing(t *testing.T) {
	t.Parallel()
	w := newWorld()
	w.session("expired001", time.Now().Add(-time.Hour), "ACTIVE")
	w.group("rg-akslab-expired001", goodTags("expired001"), "")
	out := w.run(t, "DryRun")
	if len(w.deleted) != 0 || w.phase("expired001") != "ACTIVE" {
		t.Fatalf("dry run changed something: %v\n%s", w.deleted, out)
	}
	if !strings.Contains(out, "WOULD DELETE rg-akslab-expired001") {
		t.Fatal(out)
	}
	beat := w.entities["janitor/heartbeat"]
	if beat["LastDryRunAt"] == nil || beat["LastSweepAt"] != nil {
		t.Fatalf("heartbeat %v", beat)
	}
}

// A second sweep after Azure finished must close the record.
func TestSweepConverges(t *testing.T) {
	t.Parallel()
	w := newWorld()
	w.session("expired001", time.Now().Add(-time.Hour), "ACTIVE")
	w.group("rg-akslab-expired001", goodTags("expired001"), "")
	w.run(t, "Sweep")
	delete(w.groups, "rg-akslab-expired001")
	w.run(t, "Sweep")
	if w.phase("expired001") != "DESTROYED" {
		t.Fatalf("phase %v", w.phase("expired001"))
	}
}
