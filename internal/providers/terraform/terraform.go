// Package terraform provisions through a pinned Terraform configuration with an
// isolated local state per session.
package terraform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/yuhnix/akslab/internal/execx"
	"github.com/yuhnix/akslab/internal/providers"
)

// Adapter implements providers.Provisioner.
type Adapter struct {
	Assets fs.FS
	Exec   execx.Runner
}

const (
	stateFile = "terraform.tfstate"
	varsFile  = "akslab.auto.tfvars.json"
	planFile  = "akslab.tfplan"
)

// Preflight checks that a supported Terraform is installed.
func (a *Adapter) Preflight(ctx context.Context) error {
	out, err := a.Exec.Run(ctx, execx.Cmd{Name: "terraform", Args: []string{"version", "-json"}, Env: env(""), Timeout: 30 * time.Second})
	if err != nil {
		return fmt.Errorf("terraform is not usable: %w", err)
	}
	var v struct {
		Version string `json:"terraform_version"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return fmt.Errorf("terraform version: %w", err)
	}
	var major, minor int
	if _, err := fmt.Sscanf(v.Version, "%d.%d", &major, &minor); err != nil || major != 1 || minor < 9 {
		return fmt.Errorf("terraform %s is not supported, install 1.9 or later", v.Version)
	}
	return nil
}

func env(dataDir string) map[string]string {
	e := map[string]string{"TF_IN_AUTOMATION": "1", "TF_INPUT": "0", "CHECKPOINT_DISABLE": "1"}
	if dataDir != "" {
		e["TF_DATA_DIR"] = dataDir
	}
	return e
}

func (a *Adapter) run(ctx context.Context, req providers.Request, dir string, timeout time.Duration, args ...string) ([]byte, error) {
	return a.Exec.Run(ctx, execx.Cmd{Name: "terraform", Args: args, Dir: dir, Env: env(filepath.Join(req.WorkDir, "data")), Timeout: timeout})
}

func (a *Adapter) prepare(ctx context.Context, req providers.Request) (string, error) {
	dir, err := providers.Materialize(a.Assets, req, "infra/terraform")
	if err != nil {
		return "", err
	}
	vars := make(map[string]any, len(req.Inputs))
	for k, v := range req.Inputs {
		vars[SnakeCase(k)] = v
	}
	backend := map[string]any{"terraform": map[string]any{"backend": map[string]any{"local": map[string]any{"path": filepath.Join(req.WorkDir, stateFile)}}}}
	for name, content := range map[string]any{varsFile: vars, "akslab_backend.tf.json": backend} {
		raw, err := json.MarshalIndent(content, "", "  ")
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0o600); err != nil {
			return "", err
		}
	}
	_, err = a.run(ctx, req, dir, 10*time.Minute, "init", "-input=false", "-no-color", "-lockfile=readonly")
	return dir, err
}

// Plan creates a saved plan and rejects it if it leaves the permitted scope.
func (a *Adapter) Plan(ctx context.Context, req providers.Request) (providers.PlanSummary, error) {
	var sum providers.PlanSummary
	dir, err := a.prepare(ctx, req)
	if err != nil {
		return sum, err
	}
	plan := filepath.Join(req.WorkDir, planFile)
	if _, err := a.run(ctx, req, dir, 15*time.Minute, "plan", "-input=false", "-no-color", "-lock-timeout=30s", "-out="+plan); err != nil {
		return sum, err
	}
	raw, err := a.run(ctx, req, dir, 2*time.Minute, "show", "-json", plan)
	if err != nil {
		return sum, err
	}
	return InspectPlan(raw, req.Policy)
}

// InspectPlan applies the change policy to `terraform show -json` output.
func InspectPlan(raw []byte, policy providers.ChangePolicy) (providers.PlanSummary, error) {
	var sum providers.PlanSummary
	var plan struct {
		FormatVersion   string `json:"format_version"`
		ResourceChanges []struct {
			Address string `json:"address"`
			Mode    string `json:"mode"`
			Change  struct {
				Actions      []string       `json:"actions"`
				After        map[string]any `json:"after"`
				AfterUnknown map[string]any `json:"after_unknown"`
			} `json:"change"`
		} `json:"resource_changes"`
	}
	if err := json.Unmarshal(raw, &plan); err != nil {
		return sum, fmt.Errorf("terraform plan: %w", err)
	}
	if plan.FormatVersion == "" {
		return sum, errors.New("terraform plan has no format version")
	}
	for _, rc := range plan.ResourceChanges {
		actions := rc.Change.Actions
		switch {
		case rc.Mode == "data", slices.Equal(actions, []string{"no-op"}), slices.Equal(actions, []string{"read"}):
			continue
		case slices.Equal(actions, []string{"create"}):
			sum.Creates = append(sum.Creates, rc.Address)
		case slices.Equal(actions, []string{"update"}) && policy.AllowUpdate:
			sum.Updates = append(sum.Updates, rc.Address)
		default:
			return sum, fmt.Errorf("%w: %s would be changed with %s", providers.ErrUnsafePlan, rc.Address, strings.Join(actions, "+"))
		}

		located := false
		if group, ok := rc.Change.After["resource_group_name"].(string); ok {
			located = true
			if !strings.EqualFold(group, policy.ResourceGroup) {
				return sum, fmt.Errorf("%w: %s targets resource group %s", providers.ErrUnsafePlan, rc.Address, group)
			}
		}
		for _, attr := range LocatingIDs {
			if id, ok := rc.Change.After[attr].(string); ok {
				located = true
				if err := policy.CheckID(id); err != nil {
					return sum, fmt.Errorf("%s: %w", rc.Address, err)
				}
			} else if unknown, _ := rc.Change.AfterUnknown[attr].(bool); unknown {
				located = true // a resource created by this plan; verified after apply
			}
		}
		if !located {
			return sum, fmt.Errorf("%w: cannot determine where %s would be created", providers.ErrUnsafePlan, rc.Address)
		}
	}
	return sum, nil
}

// Apply applies the exact plan that was inspected and returns the contract output.
func (a *Adapter) Apply(ctx context.Context, req providers.Request) (json.RawMessage, error) {
	dir := a.moduleDir(req)
	plan := filepath.Join(req.WorkDir, planFile)
	if _, err := a.run(ctx, req, dir, 60*time.Minute, "apply", "-input=false", "-no-color", "-lock-timeout=30s", plan); err != nil {
		return nil, err
	}
	_ = os.Remove(plan)
	state, err := a.run(ctx, req, dir, 2*time.Minute, "show", "-json")
	if err != nil {
		return nil, err
	}
	if err := InspectState(state, req.Policy); err != nil {
		return nil, err
	}
	raw, err := a.run(ctx, req, dir, 2*time.Minute, "output", "-json", "akslab")
	return raw, err
}

// LocatingIDs are attributes that name the parent of a resource, or what it applies
// to, for resources without a resource group of their own.
var LocatingIDs = []string{
	"scope", "subscription_id", "storage_account_id", "automation_account_id", "subnet_id", "virtual_network_id", "remote_virtual_network_id",
	"route_table_id", "network_security_group_id", "user_assigned_identity_id", "private_dns_zone_id", "firewall_policy_id",
}

type module struct {
	Resources []struct {
		Address string         `json:"address"`
		Mode    string         `json:"mode"`
		Values  map[string]any `json:"values"`
	} `json:"resources"`
	ChildModules []module `json:"child_modules"`
}

// InspectState verifies that every applied resource ended up in scope.
func InspectState(raw []byte, policy providers.ChangePolicy) error {
	var state struct {
		Values struct {
			Root module `json:"root_module"`
		} `json:"values"`
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		return fmt.Errorf("terraform state: %w", err)
	}
	var walk func(m module) error
	walk = func(m module) error {
		for _, r := range m.Resources {
			if r.Mode == "data" {
				continue
			}
			id, _ := r.Values["id"].(string)
			if arm, ok := r.Values["resource_manager_id"].(string); ok && arm != "" {
				id = arm
			}
			if err := policy.CheckID(id); err != nil {
				return fmt.Errorf("%s: %w", r.Address, err)
			}
		}
		for _, c := range m.ChildModules {
			if err := walk(c); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(state.Values.Root)
}

// Destroy removes what is in the state. A missing state means there is nothing
// Terraform knows about; the caller removes the resource group in any case.
func (a *Adapter) Destroy(ctx context.Context, req providers.Request) error {
	info, err := os.Stat(filepath.Join(req.WorkDir, stateFile))
	if errors.Is(err, fs.ErrNotExist) || err == nil && info.Size() == 0 {
		return nil
	}
	if err != nil {
		return err
	}
	dir, err := a.prepare(ctx, req)
	if err != nil {
		return err
	}
	_, err = a.run(ctx, req, dir, 30*time.Minute, "destroy", "-input=false", "-no-color", "-auto-approve", "-lock-timeout=60s")
	return err
}

func (a *Adapter) moduleDir(req providers.Request) string {
	return filepath.Join(req.WorkDir, "src", filepath.FromSlash(req.Module))
}

var upper = regexp.MustCompile(`[A-Z]`)

// SnakeCase maps contract input names to Terraform variable names.
func SnakeCase(s string) string {
	return upper.ReplaceAllStringFunc(s, func(m string) string { return "_" + strings.ToLower(m) })
}
