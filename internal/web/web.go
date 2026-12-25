// Package web is the optional browser interface: a server for one user on the
// loopback interface. It adds no capabilities; every action goes through Lab, which
// applies the same checks and approvals as the command line.
package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"

	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/engine"
	"github.com/yuhnix/akslab/internal/pricing"
	"github.com/yuhnix/akslab/internal/safety"
	"github.com/yuhnix/akslab/internal/session"
	"github.com/yuhnix/akslab/internal/store"
)

//go:embed static
var static embed.FS

// planLifetime limits how long a reviewed price and preflight may be approved.
const planLifetime = 10 * time.Minute

// Info describes the enrolled environment.
type Info struct {
	Version        string `json:"version"`
	SubscriptionID string `json:"subscriptionId"`
	Location       string `json:"location"`
}

// Lab is what the interface can do. Long operations report their progress.
type Lab interface {
	Info() Info
	Scenarios() []*catalog.Scenario
	Sessions() ([]*session.Session, error) // newest first
	Events(id string) ([]store.Event, error)
	Variables(s *session.Session) ([][2]string, error)
	// Estimate also returns why a launch would be refused, if only by its price class.
	Estimate(ctx context.Context, id string, ttl time.Duration) (est *pricing.Estimate, refused string, err error)
	Prepare(ctx context.Context, report func(string), id, backend string, ttl time.Duration) (*engine.LaunchPlan, error)
	Start(ctx context.Context, report func(string), p *engine.LaunchPlan) error
	Check(ctx context.Context, report func(string), id string) error
	Hint(id string) error
	Solution(id string) error
	Destroy(ctx context.Context, report func(string), id string) error
	Refresh(ctx context.Context, report func(string), id string) error
}

// Server is the browser interface of one workstation.
type Server struct {
	lab   Lab
	token string
	now   func() time.Time

	mu   sync.Mutex
	jobs sync.WaitGroup
	job  *job
	plan *plan
}

// job is the current or last long operation. There is at most one at a time.
type job struct {
	Kind     string   `json:"kind"`
	Running  bool     `json:"running"`
	Messages []string `json:"messages"`
	Error    string   `json:"error,omitempty"`
	cancel   context.CancelFunc
}

// plan is a priced launch that waits for approval.
type plan struct {
	id      string
	created time.Time
	launch  *engine.LaunchPlan
}

// New returns a server with a fresh access token.
func New(lab Lab) *Server { return &Server{lab: lab, token: rand.Text(), now: time.Now} }

// URL is the address to open. The token is in the fragment, so a browser never
// sends it as part of a request line.
func (s *Server) URL(addr net.Addr) string { return "http://" + addr.String() + "/#" + s.token }

// Serve handles requests until the context ends. An operation that is still running
// is cancelled and awaited first, because an interrupted start cleans up after itself.
func (s *Server) Serve(ctx context.Context, l net.Listener) error {
	srv := &http.Server{Handler: s.Handler(ctx), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(l) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	s.jobs.Wait()
	stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return srv.Shutdown(stop)
}

// failure is an error with an HTTP status.
type failure struct {
	status  int
	message string
}

func (f failure) Error() string { return f.message }

var errBusy = failure{http.StatusConflict, "another operation is still running"}

func invalid(message string) error { return failure{http.StatusBadRequest, message} }

// Handler returns the routes. Operations live as long as ctx, not as long as the
// request that started them.
func (s *Server) Handler(ctx context.Context) http.Handler {
	mux := http.NewServeMux()
	files, err := fs.Sub(static, "static")
	if err != nil {
		panic(err) // embedded
	}
	mux.Handle("GET /", http.FileServerFS(files))
	api := func(pattern string, fn func(r *http.Request) (any, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			given := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if subtle.ConstantTimeCompare([]byte(given), []byte(s.token)) != 1 {
				reply(w, nil, failure{http.StatusUnauthorized, "open the address that `akslab web` printed in the terminal"})
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 4096)
			data, err := fn(r)
			reply(w, data, err)
		})
	}
	api("GET /api/catalog", s.catalog)
	api("GET /api/state", s.state)
	api("POST /api/estimate", s.estimate)
	api("POST /api/prepare", func(r *http.Request) (any, error) { return s.prepare(ctx, r) })
	api("POST /api/start", func(r *http.Request) (any, error) { return s.start(ctx, r) })
	api("POST /api/cancel", s.cancel)
	api("POST /api/check", s.operation(ctx, "check", s.lab.Check))
	api("POST /api/destroy", s.operation(ctx, "destroy", s.lab.Destroy))
	api("POST /api/refresh", s.operation(ctx, "refresh", s.lab.Refresh))
	api("POST /api/hint", s.reveal(s.lab.Hint))
	api("POST /api/solution", s.reveal(s.lab.Solution))
	return guard(mux)
}

// guard sets the browser policy and refuses other host names, so that a website
// cannot reach this server by pointing its own name at the loopback address.
func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if host != "127.0.0.1" && host != "localhost" {
			http.Error(w, "unexpected host", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func reply(w http.ResponseWriter, data any, err error) {
	status := http.StatusOK
	if err != nil {
		status = http.StatusUnprocessableEntity
		var f failure
		if errors.As(err, &f) {
			status = f.status
		}
		data = map[string]string{"error": safety.Redact(err.Error())}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(data); err != nil {
		slog.Debug("web reply", "error", err)
	}
}

func decode(r *http.Request, into any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(into); err != nil {
		return invalid("invalid request: " + err.Error())
	}
	return nil
}

// run starts a long operation in the background.
func (s *Server) run(ctx context.Context, kind string, fn func(ctx context.Context, report func(string)) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.job != nil && s.job.Running {
		return errBusy
	}
	if ctx.Err() != nil {
		return failure{http.StatusServiceUnavailable, "akslab web is stopping"}
	}
	work, cancel := context.WithCancel(ctx)
	j := &job{Kind: kind, Running: true, Messages: []string{}, cancel: cancel}
	s.job = j
	s.jobs.Go(func() {
		defer cancel()
		err := fn(work, func(msg string) {
			s.mu.Lock()
			defer s.mu.Unlock()
			j.Messages = append(j.Messages, safety.Redact(msg))
		})
		s.mu.Lock()
		defer s.mu.Unlock()
		j.Running = false
		if err != nil {
			j.Error = safety.Redact(err.Error())
		}
	})
	return nil
}

type launchInput struct {
	Scenario string `json:"scenario"`
	Backend  string `json:"backend"`
	Minutes  int    `json:"minutes"`
}

func (s *Server) launchInput(r *http.Request) (in launchInput, ttl time.Duration, err error) {
	if err := decode(r, &in); err != nil {
		return in, 0, err
	}
	if in.Minutes < 1 || in.Minutes > 24*60 {
		return in, 0, invalid("invalid lifetime")
	}
	return in, time.Duration(in.Minutes) * time.Minute, nil
}

func (s *Server) estimate(r *http.Request) (any, error) {
	in, ttl, err := s.launchInput(r)
	if err != nil {
		return nil, err
	}
	est, refused, err := s.lab.Estimate(r.Context(), in.Scenario, ttl)
	return map[string]any{"estimate": est, "refused": refused}, err
}

// prepare runs the preflight and prices the session. It changes nothing.
func (s *Server) prepare(ctx context.Context, r *http.Request) (any, error) {
	in, ttl, err := s.launchInput(r)
	if err != nil {
		return nil, err
	}
	return nil, s.run(ctx, "prepare", func(ctx context.Context, report func(string)) error {
		s.setPlan(nil)
		p, err := s.lab.Prepare(ctx, report, in.Scenario, in.Backend, ttl)
		if err == nil {
			s.setPlan(&plan{id: rand.Text(), created: s.now(), launch: p})
		}
		return err
	})
}

func (s *Server) setPlan(p *plan) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.plan = p
}

// currentPlan returns the plan that can still be approved. The caller holds the lock.
func (s *Server) currentPlan() *plan {
	if s.plan != nil && s.now().Sub(s.plan.created) > planLifetime {
		s.plan = nil
	}
	return s.plan
}

// start deploys exactly the plan that was shown.
func (s *Server) start(ctx context.Context, r *http.Request) (any, error) {
	var in struct {
		Plan       string `json:"plan"`
		AcceptCost bool   `json:"acceptCost"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	s.mu.Lock()
	p := s.currentPlan()
	s.mu.Unlock()
	switch {
	case p == nil || p.id != in.Plan:
		return nil, failure{http.StatusConflict, "this review is no longer valid; review the costs again"}
	case (p.launch.OverSessionLimit || p.launch.OverMonthlyBudget) && !in.AcceptCost:
		return nil, failure{http.StatusConflict, "the estimate exceeds your limits and was not accepted"}
	}
	return nil, s.run(ctx, "start", func(ctx context.Context, report func(string)) error {
		s.setPlan(nil)
		return s.lab.Start(ctx, report, p.launch)
	})
}

// cancel drops a review, or interrupts a preflight or a start. An interrupted start
// removes what it created.
func (s *Server) cancel(*http.Request) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.plan = nil
	if s.job != nil && s.job.Running {
		if s.job.Kind != "start" && s.job.Kind != "prepare" {
			return nil, failure{http.StatusConflict, "this operation cannot be cancelled"}
		}
		s.job.cancel()
	}
	return nil, nil
}

// sessionInput names the session a page shows, so that an old page cannot act on a
// newer session.
func (s *Server) sessionInput(r *http.Request) (string, error) {
	var in struct {
		Session string `json:"session"`
	}
	if err := decode(r, &in); err != nil {
		return "", err
	}
	if !safety.ValidSessionID(in.Session) {
		return "", invalid("invalid session")
	}
	active, _, err := s.sessions()
	if err != nil {
		return "", err
	}
	if active == nil || active.ID != in.Session {
		return "", failure{http.StatusConflict, "this session is no longer active"}
	}
	return in.Session, nil
}

func (s *Server) operation(ctx context.Context, kind string, fn func(context.Context, func(string), string) error) func(*http.Request) (any, error) {
	return func(r *http.Request) (any, error) {
		id, err := s.sessionInput(r)
		if err != nil {
			return nil, err
		}
		return nil, s.run(ctx, kind, func(ctx context.Context, report func(string)) error { return fn(ctx, report, id) })
	}
}

func (s *Server) reveal(fn func(id string) error) func(*http.Request) (any, error) {
	return func(r *http.Request) (any, error) {
		id, err := s.sessionInput(r)
		if err != nil {
			return nil, err
		}
		// Holding the lock keeps an operation from saving the session meanwhile.
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.job != nil && s.job.Running {
			return nil, errBusy
		}
		return nil, fn(id)
	}
}

var markdown = goldmark.New(goldmark.WithExtensions(extension.Table))

// render converts scenario text. Raw HTML in it is dropped.
func render(text string) (string, error) {
	var b bytes.Buffer
	if err := markdown.Convert([]byte(text), &b); err != nil {
		return "", fmt.Errorf("render: %w", err)
	}
	return b.String(), nil
}
