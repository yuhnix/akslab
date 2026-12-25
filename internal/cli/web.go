package cli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/engine"
	"github.com/yuhnix/akslab/internal/pricing"
	"github.com/yuhnix/akslab/internal/safety"
	"github.com/yuhnix/akslab/internal/session"
	"github.com/yuhnix/akslab/internal/store"
	"github.com/yuhnix/akslab/internal/version"
	"github.com/yuhnix/akslab/internal/web"
)

func (a *app) webCmd() *cobra.Command {
	var port uint16
	cmd := &cobra.Command{
		Use: "web", Short: "Work with scenarios in the browser, on this computer only", Args: args(0),
		Long: `Serves a browser interface on 127.0.0.1 until you press Ctrl-C. It does what the
commands do, with the same checks and approvals. The printed address contains a
secret for this run: do not share it.

Pressing Ctrl-C during a start cancels it and first removes what was created.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			e, err := a.newEngine(a)
			if err != nil {
				return err
			}
			l, err := (&net.ListenConfig{}).Listen(cmd.Context(), "tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(int(port))))
			if err != nil {
				return fmt.Errorf("cannot serve, choose another port with --port: %w", err)
			}
			srv := web.New(&lab{app: a, engine: e})
			if a.json {
				a.printJSON("web", map[string]string{"url": srv.URL(l.Addr())})
			} else {
				fmt.Fprintf(a.out, "Open %s\n\nPress Ctrl-C to stop. A running lab stays until you destroy it or it expires.\n", srv.URL(l.Addr()))
			}
			return srv.Serve(cmd.Context(), l)
		},
	}
	cmd.Flags().Uint16Var(&port, "port", 8321, "port on 127.0.0.1; 0 picks a free one")
	return cmd
}

// lab connects the browser interface to the engine. Each operation gets a new engine,
// so it sees the current configuration.
type lab struct {
	app    *app
	engine *engine.Engine // for local, read-only questions
}

func (l *lab) open(report func(string)) (*engine.Engine, error) {
	e, err := l.app.newEngine(l.app)
	if err != nil {
		return nil, err
	}
	e.Report = func(msg string) {
		l.app.progress(msg)
		if report != nil {
			report(msg)
		}
	}
	return e, nil
}

func (l *lab) session(id string, report func(string)) (*engine.Engine, *session.Session, error) {
	e, err := l.open(report)
	if err != nil {
		return nil, nil, err
	}
	s, err := e.SelectSession(id)
	return e, s, err
}

func (l *lab) Info() web.Info {
	return web.Info{Version: version.Version, SubscriptionID: l.engine.Config.Safety.SubscriptionID, Location: l.engine.Config.Location}
}

func (l *lab) Service() (web.Service, error) {
	c, err := l.app.loadConfig() // the command line may have changed it
	b := c.Bootstrap
	return web.Service{Installed: b.Installed(), Backend: b.Backend, Location: b.Location, ResourceGroup: safety.ControlResourceGroup, InstalledAt: b.InstalledAt}, err
}

func (l *lab) ServiceHealth(ctx context.Context) (engine.Finding, error) {
	e, err := l.open(nil)
	if err != nil {
		return engine.Finding{}, err
	}
	return e.ExpiryService(ctx), nil
}

func (l *lab) PrepareBootstrap(ctx context.Context, report func(string), backend string, budget int, emails []string) (*engine.BootstrapPlan, error) {
	e, err := l.open(report)
	if err != nil {
		return nil, err
	}
	e.Report("Checking tools, permissions and the price")
	return e.PrepareBootstrap(ctx, backend, budget, emails)
}

func (l *lab) Bootstrap(ctx context.Context, report func(string), p *engine.BootstrapPlan) error {
	e, err := l.open(report)
	if err != nil {
		return err
	}
	return l.app.install(ctx, e, p)
}

func (l *lab) Scenarios() []*catalog.Scenario                    { return l.engine.Catalog.List() }
func (l *lab) Sessions() ([]*session.Session, error)             { return l.engine.Store.List() }
func (l *lab) Events(id string) ([]store.Event, error)           { return l.engine.Store.Events(id) }
func (l *lab) Variables(s *session.Session) ([][2]string, error) { return contextVars(l.engine, s) }

func (l *lab) Estimate(ctx context.Context, id string, ttl time.Duration) (*pricing.Estimate, string, error) {
	e, err := l.open(nil)
	if err != nil {
		return nil, "", err
	}
	sc, err := e.Catalog.Get(id)
	if err != nil {
		return nil, "", err
	}
	refused := ""
	if err := e.CheckPolicy(sc, sc.Spec.Backends[0], ttl); errors.Is(err, safety.ErrExpensive) {
		refused = err.Error()
	} else if err != nil {
		return nil, "", err
	}
	est, err := e.Estimate(ctx, sc, ttl)
	return est, refused, err
}

func (l *lab) Prepare(ctx context.Context, report func(string), id, backend string, ttl time.Duration) (*engine.LaunchPlan, error) {
	e, err := l.open(report)
	if err != nil {
		return nil, err
	}
	sc, err := e.Catalog.Get(id)
	if err != nil {
		return nil, err
	}
	return e.PrepareStart(ctx, sc, backend, ttl)
}

func (l *lab) Start(ctx context.Context, report func(string), p *engine.LaunchPlan) error {
	e, err := l.open(report)
	if err != nil {
		return err
	}
	_, err = e.Start(ctx, p)
	return err
}

func (l *lab) Check(ctx context.Context, report func(string), id string) error {
	e, s, err := l.session(id, report)
	if err != nil {
		return err
	}
	e.Report("Checking; this can take a few minutes")
	_, err = e.Check(ctx, s)
	return err
}

func (l *lab) Hint(id string) error {
	e, s, err := l.session(id, nil)
	if err != nil {
		return err
	}
	_, _, _, err = e.Hint(s)
	return err
}

func (l *lab) Solution(id string) error {
	e, s, err := l.session(id, nil)
	if err != nil {
		return err
	}
	_, err = e.Solution(s)
	return err
}

func (l *lab) Destroy(ctx context.Context, report func(string), id string) error {
	e, s, err := l.session(id, report)
	if err != nil {
		return err
	}
	return e.Destroy(ctx, s, engine.DefaultCleanupWait)
}

func (l *lab) Refresh(ctx context.Context, report func(string), id string) error {
	e, s, err := l.session(id, report)
	if err != nil {
		return err
	}
	_, err = e.Reconcile(ctx, s)
	return err
}
