package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	akslab "github.com/yuhnix/akslab"
	"github.com/yuhnix/akslab/internal/azure"
	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/engine"
	"github.com/yuhnix/akslab/internal/pricing"
	"github.com/yuhnix/akslab/internal/session"
	"github.com/yuhnix/akslab/internal/store"
)

const sessionID = "abcdefgh23"

// fakeLab keeps one session in memory and records what was asked.
type fakeLab struct {
	mu      sync.Mutex
	cat     *catalog.Catalog
	s       *session.Session
	over    bool
	block   chan struct{} // operations wait for it, when set
	service Service
	calls   []string
}

func (f *fakeLab) note(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *fakeLab) called(call string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.calls, call)
}

func (f *fakeLab) wait(ctx context.Context) error {
	if f.block == nil {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-f.block:
		return nil
	}
}

func (f *fakeLab) Info() Info {
	return Info{Version: "test", SubscriptionID: "sub", Location: "westeurope"}
}
func (f *fakeLab) Service() (Service, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.service, nil
}
func (f *fakeLab) ServiceHealth(context.Context) (engine.Finding, error) {
	return engine.Finding{Check: "expiry service", Severity: engine.OK, Detail: "last sweep 12m0s ago"}, nil
}
func (f *fakeLab) PrepareBootstrap(ctx context.Context, report func(string), backend string, budget int, emails []string) (*engine.BootstrapPlan, error) {
	report("Checking tools, permissions and the price")
	return &engine.BootstrapPlan{Backend: backend, Location: "westeurope", BudgetEUR: budget, BudgetEmails: emails, Subscription: azure.Subscription{Name: "lab"}, MonthlyCost: f.estimate()}, f.wait(ctx)
}
func (f *fakeLab) Bootstrap(ctx context.Context, report func(string), p *engine.BootstrapPlan) error {
	f.note("bootstrap " + p.Backend)
	report("Creating resource group rg-akslab-control")
	if err := f.wait(ctx); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.service = Service{Installed: true, Backend: p.Backend, Location: p.Location, ResourceGroup: "rg-akslab-control", InstalledAt: time.Now()}
	return nil
}
func (f *fakeLab) Scenarios() []*catalog.Scenario { return f.cat.List() }
func (f *fakeLab) Sessions() ([]*session.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.s == nil {
		return nil, nil
	}
	c := *f.s
	return []*session.Session{&c}, nil
}
func (f *fakeLab) Events(string) ([]store.Event, error) {
	return []store.Event{{Time: time.Now(), Message: "Creating resource group rg-akslab-" + sessionID}, {Time: time.Now(), Message: "Deploying the workload"}}, nil
}
func (f *fakeLab) Variables(*session.Session) ([][2]string, error) {
	return [][2]string{{"RESOURCE_GROUP", "rg-akslab-" + sessionID}, {"CLUSTER", "aks-akslab" + sessionID}, {"NAMESPACE", "akslab-app"}}, nil
}
func (f *fakeLab) estimate() *pricing.Estimate {
	return &pricing.Estimate{Region: "westeurope", Currency: "EUR", Lines: []pricing.Line{{Title: "AKS node Standard_D4as_v6", Quantity: 3, Unit: "1 Hour", Cost: .62}, {Title: "Outbound data", Quantity: 1, Unit: "1 GB", Cost: .0793, Note: "assumed usage"}}, Excluded: []string{"Discounts"}, Subtotal: .81, TaxRate: .21, Tax: .17, Total: .98}
}
func (f *fakeLab) Estimate(_ context.Context, id string, _ time.Duration) (*pricing.Estimate, string, error) {
	if _, err := f.cat.Get(id); err != nil {
		return nil, "", err
	}
	if id == "aks-009" {
		return f.estimate(), "blocked: expensive profile", nil
	}
	return f.estimate(), "", nil
}
func (f *fakeLab) Prepare(ctx context.Context, report func(string), id, backend string, ttl time.Duration) (*engine.LaunchPlan, error) {
	report("Checking tools, permissions, quota and the expiry service")
	sc, err := f.cat.Get(id)
	if err == nil {
		err = f.wait(ctx)
	}
	return &engine.LaunchPlan{Scenario: sc, Backend: backend, TTL: ttl, Location: "westeurope", KubernetesVersion: "1.35.4", Subscription: azure.Subscription{Name: "lab"}, Estimate: f.estimate(), OverSessionLimit: f.over,
		Findings: []engine.Finding{{Check: "Defender", Severity: engine.Warning, Detail: "billed separately"}, {Check: "tools", Severity: engine.OK, Detail: "fine"}}}, err
}
func (f *fakeLab) Start(ctx context.Context, report func(string), p *engine.LaunchPlan) error {
	f.note("start " + p.Scenario.Metadata.ID)
	report("Creating 12 resources; AccountKey=c2VjcmV0c2VjcmV0c2VjcmV0c2VjcmV0c2VjcmV0c2VjcmV0c2VjcmV0c2VjcmV0c2VjcmV0c2VjcmV0c2VjcmV0c2VjcmV0c2VjcmV0c2VjcmV0c2Vjcg==")
	if err := f.wait(ctx); err != nil {
		f.note("cleaned up")
		return err
	}
	f.begin(p.Scenario)
	return nil
}

func (f *fakeLab) begin(sc *catalog.Scenario) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.s = &session.Session{ID: sessionID, State: session.Ready, ScenarioID: sc.Metadata.ID, ScenarioHash: sc.Hash, Backend: "bicep", CreatedAt: time.Now(), ExpiresAt: time.Now().Add(2 * time.Hour), EstimatedCostEUR: .98}
}
func (f *fakeLab) Check(ctx context.Context, _ func(string), id string) error {
	f.note("check " + id)
	if err := f.wait(ctx); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.s.LastReport = json.RawMessage(`{"score":25,"maxScore":100,"finishedAt":"2026-12-25T14:00:00Z","checks":[{"id":"a","title":"Storage claim bound","state":"PASS","points":25,"maxPoints":25,"feedback":"Fine."},{"id":"b","title":"Disk placement follows the Pod","state":"FAIL","points":0,"maxPoints":35,"feedback":"The storage class still decides where a disk is created.","evidence":["storage class ledger-disk"]},{"id":"c","title":"Application ready","state":"ERROR","points":0,"maxPoints":40,"feedback":"The state could not be determined."}]}`)
	return nil
}
func (f *fakeLab) Hint(string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.s.HintsRevealed++
	return nil
}
func (f *fakeLab) Solution(string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.s.SolutionRevealed = true
	return nil
}
func (f *fakeLab) Destroy(context.Context, func(string), string) error {
	f.note("destroy")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.s.State = session.Destroyed
	return nil
}
func (f *fakeLab) Refresh(context.Context, func(string), string) error { return errors.New("offline") }

type harness struct {
	t   *testing.T
	lab *fakeLab
	srv *Server
	url string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	cat, err := catalog.Load(akslab.Assets)
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, lab: &fakeLab{cat: cat}}
	h.srv = New(h.lab)
	ctx, cancel := context.WithCancel(context.Background())
	ts := httptest.NewServer(h.srv.Handler(ctx))
	t.Cleanup(func() { cancel(); h.srv.jobs.Wait(); ts.Close() })
	h.url = ts.URL
	return h
}

func (h *harness) call(method, path, body string) (int, string) {
	h.t.Helper()
	req, err := http.NewRequest(method, h.url+path, strings.NewReader(body))
	if err != nil {
		h.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+h.srv.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw)
}

func (h *harness) want(status int, path, body string) string {
	h.t.Helper()
	got, text := h.call("POST", path, body)
	if got != status {
		h.t.Fatalf("%s %s: %d %s, want %d", path, body, got, text, status)
	}
	return text
}

func (h *harness) state() stateView {
	h.t.Helper()
	_, raw := h.call("GET", "/api/state", "")
	var v stateView
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		h.t.Fatalf("%v in %s", err, raw)
	}
	return v
}

// settle waits for the current operation.
func (h *harness) settle() stateView {
	h.t.Helper()
	h.srv.jobs.Wait()
	return h.state()
}

const (
	aSession = `{"session":"` + sessionID + `"}`
	aLaunch  = `{"scenario":"aks-002","backend":"bicep","minutes":120}`
)

func TestOnlyTheTokenGivesAccess(t *testing.T) {
	h := newHarness(t)
	h.lab.begin(h.lab.cat.List()[1])
	for _, auth := range []string{"", "Bearer ", "Bearer wrong", h.srv.token[:5]} {
		for _, target := range []string{"GET /api/state", "GET /api/catalog", "POST /api/destroy"} {
			method, path, _ := strings.Cut(target, " ")
			req, _ := http.NewRequest(method, h.url+path, strings.NewReader(aSession))
			req.Header.Set("Authorization", auth)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = res.Body.Close()
			if res.StatusCode != http.StatusUnauthorized {
				t.Errorf("%s with %q: %d", target, auth, res.StatusCode)
			}
		}
	}
	if h.lab.called("destroy") {
		t.Fatal("destroyed without a token")
	}
}

func TestOtherHostNamesAreRefused(t *testing.T) {
	h := newHarness(t)
	for host, want := range map[string]int{"evil.example:8321": 403, "127.0.0.1.evil.example": 403, "localhost:9000": 200, "127.0.0.1:8321": 200} {
		req, _ := http.NewRequest("GET", h.url+"/", nil)
		req.Host = host
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("%s: %d", host, res.StatusCode)
		}
		if csp := res.Header.Get("Content-Security-Policy"); want == 200 && (!strings.Contains(csp, "script-src 'self';") || !strings.Contains(csp, "frame-ancestors 'none'")) {
			t.Errorf("policy %q", csp)
		}
	}
}

func TestLaunchNeedsAReviewedPlan(t *testing.T) {
	h := newHarness(t)
	h.want(409, "/api/start", `{"plan":""}`)
	h.want(400, "/api/prepare", `{"scenario":"aks-002","backend":"bicep","minutes":0}`)
	h.want(400, "/api/prepare", `{"scenario":"aks-002","yes":true}`)
	h.want(200, "/api/prepare", aLaunch)
	p := h.settle().Plan
	if p == nil || p.Minutes != 120 || p.Estimate.Total != .98 || !slices.Equal(p.Warnings, []string{"Defender: billed separately"}) {
		t.Fatalf("%+v", p)
	}
	h.want(409, "/api/start", `{"plan":"other"}`)
	if h.lab.called("start aks-002") {
		t.Fatal("started without approval")
	}
	h.want(200, "/api/start", `{"plan":"`+p.ID+`"}`)
	v := h.settle()
	if v.Plan != nil || v.Session == nil || !v.Session.Usable || v.Session.Variables[0][0] != "RESOURCE_GROUP" {
		t.Fatalf("%+v", v)
	}
	if text := strings.Join(v.Job.Messages, " "); strings.Contains(text, "c2VjcmV0") {
		t.Errorf("a credential is shown: %s", text)
	}
	h.want(409, "/api/start", `{"plan":"`+p.ID+`"}`) // a plan is used once
}

func TestPlanExpiresAndCostMustBeAccepted(t *testing.T) {
	h := newHarness(t)
	h.lab.over = true
	h.want(200, "/api/prepare", aLaunch)
	id := h.settle().Plan.ID
	h.want(409, "/api/start", `{"plan":"`+id+`"}`)
	h.srv.now = func() time.Time { return time.Now().Add(planLifetime + time.Second) }
	h.want(409, "/api/start", `{"plan":"`+id+`","acceptCost":true}`)
	h.srv.now = time.Now
	h.want(200, "/api/prepare", aLaunch)
	h.want(200, "/api/start", `{"plan":"`+h.settle().Plan.ID+`","acceptCost":true}`)
	if h.settle().Session == nil {
		t.Error("not started")
	}
}

func TestOneOperationAtATimeAndCancel(t *testing.T) {
	h := newHarness(t)
	h.want(200, "/api/prepare", aLaunch)
	id := h.settle().Plan.ID
	h.lab.block = make(chan struct{})
	h.want(200, "/api/start", `{"plan":"`+id+`"}`)
	h.want(409, "/api/prepare", aLaunch)
	h.want(200, "/api/cancel", "")
	if v := h.settle(); v.Session != nil || v.Job.Running || !strings.Contains(v.Job.Error, "canceled") || !h.lab.called("cleaned up") {
		t.Fatalf("%+v", v.Job)
	}

	h.lab.begin(h.lab.cat.List()[1])
	h.want(200, "/api/check", aSession)
	h.want(409, "/api/cancel", "") // only a launch can be cancelled
	h.want(409, "/api/hint", aSession)
	h.want(409, "/api/destroy", aSession)
	close(h.lab.block)
	if v := h.settle(); v.Job.Error != "" || v.Progress["aks-002"].Best != 25 {
		t.Errorf("%+v %+v", v.Job, v.Progress)
	}
}

func TestSpoilersAppearOnlyAfterRevealing(t *testing.T) {
	h := newHarness(t)
	h.lab.begin(h.lab.cat.List()[1])
	const spoiler = "WaitForFirstConsumer"
	_, raw := h.call("GET", "/api/state", "")
	_, list := h.call("GET", "/api/catalog", "")
	if strings.Contains(raw+list, spoiler) || h.state().Session.HintsTotal != 3 || len(h.state().Session.Hints) != 0 {
		t.Fatal("hints or solution are sent before they are revealed")
	}
	if !strings.Contains(h.state().Session.Ticket, "<h1>") {
		t.Error("the ticket is not rendered")
	}
	h.want(200, "/api/hint", aSession)
	h.want(200, "/api/solution", aSession)
	if s := h.state().Session; len(s.Hints) != 1 || !strings.Contains(s.Solution, spoiler) || !strings.Contains(s.Solution, "<table>") {
		t.Errorf("%d hints, solution %q", len(s.Hints), s.Solution)
	}
}

func TestActionsNameTheActiveSession(t *testing.T) {
	h := newHarness(t)
	h.want(409, "/api/destroy", aSession) // there is none
	h.lab.begin(h.lab.cat.List()[1])
	h.want(409, "/api/destroy", `{"session":"zzzzzzzzzz"}`)
	h.want(400, "/api/destroy", `{"session":"../../x"}`)
	h.want(400, "/api/destroy", `{}`)
	h.want(200, "/api/refresh", aSession)
	if v := h.settle(); v.Job.Error != "offline" {
		t.Errorf("%+v", v.Job)
	}
	h.want(200, "/api/destroy", aSession)
	if v := h.settle(); v.Session != nil || v.Progress["aks-002"].Attempts != 1 {
		t.Errorf("%+v", v)
	}
}

func TestExpiredSessionShowsNoExercise(t *testing.T) {
	h := newHarness(t)
	h.lab.begin(h.lab.cat.List()[1])
	h.srv.now = func() time.Time { return time.Now().Add(3 * time.Hour) }
	if s := h.state().Session; !s.Expired || s.Usable || s.Ticket != "" {
		t.Errorf("%+v", s)
	}
}

func TestEstimateShowsWhyALaunchIsRefused(t *testing.T) {
	h := newHarness(t)
	if text := h.want(200, "/api/estimate", `{"scenario":"aks-009","backend":"","minutes":120}`); !strings.Contains(text, "expensive") || !strings.Contains(text, `"total":0.98`) {
		t.Error(text)
	}
	h.want(422, "/api/estimate", `{"scenario":"nope","backend":"","minutes":120}`)
}

func TestRenderedTextHasNoRawHTML(t *testing.T) {
	html, err := render("# A\n\n<script>alert(1)</script>\n\n[x](javascript:alert(1)) `<b>`")
	if err != nil || strings.Contains(html, "<script") || strings.Contains(html, "javascript:") || !strings.Contains(html, "&lt;b&gt;") {
		t.Errorf("%s %v", html, err)
	}
}

// Stopping the server must let an interrupted start clean up first.
func TestStoppingWaitsForCleanup(t *testing.T) {
	h := newHarness(t)
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h.srv = New(h.lab)
	h.url = "http://" + l.Addr().String()
	if u := h.srv.URL(l.Addr()); u != h.url+"/#"+h.srv.token {
		t.Errorf("url %s", u)
	}
	done := make(chan error, 1)
	go func() { done <- h.srv.Serve(ctx, l) }()
	h.want(200, "/api/prepare", aLaunch)
	id := h.settle().Plan.ID
	h.lab.block = make(chan struct{})
	h.want(200, "/api/start", `{"plan":"`+id+`"}`)
	cancel()
	if err := <-done; err != nil || !h.lab.called("cleaned up") {
		t.Errorf("%v, calls %v", err, h.lab.calls)
	}
}

func TestBootstrapNeedsAReviewedPlan(t *testing.T) {
	h := newHarness(t)
	for _, body := range []string{
		`{"backend":"bicep","budget":25}`, `{"backend":"bicep","budget":-1}`, `{"backend":"bicep","emails":["a@example.com"]}`,
		`{"backend":"bicep","budget":25,"emails":["nobody"]}`, `{"backend":"bicep","budget":25,"emails":["A <a@example.com>"]}`, `{"yes":true}`,
	} {
		h.want(400, "/api/prepare-bootstrap", body)
	}
	h.want(409, "/api/bootstrap", `{"plan":""}`)

	// A plan approves only what it was made for.
	h.want(200, "/api/prepare", aLaunch)
	h.want(409, "/api/bootstrap", `{"plan":"`+h.settle().Plan.ID+`"}`)
	h.want(200, "/api/prepare-bootstrap", `{"backend":"terraform","budget":25,"emails":["a@example.com"]}`)
	v := h.settle()
	p := v.ServicePlan
	if v.Plan != nil || p == nil || p.Backend != "terraform" || p.Budget != 25 || p.Estimate.Total != .98 || v.Service.Installed {
		t.Fatalf("%+v", v)
	}
	h.want(409, "/api/start", `{"plan":"`+p.ID+`"}`)
	if h.lab.called("bootstrap terraform") || h.lab.called("start aks-002") {
		t.Fatal("something started without approval")
	}

	h.lab.block = make(chan struct{})
	h.want(200, "/api/bootstrap", `{"plan":"`+p.ID+`"}`)
	h.want(409, "/api/cancel", "") // a half-installed service helps nobody
	h.want(409, "/api/prepare", aLaunch)
	close(h.lab.block)
	if v = h.settle(); v.Job.Error != "" || !v.Service.Installed || v.ServicePlan != nil {
		t.Errorf("%+v", v)
	}
	h.want(409, "/api/bootstrap", `{"plan":"`+p.ID+`"}`)
	if text := h.want(200, "/api/service", ""); !strings.Contains(text, "last sweep") {
		t.Error(text)
	}
}

func TestTutorialShowsItsSteps(t *testing.T) {
	h := newHarness(t)
	sc, err := h.lab.cat.Get("aks-014")
	if err != nil {
		t.Fatal(err)
	}
	h.lab.begin(sc)
	s := h.state().Session
	if len(s.Steps) != 6 || s.StepsDone != 0 || !strings.Contains(s.Steps[0].Commands, "<pre>") || s.Solution == "" {
		t.Fatalf("%+v", s)
	}
	h.want(200, "/api/check", aSession)
	if s = h.settle().Session; s.StepsDone != 1 {
		t.Errorf("%d steps done", s.StepsDone)
	}
	aks002, _ := h.lab.cat.Get("aks-002")
	h.lab.begin(aks002)
	if s = h.state().Session; len(s.Steps) != 0 {
		t.Error("another scenario has steps")
	}
}

func TestThemeLoadsBeforeTheStyle(t *testing.T) {
	h := newHarness(t)
	_, page := h.call("GET", "/", "")
	script, style := strings.Index(page, `<script src="theme.js"></script>`), strings.Index(page, "style.css")
	if script < 0 || script > style {
		t.Error("a chosen theme would flash")
	}
	if code, body := h.call("GET", "/theme.js", ""); code != 200 || !strings.Contains(body, "dataset.theme") {
		t.Errorf("theme.js: %d", code)
	}
}

func TestEveryScenarioHasProductIcons(t *testing.T) {
	h := newHarness(t)
	raw, err := static.ReadFile("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	_, script, _ := strings.Cut(string(raw), "const uses = {")
	script, _, _ = strings.Cut(script, "};")
	for _, sc := range h.lab.cat.List() {
		if !strings.Contains(script, "'"+sc.Metadata.ID+"': [") {
			t.Errorf("%s has no product icons in app.js", sc.Metadata.ID)
		}
	}
	files := regexp.MustCompile(`'((?:azure|kubernetes)/[a-z]+)'`).FindAllStringSubmatch(string(raw), -1)
	if len(files) == 0 {
		t.Fatal("no icons found")
	}
	for _, f := range files {
		if code, body := h.call("GET", "/icons/"+f[1]+".svg", ""); code != 200 || !strings.Contains(body, "<svg") {
			t.Errorf("icon %s: %d", f[1], code)
		}
	}
}
