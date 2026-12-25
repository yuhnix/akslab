package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/yuhnix/akslab/internal/azure"
	"github.com/yuhnix/akslab/internal/config"
	"github.com/yuhnix/akslab/internal/pricing"
	"github.com/yuhnix/akslab/internal/providers"
	"github.com/yuhnix/akslab/internal/registry"
	"github.com/yuhnix/akslab/internal/safety"
	"github.com/yuhnix/akslab/internal/schema"
)

const (
	tagRole         = "akslab-role"
	budgetName      = "akslab-monthly"
	bootstrapSettle = 20 * time.Minute // role assignments need time to apply
)

var bootstrapProviders = []string{"Microsoft.Automation", "Microsoft.Storage"}

// BootstrapPlan is what the user approves before the expiry service is installed.
type BootstrapPlan struct {
	Backend       string
	Location      string
	BudgetEUR     int
	BudgetEmails  []string
	Subscription  azure.Subscription
	Operator      azure.Principal
	MonthlyCost   *pricing.Estimate
	AlreadyExists bool
}

// PrepareBootstrap validates the request and prices the persistent resources.
func (e *Engine) PrepareBootstrap(ctx context.Context, backend string, budgetEUR int, emails []string) (*BootstrapPlan, error) {
	p := e.Provisioners[backend]
	if p == nil {
		return nil, fmt.Errorf("unknown backend %q; choose terraform or bicep", backend)
	}
	installed := e.Config.Bootstrap
	if installed.Installed() && installed.Backend != backend {
		return nil, fmt.Errorf("the expiry service was installed with %s; uninstall it before switching backend", installed.Backend)
	}
	if budgetEUR < 0 || budgetEUR > 0 && len(emails) == 0 {
		return nil, errors.New("a budget needs a positive amount and at least one contact email address")
	}
	if err := p.Preflight(ctx); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPreflight, err)
	}
	plan := &BootstrapPlan{Backend: backend, Location: e.Config.Location, BudgetEUR: budgetEUR, BudgetEmails: emails, AlreadyExists: installed.Installed()}
	if installed.Location != "" {
		plan.Location = installed.Location
	}
	var err error
	if plan.Operator, err = e.Cloud.Whoami(ctx); err != nil {
		return nil, err
	}
	if plan.Subscription, err = e.Cloud.GetSubscription(ctx); err != nil {
		return nil, err
	}
	missing, err := e.Cloud.MissingActions(ctx, []string{
		"Microsoft.Resources/subscriptions/resourceGroups/write", "Microsoft.Authorization/roleAssignments/write",
		"Microsoft.Authorization/roleDefinitions/write", "Microsoft.Automation/automationAccounts/write", "Microsoft.Storage/storageAccounts/write",
	})
	if err != nil {
		return nil, err
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("%w: bootstrap needs Owner on the lab subscription; missing: %s", ErrPreflight, strings.Join(missing, ", "))
	}
	for _, ns := range bootstrapProviders {
		state, err := e.Cloud.ProviderState(ctx, ns)
		if err != nil {
			return nil, err
		}
		if state != "Registered" {
			return nil, fmt.Errorf("%w: resource provider %s is %s; run `az provider register --subscription %s --namespace %s`", ErrPreflight, ns, state, e.Config.Safety.SubscriptionID, ns)
		}
	}
	profile, err := pricing.LoadProfile(e.Assets, "expiry-service")
	if err != nil {
		return nil, err
	}
	plan.MonthlyCost, err = pricing.Calculate(ctx, e.Prices, pricing.Request{Profile: profile, Region: plan.Location, Duration: pricing.HoursPerMonth * time.Hour, Currency: e.Config.Pricing.Currency, TaxRate: e.Config.Pricing.TaxRateEstimate})
	return plan, err
}

// Bootstrap installs or updates the expiry service and proves that it works. It
// returns the configuration to save, also when only the health check failed.
func (e *Engine) Bootstrap(ctx context.Context, p *BootstrapPlan) (config.Bootstrap, error) {
	var none config.Bootstrap
	unlock, err := e.Store.Lock()
	if err != nil {
		return none, err
	}
	defer unlock()

	sub, group := e.Config.Safety.SubscriptionID, safety.ControlResourceGroup
	tags := map[string]string{safety.TagManaged: "true", tagRole: "control"}
	existing, err := e.Cloud.GetResourceGroup(ctx, group)
	switch {
	case errors.Is(err, azure.ErrNotFound):
		e.say("Creating resource group %s", group)
		if err := e.Cloud.CreateResourceGroup(ctx, group, p.Location, tags); err != nil {
			return none, err
		}
	case err != nil:
		return none, err
	case existing.Tags[safety.TagManaged] != "true" || existing.Tags[tagRole] != "control":
		return none, fmt.Errorf("%w: %s exists but was not created by AKSLab", safety.ErrOwnership, group)
	}

	if err := os.MkdirAll(e.Store.ControlDir(), 0o700); err != nil {
		return none, err
	}
	now := e.now().UTC()
	req := providers.Request{
		WorkDir: e.Store.ControlDir(), Module: "infra/" + p.Backend + "/bootstrap", Name: "akslab-bootstrap", ResourceGroup: group,
		Policy: providers.ChangePolicy{SubscriptionID: sub, ResourceGroup: group, AllowSubscriptionScope: true, AllowUpdate: true},
		Inputs: map[string]any{
			"subscriptionId": sub, "tenantId": e.Config.Safety.TenantID, "resourceGroupName": group, "location": p.Location, "tags": tags,
			"storageAccountName": "stakslab" + strings.ReplaceAll(safety.DeterministicGUID(sub, "registry"), "-", "")[:14],
			"operatorObjectId":   p.Operator.ObjectID, "operatorPrincipalType": p.Operator.Type,
			"janitorRoleDefinitionGuid": janitorRoleGUID(sub),
			"scheduleStartTime":         now.Add(30 * time.Minute).Truncate(time.Minute).Format(time.RFC3339),
			"monthlyBudgetAmount":       p.BudgetEUR, "budgetContactEmails": nonNil(p.BudgetEmails),
			"budgetStartDate": time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339),
		},
	}
	if p.Backend == "bicep" {
		req.Module += "/main.bicep"
	}
	e.say("Planning the expiry service with %s", p.Backend)
	if _, err := e.Provisioners[p.Backend].Plan(ctx, req); err != nil {
		return none, err
	}
	e.say("Installing the expiry service")
	raw, err := e.Provisioners[p.Backend].Apply(ctx, req)
	if err != nil {
		return none, err
	}
	if err := schema.ValidateJSON(schema.BootstrapOutputs, raw); err != nil {
		return none, fmt.Errorf("bootstrap output: %w", err)
	}
	var out struct {
		AutomationAccountID    string `json:"automationAccountId"`
		RuntimeEnvironmentName string `json:"runtimeEnvironmentName"`
		ScheduleName           string `json:"scheduleName"`
		JanitorPrincipalID     string `json:"janitorPrincipalId"`
		StorageAccountID       string `json:"storageAccountId"`
		TableEndpoint          string `json:"tableEndpoint"`
		TableName              string `json:"tableName"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return none, err
	}
	scope := safety.ResourceGroupID(sub, group)
	if !safety.InScope(out.AutomationAccountID, scope) || !safety.InScope(out.StorageAccountID, scope) {
		return none, fmt.Errorf("%w: bootstrap output is outside %s", safety.ErrOwnership, group)
	}
	boot := config.Bootstrap{
		Backend: p.Backend, Location: p.Location, ResourceGroup: group, AutomationAccountID: out.AutomationAccountID, JanitorPrincipalID: out.JanitorPrincipalID,
		StorageAccountID: out.StorageAccountID, TableEndpoint: out.TableEndpoint, TableName: out.TableName, InstalledAt: now.Truncate(time.Second),
	}

	content, version, err := Runbook(e.Assets)
	if err != nil {
		return boot, err
	}
	params := map[string]string{
		"SubscriptionId": sub, "TenantId": e.Config.Safety.TenantID, "TableEndpoint": strings.TrimRight(out.TableEndpoint, "/"),
		"TableName": out.TableName, "RunbookVersion": version, "Mode": "Sweep",
	}
	e.say("Publishing the janitor runbook %s", version)
	if err := e.Cloud.PublishRunbook(ctx, out.AutomationAccountID, p.Location, out.RuntimeEnvironmentName, out.ScheduleName, content, params); err != nil {
		return boot, err
	}
	if e.Registry, err = e.OpenRegistry(boot); err != nil {
		return boot, err
	}
	return boot, e.proveJanitor(ctx, out.AutomationAccountID, params)
}

// proveJanitor runs a dry run and a real sweep in Azure and waits for both to
// appear in the heartbeat. New role assignments make early attempts fail.
func (e *Engine) proveJanitor(ctx context.Context, account string, params map[string]string) error {
	ctx, cancel := context.WithTimeout(ctx, bootstrapSettle)
	defer cancel()
	for _, mode := range []string{"DryRun", "Sweep"} {
		e.say("Running the janitor once in Azure (%s)", mode)
		started := e.now().Add(-2 * time.Minute) // tolerate clock skew
		job := map[string]string{}
		for k, v := range params {
			job[k] = v
		}
		job["Mode"] = mode
		for {
			_, err := e.Cloud.RunRunbook(ctx, account, safety.NewNonce(), job)
			if err == nil {
				var beat *registry.Heartbeat
				if beat, err = e.Registry.Heartbeat(ctx); err == nil {
					at := beat.LastSweepAt
					if mode == "DryRun" {
						at = beat.LastDryRunAt
					}
					if at.After(started) {
						break
					}
					err = errors.New("the heartbeat was not updated")
				}
			}
			if werr := azure.Wait(ctx, e.poll()); werr != nil {
				return fmt.Errorf("the expiry service is installed but not healthy, run `akslab bootstrap` again: %w", err)
			}
		}
	}
	return nil
}

// ExpiryService reports whether the expiry service demonstrably works.
func (e *Engine) ExpiryService(ctx context.Context) Finding { return e.janitorHealth(ctx) }

// Uninstall removes the expiry service after every session is gone.
func (e *Engine) Uninstall(ctx context.Context) error {
	unlock, err := e.Store.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	if e.Registry == nil {
		return errors.New("the expiry service is not installed")
	}
	if err := e.noActiveSession(ctx, ""); err != nil {
		return err
	}
	group, err := e.Cloud.GetResourceGroup(ctx, safety.ControlResourceGroup)
	if err != nil && !errors.Is(err, azure.ErrNotFound) {
		return err
	}
	if err == nil && (group.Tags[safety.TagManaged] != "true" || group.Tags[tagRole] != "control") {
		return fmt.Errorf("%w: %s was not created by AKSLab", safety.ErrOwnership, group.Name)
	}
	e.say("Removing subscription-level role and budget")
	if err := errors.Join(
		e.Cloud.RemoveSubscriptionRole(ctx, janitorRoleGUID(e.Config.Safety.SubscriptionID), e.Config.Bootstrap.JanitorPrincipalID),
		e.Cloud.RemoveBudget(ctx, budgetName),
	); err != nil {
		return err
	}
	if err := e.Cloud.DeleteResourceGroup(ctx, safety.ControlResourceGroup); err != nil {
		return err
	}
	e.say("Waiting for Azure to delete %s", safety.ControlResourceGroup)
	for {
		if _, err := e.Cloud.GetResourceGroup(ctx, safety.ControlResourceGroup); errors.Is(err, azure.ErrNotFound) {
			return os.RemoveAll(e.Store.ControlDir())
		}
		if err := azure.Wait(ctx, e.poll()); err != nil {
			return fmt.Errorf("%w: %s", ErrCleanupPending, safety.ControlResourceGroup)
		}
	}
}

func janitorRoleGUID(subscriptionID string) string {
	return safety.DeterministicGUID(subscriptionID, "janitor-group-reader")
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
