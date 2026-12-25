// Package bicep provisions through a compiled Bicep template and a named ARM
// deployment at resource group scope.
package bicep

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/yuhnix/akslab/internal/azure"
	"github.com/yuhnix/akslab/internal/execx"
	"github.com/yuhnix/akslab/internal/providers"
)

// Deployments is the part of the ARM client this adapter needs.
type Deployments interface {
	WhatIf(ctx context.Context, group, name string, template json.RawMessage, params map[string]any) ([]azure.Change, error)
	Deploy(ctx context.Context, group, name string, template json.RawMessage, params map[string]any) (map[string]json.RawMessage, error)
	CancelDeployments(ctx context.Context, group string) error
}

// Adapter implements providers.Provisioner.
type Adapter struct {
	Assets fs.FS
	Exec   execx.Runner
	ARM    Deployments
}

// ScopeInputs are contract inputs that a Bicep deployment gets from its scope.
var ScopeInputs = []string{"subscriptionId", "tenantId", "resourceGroupName"}

// The version check would contact GitHub on every build.
var azEnv = map[string]string{"AZURE_BICEP_VERSION_CHECK": "false", "AZURE_CORE_COLLECT_TELEMETRY": "false"}

// Preflight checks that the Azure CLI has Bicep installed.
func (a *Adapter) Preflight(ctx context.Context) error {
	out, err := a.Exec.Run(ctx, execx.Cmd{Name: "az", Args: []string{"bicep", "version"}, Env: azEnv, Timeout: time.Minute})
	if err != nil {
		return fmt.Errorf("cannot use Bicep, run `az bicep install`: %w", err)
	}
	var major, minor int
	if _, err := fmt.Sscanf(strings.TrimSpace(string(out)), "Bicep CLI version %d.%d", &major, &minor); err == nil && major == 0 && minor < 40 {
		return fmt.Errorf("unsupported Bicep version 0.%d, run `az bicep upgrade`", minor)
	}
	return nil
}

func (a *Adapter) compile(ctx context.Context, req providers.Request) (json.RawMessage, map[string]any, error) {
	dir, err := providers.Materialize(a.Assets, req, "infra/bicep")
	if err != nil {
		return nil, nil, err
	}
	file := filepath.Join(dir, path.Base(req.Module))
	out, err := a.Exec.Run(ctx, execx.Cmd{Name: "az", Args: []string{"bicep", "build", "--file", file, "--stdout"}, Env: azEnv, Timeout: 3 * time.Minute})
	if err != nil {
		return nil, nil, err
	}
	if !json.Valid(out) {
		return nil, nil, errors.New("invalid output: Bicep did not produce a valid ARM template")
	}
	params := make(map[string]any, len(req.Inputs))
	for k, v := range req.Inputs {
		params[k] = v
	}
	for _, k := range ScopeInputs {
		delete(params, k)
	}
	return out, params, nil
}

// Plan compiles the template and rejects an unsafe what-if result.
func (a *Adapter) Plan(ctx context.Context, req providers.Request) (providers.PlanSummary, error) {
	template, params, err := a.compile(ctx, req)
	if err != nil {
		return providers.PlanSummary{}, err
	}
	changes, err := a.ARM.WhatIf(ctx, req.ResourceGroup, req.Name, template, params)
	if err != nil {
		return providers.PlanSummary{}, err
	}
	return InspectChanges(changes, req.Policy)
}

// InspectChanges applies the change policy to a what-if result. What-if cannot
// evaluate everything, so unsupported entries are reported rather than trusted.
func InspectChanges(changes []azure.Change, policy providers.ChangePolicy) (providers.PlanSummary, error) {
	var sum providers.PlanSummary
	for _, c := range changes {
		switch c.Type {
		case "Ignore", "NoChange", "NoEffect":
			continue // existing resources that the deployment does not touch
		case "Unsupported":
			sum.Warnings = append(sum.Warnings, "Azure cannot preview "+c.ResourceID)
			continue
		case "Create":
			sum.Creates = append(sum.Creates, c.ResourceID)
		case "Deploy", "Modify":
			if !policy.AllowUpdate {
				return sum, fmt.Errorf("%w: %s already exists and would be changed", providers.ErrUnsafePlan, c.ResourceID)
			}
			sum.Updates = append(sum.Updates, c.ResourceID)
		default:
			return sum, fmt.Errorf("%w: %s of %s", providers.ErrUnsafePlan, c.Type, c.ResourceID)
		}
		if err := policy.CheckID(c.ResourceID); err != nil {
			return sum, err
		}
	}
	return sum, nil
}

// Apply deploys the template and returns the contract output.
func (a *Adapter) Apply(ctx context.Context, req providers.Request) (json.RawMessage, error) {
	template, params, err := a.compile(ctx, req)
	if err != nil {
		return nil, err
	}
	outputs, err := a.ARM.Deploy(ctx, req.ResourceGroup, req.Name, template, params)
	if err != nil {
		return nil, err
	}
	raw, ok := outputs["akslab"]
	if !ok {
		return nil, errors.New("deployment has no akslab output")
	}
	return raw, nil
}

// Destroy stops running deployments. ARM deployments own no lifecycle: the caller
// removes the resource group.
func (a *Adapter) Destroy(ctx context.Context, req providers.Request) error {
	err := a.ARM.CancelDeployments(ctx, req.ResourceGroup)
	if errors.Is(err, azure.ErrNotFound) {
		return nil
	}
	return err
}
