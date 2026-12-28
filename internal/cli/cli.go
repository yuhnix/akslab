// Package cli is the command-line interface: flags, confirmations and
// presentation. It contains no infrastructure logic.
package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/spf13/cobra"

	akslab "github.com/yuhnix/akslab"
	"github.com/yuhnix/akslab/internal/azure"
	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/config"
	"github.com/yuhnix/akslab/internal/engine"
	"github.com/yuhnix/akslab/internal/execx"
	"github.com/yuhnix/akslab/internal/fault"
	"github.com/yuhnix/akslab/internal/kubernetes"
	"github.com/yuhnix/akslab/internal/pricing"
	"github.com/yuhnix/akslab/internal/providers"
	"github.com/yuhnix/akslab/internal/providers/bicep"
	"github.com/yuhnix/akslab/internal/providers/terraform"
	"github.com/yuhnix/akslab/internal/registry"
	"github.com/yuhnix/akslab/internal/safety"
	"github.com/yuhnix/akslab/internal/store"
	"github.com/yuhnix/akslab/internal/version"
)

// Exit codes, part of the CLI contract.
const (
	ExitOK             = 0
	ExitFailure        = 1
	ExitUsage          = 2
	ExitPreflight      = 3
	ExitValidation     = 4
	ExitCleanupPending = 5
)

var (
	errUsage      = errors.New("invalid input")
	errDeclined   = errors.New("not approved, nothing was changed")
	errIncomplete = errors.New("not all required checks passed")
)

type app struct {
	in          *bufio.Reader
	interactive bool
	out, err    io.Writer

	subscription string
	sessionID    string
	configPath   string
	json         bool
	verbose      bool
	noColor      bool
	printed      bool // a JSON document was written; there is at most one per run

	// newEngine is replaced in tests.
	newEngine func(a *app) (*engine.Engine, error)
}

// Run executes the CLI and returns the process exit code.
func Run(ctx context.Context, args []string, in io.Reader, out, errOut io.Writer) int {
	return run(ctx, newApp(in, out, errOut), args)
}

func newApp(in io.Reader, out, errOut io.Writer) *app {
	a := &app{in: bufio.NewReader(in), out: out, err: errOut, interactive: isTerminal(in), newEngine: (*app).realEngine}
	a.noColor = os.Getenv("NO_COLOR") != "" || !isTerminal(out)
	return a
}

func run(ctx context.Context, a *app, args []string) int {
	root := a.root()
	root.SetArgs(args)
	err := root.ExecuteContext(ctx)
	code := exitCode(err)
	if err == nil {
		return code
	}
	msg := safety.Redact(err.Error())
	if a.json && a.printed {
		return code // the document already describes the problem
	}
	if a.json {
		a.printJSON("error", map[string]any{"message": msg, "exitCode": code})
	} else {
		fmt.Fprintln(a.err, a.color(red, "Error:"), msg)
	}
	return code
}

func exitCode(err error) int {
	switch {
	case err == nil:
		return ExitOK
	case errors.Is(err, engine.ErrCleanupPending), errors.Is(err, safety.ErrOwnership):
		return ExitCleanupPending
	case errors.Is(err, errIncomplete):
		return ExitValidation
	case errors.Is(err, engine.ErrPreflight), errors.Is(err, engine.ErrActiveSession), errors.Is(err, engine.ErrExpired), errors.Is(err, safety.ErrPolicy),
		errors.Is(err, pricing.ErrUnpriced), errors.Is(err, config.ErrNotInitialized), errors.Is(err, errDeclined):
		return ExitPreflight
	case errors.Is(err, errUsage), errors.Is(err, catalog.ErrNotFound):
		return ExitUsage
	case errors.Is(err, fault.ErrNotDemonstrated):
		return ExitFailure
	}
	return ExitFailure
}

func (a *app) root() *cobra.Command {
	root := &cobra.Command{
		Use:   "akslab",
		Short: "Hands-on AKS labs on real clusters in your own Azure subscription",
		Long: `AKSLab deploys a real AKS lab in your own dedicated Azure subscription: an incident
to repair, a customer request to build, or a tutorial with explained steps. You work
with your own tools; AKSLab checks the result and removes everything afterwards.
Sessions cost money while they exist.

Exit codes: 0 success, 1 failure, 2 invalid input, 3 preflight or safety block,
4 validation failed, 5 cleanup incomplete.`,
		Version: version.Version, SilenceUsage: true, SilenceErrors: true,
		PersistentPreRun: func(*cobra.Command, []string) {
			level := slog.LevelWarn
			if a.verbose {
				level = slog.LevelDebug
			}
			slog.SetDefault(slog.New(slog.NewTextHandler(a.err, &slog.HandlerOptions{Level: level})))
		},
	}
	root.SetIn(a.in)
	root.SetOut(a.out)
	root.SetErr(a.err)
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return fmt.Errorf("%w: %w", errUsage, err) })
	f := root.PersistentFlags()
	f.StringVar(&a.subscription, "subscription", "", "assert the enrolled subscription ID; a mismatch stops the command")
	f.StringVar(&a.sessionID, "session", "", "session ID (default: the active session)")
	f.StringVar(&a.configPath, "config", "", "configuration file")
	f.BoolVar(&a.json, "json", false, "print versioned JSON on standard output")
	f.BoolVarP(&a.verbose, "verbose", "v", false, "print diagnostics")
	f.BoolVar(&a.noColor, "no-color", a.noColor, "disable colors")
	f.Lookup("no-color").DefValue = "false" // the detected value would confuse the help text
	root.AddCommand(
		a.initCmd(), a.doctorCmd(), a.bootstrapCmd(), a.listCmd(), a.describeCmd(), a.estimateCmd(), a.startCmd(), a.statusCmd(),
		a.challengeCmd(), a.contextCmd(), a.hintCmd(), a.checkCmd(), a.solutionCmd(), a.resetCmd(), a.destroyCmd(), a.cleanupCmd(), a.webCmd(),
	)
	return root
}

func args(n int) cobra.PositionalArgs { return argRange(n, n) }

func argRange(least, most int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, got []string) error {
		if err := cobra.RangeArgs(least, most)(cmd, got); err != nil {
			return fmt.Errorf("%w: %w; usage: %s", errUsage, err, cmd.UseLine())
		}
		return nil
	}
}

func (a *app) configFile() (string, error) {
	if a.configPath != "" {
		return a.configPath, nil
	}
	return config.DefaultPath()
}

func (a *app) loadConfig() (config.Config, error) {
	path, err := a.configFile()
	if err != nil {
		return config.Config{}, err
	}
	c, err := config.Load(path)
	if err != nil {
		return c, err
	}
	if a.subscription != "" && !strings.EqualFold(a.subscription, c.Safety.SubscriptionID) {
		return c, fmt.Errorf("%w: --subscription %s is not the enrolled subscription %s", safety.ErrPolicy, a.subscription, c.Safety.SubscriptionID)
	}
	return c, nil
}

// realEngine wires the engine to Azure.
func (a *app) realEngine() (*engine.Engine, error) {
	cfg, err := a.loadConfig()
	if err != nil {
		return nil, err
	}
	cat, err := catalog.Load(akslab.Assets)
	if err != nil {
		return nil, err
	}
	root, err := store.DefaultRoot()
	if err != nil {
		return nil, err
	}
	st, err := store.Open(root)
	if err != nil {
		return nil, err
	}
	cred, err := azure.CLICredential(cfg.Safety.SubscriptionID)
	if err != nil {
		return nil, err
	}
	arm, err := azure.New(cred, cfg.Safety.SubscriptionID, cfg.Safety.TenantID, azure.Options{})
	if err != nil {
		return nil, err
	}
	e := &engine.Engine{
		Config: cfg, Catalog: cat, Assets: akslab.Assets, Store: st, Cloud: arm, Prices: pricing.NewRetail(st.CacheDir()), Report: a.progress,
		Provisioners: map[string]providers.Provisioner{
			"terraform": &terraform.Adapter{Assets: akslab.Assets, Exec: execx.OS{}},
			"bicep":     &bicep.Adapter{Assets: akslab.Assets, Exec: execx.OS{}, ARM: arm},
		},
		ConnectKube: kubernetes.Connect,
		OpenRegistry: func(b config.Bootstrap) (registry.Registry, error) {
			return registry.NewTable(b.TableEndpoint, b.TableName, cred, nil)
		},
	}
	if cfg.Bootstrap.Installed() {
		if e.Registry, err = e.OpenRegistry(cfg.Bootstrap); err != nil {
			return nil, err
		}
	}
	return e, nil
}

func (a *app) progress(msg string) {
	fmt.Fprintln(a.err, a.color(dim, "·"), safety.Redact(msg))
}

// printJSON writes the versioned machine-readable envelope.
func (a *app) printJSON(kind string, data any) {
	a.printed = true
	enc := json.NewEncoder(a.out)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	_ = enc.Encode(map[string]any{"schemaVersion": 1, "kind": kind, "data": data})
}

// confirm asks for explicit approval. Without a terminal, only --yes approves.
func (a *app) confirm(yes bool, question, expect string) error {
	if yes {
		return nil
	}
	if !a.interactive {
		return fmt.Errorf("%w: approval is required; rerun with --yes", errDeclined)
	}
	fmt.Fprintf(a.err, "%s Type %q to continue: ", question, expect)
	line, err := a.in.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if strings.TrimSpace(line) != expect {
		return errDeclined
	}
	return nil
}

const (
	red    = "31"
	green  = "32"
	yellow = "33"
	bold   = "1"
	dim    = "2"
)

func (a *app) color(code, s string) string {
	if a.noColor {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func isTerminal(v any) bool {
	f, ok := v.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
