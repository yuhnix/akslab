package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	akslab "github.com/yuhnix/akslab"
	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/engine"
	"github.com/yuhnix/akslab/internal/pricing"
	"github.com/yuhnix/akslab/internal/providers/terraform"
	"github.com/yuhnix/akslab/internal/safety"
	"github.com/yuhnix/akslab/internal/session"
	"github.com/yuhnix/akslab/internal/store"
	"github.com/yuhnix/akslab/internal/validation"
)

func (a *app) listCmd() *cobra.Command {
	return &cobra.Command{
		Use: "list", Short: "List the available scenarios", Args: args(0),
		RunE: func(*cobra.Command, []string) error {
			cat, err := catalog.Load(akslab.Assets) // works before init
			if err != nil {
				return err
			}
			if a.json {
				out := []map[string]any{}
				for _, s := range cat.List() {
					out = append(out, summary(s))
				}
				a.printJSON("scenarios", out)
				return nil
			}
			fmt.Fprintf(a.out, "%-8s %-26s %-10s %-13s %-9s %-11s %s\n", "ID", "TITLE", "MODE", "LEVEL", "DURATION", "COST", "STATUS")
			for _, s := range cat.List() {
				m := s.Metadata
				fmt.Fprintf(a.out, "%-8s %-26s %-10s %-13s %-9s %-11s %s\n", m.ID, m.Title, m.Mode, m.Difficulty, fmt.Sprintf("%d min", s.Spec.EstimatedMinutes), s.Spec.Limits.CostClass, m.Status)
			}
			return nil
		},
	}
}

func summary(s *catalog.Scenario) map[string]any {
	return map[string]any{
		"scenario": s.Metadata, "estimatedMinutes": s.Spec.EstimatedMinutes, "costClass": s.Spec.Limits.CostClass, "backends": s.Spec.Backends,
		"infrastructure": s.Spec.Infrastructure.Summary, "defaultTtlMinutes": s.Spec.Limits.DefaultTTLMinutes, "maximumTtlMinutes": s.Spec.Limits.MaximumTTLMinutes,
	}
}

func (a *app) describeCmd() *cobra.Command {
	return &cobra.Command{
		Use: "describe <id>", Short: "Describe a scenario without spoilers", Args: args(1),
		RunE: func(_ *cobra.Command, in []string) error {
			cat, err := catalog.Load(akslab.Assets)
			if err != nil {
				return err
			}
			s, err := cat.Get(in[0])
			if err != nil {
				return err
			}
			if a.json {
				a.printJSON("scenario", summary(s))
				return nil
			}
			m, sp := s.Metadata, s.Spec
			fmt.Fprintf(a.out, `%s

%s

Mode            %s, %s
Status          %s, version %s
Duration        about %d minutes, plus 10 to 15 minutes of setup
Infrastructure  %s
Lifetime        %s by default, %s at most
Backends        %s
Providers       %s
`, a.color(bold, strings.ToUpper(m.ID)+" | "+m.Title), m.Summary, m.Mode, m.Difficulty, m.Status, m.Version, sp.EstimatedMinutes, sp.Infrastructure.Summary,
				minutes(time.Duration(sp.Limits.DefaultTTLMinutes)*time.Minute), minutes(time.Duration(sp.Limits.MaximumTTLMinutes)*time.Minute),
				strings.Join(sp.Backends, ", "), strings.Join(sp.Prerequisites.Providers, ", "))
			return nil
		},
	}
}

func ttlOrDefault(e *engine.Engine, sc *catalog.Scenario, ttl time.Duration) time.Duration {
	if ttl != 0 {
		return ttl
	}
	return time.Duration(min(sc.Spec.Limits.DefaultTTLMinutes, e.Config.Safety.DefaultTTLMinutes)) * time.Minute
}

func (a *app) estimateCmd() *cobra.Command {
	var ttl time.Duration
	var iac string
	cmd := &cobra.Command{
		Use: "estimate <id>", Short: "Estimate the retail cost of a session", Args: args(1),
		RunE: func(cmd *cobra.Command, in []string) error {
			e, err := a.newEngine(a)
			if err != nil {
				return err
			}
			sc, err := e.Catalog.Get(in[0])
			if err != nil {
				return err
			}
			if iac, err = backendFor(sc, iac); err != nil {
				return err
			}
			ttl = ttlOrDefault(e, sc, ttl)
			refused := e.CheckPolicy(sc, iac, ttl)
			if refused != nil && !errors.Is(refused, safety.ErrExpensive) {
				return refused
			}
			est, err := e.Estimate(cmd.Context(), sc, ttl)
			if err != nil {
				return err
			}
			if a.json {
				a.printJSON("estimate", est)
				return nil
			}
			a.printEstimate(est)
			if refused != nil {
				fmt.Fprintf(a.err, "\n%s start is %v\n", a.color(yellow, "Note:"), refused)
			}
			return nil
		},
	}
	cmd.Flags().DurationVar(&ttl, "ttl", 0, "session lifetime, for example 2h")
	cmd.Flags().StringVar(&iac, "iac", "terraform", "backend; both deploy the same billable resources")
	return cmd
}

func (a *app) printEstimate(est *pricing.Estimate) {
	w := a.out
	fmt.Fprintf(w, "Estimate for %s in %s, including %s for deletion\n\n", minutes(time.Duration(est.DurationMinutes)*time.Minute), est.Region, minutes(time.Duration(est.MarginMinutes)*time.Minute))
	for _, l := range est.Lines {
		note := ""
		if l.Note != "" {
			note = "  (" + l.Note + ")"
		}
		fmt.Fprintf(w, "  %-46s %8.3f x %-11s %s %7.4f%s\n", l.Title, l.Quantity, l.Unit, est.Currency, l.Cost, note)
	}
	fmt.Fprintf(w, "\n  %-46s %24s %7.2f\n", "Subtotal", est.Currency, est.Subtotal)
	fmt.Fprintf(w, "  %-46s %24s %7.2f\n", fmt.Sprintf("Tax estimate (%.0f%%)", est.TaxRate*100), est.Currency, est.Tax)
	fmt.Fprintf(w, "  %s\n", a.color(bold, fmt.Sprintf("%-46s %24s %7.2f", "Estimated total", est.Currency, est.Total)))
	for _, u := range est.Unpriced {
		fmt.Fprintf(w, "\nNot priced: %s", u)
	}
	fmt.Fprintf(w, "\nNot included:\n")
	for _, x := range est.Excluded {
		fmt.Fprintf(w, "  - %s\n", x)
	}
	fmt.Fprintf(w, "\nPublic retail prices of %s. This is an estimate, not a limit or an invoice.\n", est.PricesFetchedAt.Local().Format("2006-01-02 15:04"))
}

func (a *app) startCmd() *cobra.Command {
	var iac string
	var ttl time.Duration
	var yes, acceptCost bool
	cmd := &cobra.Command{
		Use: "start <id>", Short: "Deploy a scenario after showing its cost", Args: args(1),
		RunE: func(cmd *cobra.Command, in []string) error {
			e, err := a.newEngine(a)
			if err != nil {
				return err
			}
			sc, err := e.Catalog.Get(in[0])
			if err != nil {
				return err
			}
			if iac, err = backendFor(sc, iac); err != nil {
				return err
			}
			return a.launch(cmd, e, sc, iac, ttlOrDefault(e, sc, ttl), yes, acceptCost)
		},
	}
	cmd.Flags().StringVar(&iac, "iac", "", "backend: terraform or bicep (required, except for a tutorial)")
	cmd.Flags().DurationVar(&ttl, "ttl", 0, "session lifetime, for example 2h; it cannot be extended")
	cmd.Flags().BoolVar(&yes, "yes", false, "approve the deployment without a prompt")
	cmd.Flags().BoolVar(&acceptCost, "accept-cost", false, "approve an estimate above your configured limits")
	return cmd
}

func (a *app) launch(cmd *cobra.Command, e *engine.Engine, sc *catalog.Scenario, iac string, ttl time.Duration, yes, acceptCost bool) error {
	p, err := e.PrepareStart(cmd.Context(), sc, iac, ttl)
	if err != nil {
		return err
	}
	if !a.json {
		a.printEstimate(p.Estimate)
	}
	for _, f := range p.Findings {
		if f.Severity == engine.Warning {
			fmt.Fprintf(a.err, "\n%s %s: %s\n", a.color(yellow, "Warning"), f.Check, f.Detail)
		}
	}
	if advised := time.Duration(sc.Spec.Limits.DefaultTTLMinutes) * time.Minute; ttl < advised {
		fmt.Fprintf(a.err, "\n%s this scenario is designed for a lifetime of %s; choose it with --ttl. It cannot be extended later.\n", a.color(yellow, "Warning"), minutes(advised))
	}
	fmt.Fprintf(a.err, `
Deploying %s with %s
  Subscription %s (%s)
  Tenant       %s
  Region       %s, Kubernetes %s
  Lifetime     %s from now, then automatic deletion within about an hour
  Estimate     EUR %.2f; sessions this month so far: EUR %.2f (estimated)

`, a.color(bold, strings.ToUpper(sc.Metadata.ID)), iac, p.Subscription.Name, p.Subscription.ID, p.Subscription.TenantID, p.Location, p.KubernetesVersion, minutes(ttl), p.Estimate.Total, p.MonthSoFarEUR)
	if p.OverSessionLimit || p.OverMonthlyBudget {
		limit := fmt.Sprintf("your session limit of EUR %.2f", e.Config.Safety.MaxEstimatedSessionCost)
		if !p.OverSessionLimit {
			limit = fmt.Sprintf("your planned monthly budget of EUR %.2f", e.Config.Safety.PlannedMonthlyBudgetEUR)
		}
		if yes && !acceptCost {
			return fmt.Errorf("%w: the estimate exceeds %s; add --accept-cost to approve it", errDeclined, limit)
		}
		if err := a.confirm(acceptCost, "This exceeds "+limit+".", "accept cost"); err != nil {
			return err
		}
	}
	question := "Create these billable resources?"
	if sc.Spec.StartsEmpty {
		question = "AKSLab creates only an empty resource group. The estimate is for what you build in it. Start?"
	}
	if err := a.confirm(yes, question, "yes"); err != nil {
		return err
	}
	s, err := e.Start(cmd.Context(), p)
	if err != nil {
		return err
	}
	if a.json {
		a.printJSON("session", view(s, e))
		return nil
	}
	fmt.Fprintf(a.out, "\nSession %s is ready. It expires at %s.\n\n", a.color(bold, s.ID), s.ExpiresAt.Local().Format("15:04 MST"))
	text, err := sc.Challenge()
	if err != nil {
		return err
	}
	fmt.Fprintln(a.out, text)
	return nil
}

type sessionView struct {
	ID            string             `json:"id"`
	Scenario      string             `json:"scenario"`
	Backend       string             `json:"backend"`
	State         session.State      `json:"state"`
	Reason        string             `json:"reason,omitempty"`
	CloudPhase    string             `json:"cloudPhase,omitempty"`
	CloudError    string             `json:"cloudError,omitempty"`
	CreatedAt     time.Time          `json:"createdAt"`
	ExpiresAt     time.Time          `json:"expiresAt"`
	Expired       bool               `json:"expired"`
	ReadyAt       *time.Time         `json:"readyAt,omitempty"`
	EndedAt       *time.Time         `json:"endedAt,omitempty"`
	ResourceGroup string             `json:"resourceGroup"`
	NodeGroup     string             `json:"nodeResourceGroup"`
	EstimateEUR   float64            `json:"estimatedCostEur"`
	Hints         int                `json:"hintsRevealed"`
	Solution      bool               `json:"solutionRevealed"`
	LastReport    *validation.Report `json:"lastReport,omitempty"`
}

func view(s *session.Session, e *engine.Engine) sessionView {
	id := s.Identity()
	v := sessionView{
		ID: s.ID, Scenario: s.ScenarioID, Backend: s.Backend, State: s.State, Reason: s.StateReason, CreatedAt: s.CreatedAt, ExpiresAt: s.ExpiresAt,
		Expired: s.Expired(time.Now()), ReadyAt: s.ReadyAt, EndedAt: s.EndedAt, ResourceGroup: id.ResourceGroupName, NodeGroup: id.NodeResourceGroupName,
		EstimateEUR: s.EstimatedCostEUR, Hints: s.HintsRevealed, Solution: s.SolutionRevealed,
	}
	if e.Now != nil {
		v.Expired = s.Expired(e.Now())
	}
	if len(s.LastReport) > 0 {
		var r validation.Report
		if json.Unmarshal(s.LastReport, &r) == nil {
			v.LastReport = &r
		}
	}
	return v
}

func (a *app) statusCmd() *cobra.Command {
	return &cobra.Command{
		Use: "status [session]", Short: "Show the active session and its cloud-side state", Args: argRange(0, 1),
		RunE: func(cmd *cobra.Command, argv []string) error {
			if len(argv) == 1 {
				if a.sessionID != "" && a.sessionID != argv[0] {
					return fmt.Errorf("%w: the argument and --session name different sessions", errUsage)
				}
				a.sessionID = argv[0]
			}
			e, err := a.newEngine(a)
			if err != nil {
				return err
			}
			s, err := e.SelectSession(a.sessionID)
			if errors.Is(err, store.ErrNotFound) && a.sessionID == "" {
				all, lerr := e.Store.List()
				if lerr != nil {
					return lerr
				}
				if a.json {
					a.printJSON("session", nil)
				} else if len(all) == 0 {
					fmt.Fprintln(a.out, "No sessions yet.")
				} else {
					fmt.Fprintf(a.out, "No active session. The last one, %s (%s), is %s.\n", all[0].ID, all[0].ScenarioID, all[0].State)
				}
				return nil
			}
			if err != nil {
				return err
			}
			rec, recErr := e.Reconcile(cmd.Context(), s)
			v := view(s, e)
			if rec != nil {
				v.CloudPhase, v.CloudError = string(rec.Phase), rec.LastError
			}
			if recErr != nil && a.json {
				v.CloudError = "cloud state unknown: " + recErr.Error()
			}
			if a.json {
				a.printJSON("session", v)
				return nil
			}
			a.printSession(v)
			if recErr != nil {
				fmt.Fprintf(a.err, "%s cloud state unknown: %v\n", a.color(yellow, "Warning"), recErr)
			}
			return nil
		},
	}
}

func (a *app) printSession(v sessionView) {
	w := a.out
	fmt.Fprintf(w, "Session         %s (%s, %s)\n", a.color(bold, v.ID), v.Scenario, v.Backend)
	fmt.Fprintf(w, "State           %s\n", v.State)
	if v.Reason != "" {
		fmt.Fprintf(w, "Reason          %s\n", v.Reason)
	}
	if v.CloudPhase != "" {
		fmt.Fprintf(w, "Cloud registry  %s\n", strings.TrimSpace(v.CloudPhase+"  "+v.CloudError))
	}
	if v.State != session.Destroyed {
		left := time.Until(v.ExpiresAt).Round(time.Minute)
		text := minutes(left) + " left"
		if v.Expired {
			text = a.color(red, "expired; the expiry service is removing it")
		}
		fmt.Fprintf(w, "Expires         %s (%s)\n", v.ExpiresAt.Local().Format("2006-01-02 15:04"), text)
	}
	fmt.Fprintf(w, "Resource groups %s, %s\n", v.ResourceGroup, v.NodeGroup)
	fmt.Fprintf(w, "Estimate        EUR %.2f\n", v.EstimateEUR)
	if v.LastReport != nil {
		fmt.Fprintf(w, "Last check      %d/%d at %s\n", v.LastReport.Score, v.LastReport.MaxScore, v.LastReport.FinishedAt.Local().Format("15:04"))
	}
	if v.State == session.CleanupPending {
		fmt.Fprintf(w, "\nCleanup is not finished. Run `akslab destroy` again; the expiry service also keeps retrying.\n")
	}
}

func (a *app) challengeCmd() *cobra.Command {
	return &cobra.Command{
		Use: "challenge", Short: "Show the ticket, and the current step of a tutorial", Args: args(0),
		RunE: func(*cobra.Command, []string) error {
			e, s, err := a.current()
			if err != nil {
				return err
			}
			sc, err := e.ScenarioOf(s)
			if err != nil {
				return err
			}
			text, err := sc.Challenge()
			if err != nil {
				return err
			}
			steps, err := sc.Steps()
			if err != nil {
				return err
			}
			if n := s.StepsDone(); n < len(steps) {
				text += fmt.Sprintf("\n# Step %d of %d: %s\n\n%s\n\n## One way to do it\n\n%s\n", n+1, len(steps), steps[n].Title, steps[n].Text, steps[n].Commands)
			}
			if a.json {
				a.printJSON("challenge", map[string]string{"scenario": sc.Metadata.ID, "markdown": text})
				return nil
			}
			fmt.Fprintln(a.out, text)
			return nil
		},
	}
}

func (a *app) current() (*engine.Engine, *session.Session, error) {
	e, err := a.newEngine(a)
	if err != nil {
		return nil, nil, err
	}
	s, err := e.SelectSession(a.sessionID)
	return e, s, err
}

// variableName turns an output key such as managementVm into MANAGEMENT_VM.
func variableName(key string) string {
	if key == "acr" {
		return "REGISTRY"
	}
	return strings.ToUpper(terraform.SnakeCase(key))
}

// contextVars lists the names a learner needs, as environment variables.
func contextVars(e *engine.Engine, s *session.Session) ([][2]string, error) {
	sc, err := e.ScenarioOf(s)
	if err != nil {
		return nil, err
	}
	vars := [][2]string{
		{"KUBECONFIG", e.Store.KubeconfigPath(s.ID)}, {"SUBSCRIPTION_ID", s.SubscriptionID},
		{"RESOURCE_GROUP", s.Outputs.ResourceGroupName}, {"NODE_RESOURCE_GROUP", s.Outputs.NodeResourceGroupName}, {"CLUSTER", s.Outputs.AKS.Name},
	}
	for _, key := range slices.Sorted(maps.Keys(s.Outputs.Resources)) {
		vars = append(vars, [2]string{variableName(key), s.Outputs.Resources[key].Name})
	}
	vars = append(vars, [2]string{"LOCATION", s.Location})
	if ns := sc.Spec.Workload.Namespace; ns != "" {
		vars = append(vars, [2]string{"NAMESPACE", ns})
	}
	if sc.Spec.StartsEmpty {
		vars = append(vars, [2]string{"NODE_SIZE", s.NodeVMSize}, [2]string{"KUBERNETES_VERSION", s.KubernetesVersion},
			[2]string{"AUTHORIZED_IP_RANGES", strings.Join(e.Config.Safety.AuthorizedIPRanges, ",")})
	}
	if sc.Spec.Prerequisites.AdditionalNodes > 0 {
		vars = append(vars, [2]string{"SMALL_NODE_SIZE", safety.SmallSize(s.NodeVMSize)})
	}
	return vars, nil
}

func (a *app) contextCmd() *cobra.Command {
	var shell bool
	cmd := &cobra.Command{
		Use: "context", Short: "Show the session's kubeconfig, namespace and Azure targets", Args: args(0),
		Long: "Shows how to reach the session. Your global kubeconfig is never changed.\nUse `eval \"$(akslab context --shell)\"` to set the variables in your shell.",
		RunE: func(*cobra.Command, []string) error {
			e, s, err := a.current()
			if err != nil {
				return err
			}
			sc, err := e.ScenarioOf(s)
			if err != nil {
				return err
			}
			vars, err := contextVars(e, s)
			if err != nil {
				return err
			}
			switch {
			case a.json:
				m := map[string]string{}
				for _, v := range vars {
					m[v[0]] = v[1]
				}
				a.printJSON("context", m)
			case shell:
				for _, v := range vars {
					fmt.Fprintf(a.out, "export %s='%s'\n", v[0], strings.ReplaceAll(v[1], "'", `'\''`))
				}
			default:
				for _, v := range vars {
					fmt.Fprintf(a.out, "%-20s %s\n", v[0], v[1])
				}
				fmt.Fprintf(a.out, "\nSet these in your shell:  eval \"$(akslab context --shell)\"\nPass the subscription to az:  az aks show --subscription \"$SUBSCRIPTION_ID\" ...\n")
				if sc.Spec.PrivateCluster {
					fmt.Fprintln(a.out, "The Kubernetes API of this session is private; kubectl on this computer cannot reach it.")
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&shell, "shell", false, "print export statements")
	return cmd
}

func (a *app) hintCmd() *cobra.Command {
	return &cobra.Command{
		Use: "hint", Short: "Reveal the next hint", Args: args(0),
		RunE: func(*cobra.Command, []string) error {
			e, s, err := a.current()
			if err != nil {
				return err
			}
			text, n, total, err := e.Hint(s)
			if err != nil {
				return err
			}
			if a.json {
				a.printJSON("hint", map[string]any{"number": n, "total": total, "text": text})
				return nil
			}
			fmt.Fprintf(a.out, "%s\n\n%s\n", a.color(bold, fmt.Sprintf("Hint %d of %d", n, total)), text)
			if n == total {
				next := "`akslab solution` explains the answer, with the commands for every step."
				if sc, err := e.ScenarioOf(s); err == nil && sc.Spec.Documents.Steps != "" {
					next = "`akslab challenge` has the commands of the step you are at."
				}
				fmt.Fprintln(a.out, "\nStill stuck? "+next)
			}
			return nil
		},
	}
}

func (a *app) checkCmd() *cobra.Command {
	return &cobra.Command{
		Use: "check", Short: "Validate your solution", Args: args(0),
		Long: "Runs every validation rule against actual Azure and Kubernetes state. Some\nscenarios start one temporary Pod, or run a read-only probe on a session VM.\nNothing is repaired.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			e, s, err := a.current()
			if err != nil {
				return err
			}
			a.progress("Checking; this can take a few minutes")
			rep, err := e.Check(cmd.Context(), s)
			if err != nil {
				return err
			}
			if a.json {
				a.printJSON("report", rep)
			} else {
				sc, err := e.Catalog.Get(rep.ScenarioID)
				if err != nil {
					return err
				}
				a.printReport(rep, sc.Metadata.Title)
			}
			if !rep.Complete {
				return errIncomplete
			}
			return nil
		},
	}
}

func (a *app) printReport(r *validation.Report, title string) {
	w := a.out
	colors := map[validation.State]string{validation.Pass: green, validation.Fail: red, validation.Error: yellow, validation.Skipped: dim}
	fmt.Fprintf(w, "%s\n\n", a.color(bold, strings.ToUpper(r.ScenarioID)+" | "+title))
	for _, c := range r.Checks {
		fmt.Fprintf(w, "%s %-32s %3d/%d\n", a.color(colors[c.State], fmt.Sprintf("%-9s", "["+string(c.State)+"]")), c.Title, c.Points, c.MaxPoints)
		if c.State != validation.Pass {
			fmt.Fprintf(w, "          %s\n", c.Feedback)
			for _, e := range c.Evidence {
				fmt.Fprintf(w, "          - %s\n", e)
			}
		}
	}
	fmt.Fprintf(w, "\nScore: %d/%d\n", r.Score, r.MaxScore)
	if r.Complete {
		fmt.Fprintf(w, "Status: %s. Run `akslab destroy` to stop the costs.\n", a.color(green, "Complete"))
	} else {
		fmt.Fprintln(w, "Status: Incomplete")
	}
}

func (a *app) solutionCmd() *cobra.Command {
	var reveal bool
	cmd := &cobra.Command{
		Use: "solution", Short: "Reveal the reference solution", Args: args(0),
		RunE: func(*cobra.Command, []string) error {
			e, s, err := a.current()
			if err != nil {
				return err
			}
			if err := a.confirm(reveal, "This reveals the complete solution and is recorded in the session.", "reveal"); err != nil {
				return err
			}
			text, err := e.Solution(s)
			if err != nil {
				return err
			}
			if a.json {
				a.printJSON("solution", map[string]string{"markdown": text})
				return nil
			}
			fmt.Fprintln(a.out, text)
			return nil
		},
	}
	cmd.Flags().BoolVar(&reveal, "reveal", false, "reveal without a prompt")
	return cmd
}

func (a *app) resetCmd() *cobra.Command {
	var ttl, wait time.Duration
	var yes, acceptCost bool
	cmd := &cobra.Command{
		Use: "reset", Short: "Destroy the session and deploy the same scenario again", Args: args(0),
		Long: "Restores the broken starting state by destroying the session and deploying a new\none. That is a second deployment with its own cost, lifetime and approval.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			e, s, err := a.current()
			if err != nil {
				return err
			}
			sc, err := e.Catalog.Get(s.ScenarioID)
			if err != nil {
				return err
			}
			if ttl == 0 {
				ttl = s.ExpiresAt.Sub(s.CreatedAt)
			}
			if err := e.CheckPolicy(sc, s.Backend, ttl); err != nil {
				return err
			}
			fmt.Fprintf(a.err, "Session %s will be destroyed first. You then approve the cost of a new session.\n", s.ID)
			if err := a.confirm(yes, "Destroy the current session?", "yes"); err != nil {
				return err
			}
			if err := e.Destroy(cmd.Context(), s, wait); err != nil {
				return err
			}
			return a.launch(cmd, e, sc, s.Backend, ttl, yes, acceptCost)
		},
	}
	cmd.Flags().DurationVar(&ttl, "ttl", 0, "lifetime of the new session (default: same as before)")
	cmd.Flags().DurationVar(&wait, "wait", engine.DefaultCleanupWait, "how long to wait for deletion")
	cmd.Flags().BoolVar(&yes, "yes", false, "approve destruction and the new deployment")
	cmd.Flags().BoolVar(&acceptCost, "accept-cost", false, "approve an estimate above your configured limits")
	return cmd
}

func (a *app) destroyCmd() *cobra.Command {
	var yes bool
	var wait time.Duration
	cmd := &cobra.Command{
		Use: "destroy", Short: "Remove the session and verify that nothing remains", Args: args(0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			e, s, err := a.current()
			if err != nil {
				return err
			}
			id := s.Identity()
			if s.Terminal() {
				fmt.Fprintf(a.err, "Session %s was already destroyed.\n", s.ID)
				return nil
			}
			fmt.Fprintf(a.err, "This deletes %s and %s in subscription %s.\n", id.ResourceGroupName, id.NodeResourceGroupName, s.SubscriptionID)
			if err := a.confirm(yes, "Destroy session "+s.ID+"?", "yes"); err != nil {
				return err
			}
			if err := e.Destroy(cmd.Context(), s, wait); err != nil {
				return err
			}
			if a.json {
				a.printJSON("session", view(s, e))
				return nil
			}
			fmt.Fprintf(a.out, "Session %s is destroyed. Azure confirms that no session resources remain.\n", s.ID)
			return nil
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "approve without a prompt")
	cmd.Flags().DurationVar(&wait, "wait", engine.DefaultCleanupWait, "how long to wait for Azure to finish")
	return cmd
}

func (a *app) cleanupCmd() *cobra.Command {
	var dryRun, yes bool
	var wait time.Duration
	cmd := &cobra.Command{
		Use: "cleanup", Short: "Remove expired or orphaned sessions using the cloud registry", Args: args(0),
		Long: "Works from the cloud-side session registry, so it also cleans up when local files\nare lost. It acts only on expired sessions and unfinished deletions, or on exactly\nthe session given with --session.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			e, err := a.newEngine(a)
			if err != nil {
				return err
			}
			if !dryRun {
				scope := "all expired or partly deleted sessions"
				if a.sessionID != "" {
					scope = "session " + a.sessionID
				}
				fmt.Fprintf(a.err, "This deletes %s in subscription %s.\n", scope, e.Config.Safety.SubscriptionID)
				if err := a.confirm(yes, "Continue?", "yes"); err != nil {
					return err
				}
			}
			actions, runErr := e.Cleanup(cmd.Context(), a.sessionID, dryRun, wait)
			if a.json {
				a.printJSON("cleanup", map[string]any{"dryRun": dryRun, "sessions": actions})
				return runErr
			}
			if len(actions) == 0 {
				fmt.Fprintln(a.out, "The registry has no matching open sessions.")
			}
			for _, x := range actions {
				fmt.Fprintf(a.out, "%s  %-15s expires %s  %s\n", x.SessionID, x.Phase, x.ExpiresAt.Local().Format("2006-01-02 15:04"), x.Result)
			}
			return runErr
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show what would be deleted")
	cmd.Flags().BoolVar(&yes, "yes", false, "approve without a prompt")
	cmd.Flags().DurationVar(&wait, "wait", engine.DefaultCleanupWait, "how long to wait per session")
	return cmd
}
