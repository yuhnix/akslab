package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/yuhnix/akslab/internal/azure"
	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/config"
	"github.com/yuhnix/akslab/internal/engine"
	"github.com/yuhnix/akslab/internal/safety"
)

func (a *app) initCmd() *cobra.Command {
	var location, tenant, vmSize string
	var ipRanges []string
	var yes, force bool
	cmd := &cobra.Command{
		Use: "init", Short: "Enroll a dedicated lab subscription (no Azure resources are created)", Args: args(0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !safety.ValidGUID(a.subscription) {
				return fmt.Errorf("%w: --subscription <id> is required; being signed in to a subscription does not enroll it", errUsage)
			}
			if !safety.ValidGUID(tenant) {
				return fmt.Errorf("%w: --tenant <id> is required; find it with `az account show --subscription %s --query tenantId`", errUsage, a.subscription)
			}
			path, err := a.configFile()
			if err != nil {
				return err
			}
			if _, err := os.Stat(path); err == nil && !force {
				return fmt.Errorf("%w: %s already exists; edit it, or use --force to replace it", errUsage, path)
			} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			if old, err := config.Load(path); err == nil && old.Bootstrap.Installed() {
				return fmt.Errorf("%w: an expiry service is installed; run `akslab bootstrap --uninstall` first", errUsage)
			}
			c := config.Default(a.subscription, tenant, strings.ToLower(location))
			c.Safety.AllowedVMSkus = []string{vmSize}
			if len(ipRanges) > 0 {
				c.Safety.AuthorizedIPRanges = ipRanges
			}
			if err := c.Validate(); err != nil {
				return fmt.Errorf("%w: %w", errUsage, err)
			}

			cred, err := azure.CLICredential(a.subscription)
			if err != nil {
				return err
			}
			client, err := azure.New(cred, a.subscription, tenant, azure.Options{})
			if err != nil {
				return err
			}
			who, err := client.Whoami(cmd.Context())
			if err != nil {
				return err
			}
			sub, err := client.GetSubscription(cmd.Context())
			if err != nil {
				return err
			}
			fmt.Fprintf(a.err, `Subscription  %s (%s)
Tenant        %s
Signed in as  %s %s
Region        %s

Use a subscription that holds nothing but labs. AKSLab creates billable resources
in it after separate approval, and deletes only the resource groups it created.

`, a.color(bold, sub.Name), sub.ID, sub.TenantID, strings.ToLower(who.Type), who.ObjectID, c.Location)
			if err := a.confirm(yes, "Enroll this subscription?", "yes"); err != nil {
				return err
			}
			if err := config.Save(path, c); err != nil {
				return err
			}
			if a.json {
				a.printJSON("init", map[string]string{"config": path, "subscriptionId": sub.ID, "tenantId": sub.TenantID})
				return nil
			}
			fmt.Fprintf(a.out, "Saved %s\nNext: akslab doctor, then akslab bootstrap\n", path)
			return nil
		},
	}
	cmd.Flags().StringVar(&location, "location", "westeurope", "Azure region for labs")
	cmd.Flags().StringVar(&tenant, "tenant", "", "Entra tenant ID of the subscription")
	cmd.Flags().StringVar(&vmSize, "vm-size", "Standard_D4as_v5", "node size, for example Standard_D4as_v6 if you have no v5 quota")
	cmd.Flags().StringSliceVar(&ipRanges, "authorized-ip", nil, "IPv4 CIDR allowed to reach lab API servers (repeatable)")
	cmd.Flags().BoolVar(&yes, "yes", false, "approve without a prompt")
	cmd.Flags().BoolVar(&force, "force", false, "replace an existing configuration")
	return cmd
}

func (a *app) doctorCmd() *cobra.Command {
	var iac, scenario string
	cmd := &cobra.Command{
		Use: "doctor", Short: "Check tools, sign-in, permissions, quota and the expiry service", Args: args(0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			e, err := a.newEngine(a)
			if err != nil {
				return err
			}
			sc, err := e.Catalog.Get(scenario)
			if err != nil {
				return err
			}
			backends := sc.Spec.Backends
			if iac != "" {
				if iac, err = backendFor(sc, iac); err != nil {
					return err
				}
				backends = []string{iac}
			}
			findings := e.Doctor(cmd.Context(), sc, backends)
			if a.json {
				a.printJSON("doctor", findings)
			} else {
				a.printFindings(findings)
			}
			if n := countSeverity(findings, engine.Blocker); n > 0 {
				return fmt.Errorf("%w: %d blocking problems", engine.ErrPreflight, n)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&iac, "iac", "", "check only this backend: terraform or bicep")
	cmd.Flags().StringVar(&scenario, "scenario", "aks-001", "scenario whose requirements to check")
	return cmd
}

func countSeverity(findings []engine.Finding, severity string) (n int) {
	for _, f := range findings {
		if f.Severity == severity {
			n++
		}
	}
	return n
}

func (a *app) printFindings(findings []engine.Finding) {
	colors := map[string]string{engine.OK: green, engine.Warning: yellow, engine.Blocker: red}
	for _, f := range findings {
		fmt.Fprintf(a.out, "%s %-34s %s\n", a.color(colors[f.Severity], fmt.Sprintf("%-8s", f.Severity)), f.Check, f.Detail)
		if f.Remedy != "" {
			fmt.Fprintf(a.out, "%-8s %-34s fix: %s\n", "", "", f.Remedy)
		}
	}
}

// backendFor checks the chosen backend. A scenario without one needs no choice.
func backendFor(sc *catalog.Scenario, iac string) (string, error) {
	if sc.Spec.StartsEmpty {
		return catalog.Manual, nil
	}
	return iac, knownBackend(iac)
}

func knownBackend(iac string) error {
	if iac != "terraform" && iac != "bicep" {
		return fmt.Errorf("%w: --iac must be terraform or bicep", errUsage)
	}
	return nil
}

func (a *app) bootstrapCmd() *cobra.Command {
	var iac string
	var emails []string
	var budget int
	var yes, uninstall bool
	cmd := &cobra.Command{
		Use: "bootstrap", Short: "Install, update or verify the cloud-side expiry service", Args: args(0),
		Long: `Installs the persistent expiry service in resource group rg-akslab-control: an
Automation account that sweeps hourly, a session registry in Table Storage and,
optionally, a budget alert. It is a prerequisite for starting labs, because it
removes expired sessions even when this computer is off.

Running it again updates the service and repeats the health check.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			e, err := a.newEngine(a)
			if err != nil {
				return err
			}
			if uninstall {
				return a.uninstall(cmd, e, yes)
			}
			if err := knownBackend(iac); err != nil {
				return err
			}
			p, err := e.PrepareBootstrap(cmd.Context(), iac, budget, emails)
			if err != nil {
				return err
			}
			fmt.Fprintf(a.err, `Expiry service
  Subscription   %s (%s)
  Region         %s
  Resource group %s (persistent)
  Backend        %s
  Monthly cost   about EUR %.2f including tax estimate, plus cents for storage
  Budget alert   %s

  Permissions of the service identity
  - read resource group metadata in this subscription
  - read and write the session registry
  - per lab, granted at start: Contributor on that lab's own resource groups

`, a.color(bold, p.Subscription.Name), p.Subscription.ID, p.Location, safety.ControlResourceGroup, p.Backend, p.MonthlyCost.Total, budgetText(p))
			if err := a.confirm(yes, "Install or update these persistent resources?", "yes"); err != nil {
				return err
			}
			if err := a.install(cmd.Context(), e, p); err != nil {
				return err
			}
			boot := e.Config.Bootstrap
			if a.json {
				a.printJSON("bootstrap", map[string]any{"resourceGroup": boot.ResourceGroup, "backend": boot.Backend, "healthy": true})
				return nil
			}
			fmt.Fprintln(a.out, "The expiry service is installed and completed a dry run and a sweep.")
			return nil
		},
	}
	cmd.Flags().StringVar(&iac, "iac", "bicep", "backend: terraform or bicep")
	cmd.Flags().IntVar(&budget, "budget", 0, "monthly budget alert in the billing currency (0: none)")
	cmd.Flags().StringSliceVar(&emails, "budget-email", nil, "contact for budget alerts (repeatable)")
	cmd.Flags().BoolVar(&yes, "yes", false, "approve without a prompt")
	cmd.Flags().BoolVar(&uninstall, "uninstall", false, "remove the expiry service after all sessions are gone")
	return cmd
}

// install runs an approved bootstrap and remembers the result.
func (a *app) install(ctx context.Context, e *engine.Engine, p *engine.BootstrapPlan) error {
	boot, err := e.Bootstrap(ctx, p)
	if boot.Installed() { // keep the reference even when only the health check failed
		e.Config.Bootstrap = boot
		return errors.Join(err, a.saveConfig(e.Config))
	}
	return err
}

func budgetText(p *engine.BootstrapPlan) string {
	if p.BudgetEUR == 0 {
		return "none (add with --budget and --budget-email)"
	}
	return fmt.Sprintf("%d per month at 50, 80 and 100%% to %s; alerts do not stop spending", p.BudgetEUR, strings.Join(p.BudgetEmails, ", "))
}

func (a *app) saveConfig(c config.Config) error {
	path, err := a.configFile()
	if err != nil {
		return err
	}
	return config.Save(path, c)
}

func (a *app) uninstall(cmd *cobra.Command, e *engine.Engine, yes bool) error {
	fmt.Fprintf(a.err, "This deletes %s, its session registry and the expiry service in subscription %s.\n", safety.ControlResourceGroup, e.Config.Safety.SubscriptionID)
	if err := a.confirm(yes, "Uninstall?", "uninstall"); err != nil {
		return err
	}
	if err := e.Uninstall(cmd.Context()); err != nil {
		return err
	}
	e.Config.Bootstrap = config.Bootstrap{}
	if err := a.saveConfig(e.Config); err != nil {
		return err
	}
	if a.json {
		a.printJSON("bootstrap", map[string]any{"uninstalled": true})
		return nil
	}
	fmt.Fprintln(a.out, "The expiry service was removed. No labs can be started until you bootstrap again.")
	return nil
}

func minutes(d time.Duration) string {
	h, m := int(d.Hours()), int(d.Minutes())%60
	switch {
	case h == 0:
		return fmt.Sprintf("%dm", m)
	case m == 0:
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dh%dm", h, m)
}
