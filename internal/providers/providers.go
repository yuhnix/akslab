// Package providers defines the contract shared by the Terraform and Bicep
// provisioning adapters. Adapters deploy; they know nothing about scenarios.
package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/yuhnix/akslab/internal/safety"
)

// ErrUnsafePlan means a plan touches something the session does not own.
var ErrUnsafePlan = errors.New("refusing unsafe plan")

// Request is the backend-neutral provisioning input.
type Request struct {
	WorkDir       string         // private directory for sources and state
	Module        string         // Terraform directory or Bicep file inside the assets
	Name          string         // deployment name
	ResourceGroup string         // existing, ownership-verified target group
	Inputs        map[string]any // common input contract, camelCase keys
	Policy        ChangePolicy
}

// PlanSummary lists what a plan will change.
type PlanSummary struct {
	Creates  []string
	Updates  []string
	Warnings []string
}

// Provisioner is implemented by both backends.
type Provisioner interface {
	Preflight(ctx context.Context) error
	Plan(ctx context.Context, req Request) (PlanSummary, error)
	Apply(ctx context.Context, req Request) (json.RawMessage, error)
	Destroy(ctx context.Context, req Request) error
}

// ChangePolicy bounds the blast radius of a plan.
type ChangePolicy struct {
	SubscriptionID string
	ResourceGroup  string
	// AllowSubscriptionScope permits subscription-level resources that are in no
	// resource group. Only the bootstrap needs it.
	AllowSubscriptionScope bool
	// AllowUpdate permits in-place updates of resources inside the scope.
	AllowUpdate bool
}

// CheckID verifies that an ARM ID is inside the permitted scope.
func (p ChangePolicy) CheckID(id string) error {
	if safety.InScope(id, safety.ResourceGroupID(p.SubscriptionID, p.ResourceGroup)) {
		return nil
	}
	if p.AllowSubscriptionScope && safety.InScope(id, "/subscriptions/"+p.SubscriptionID) && !strings.Contains(strings.ToLower(id), "/resourcegroups/") {
		return nil
	}
	return fmt.Errorf("%w: %s is outside %s", ErrUnsafePlan, id, p.ResourceGroup)
}

// Materialize writes the infrastructure sources a module needs to
// WorkDir/src, replacing an earlier copy. Relative module paths keep working
// because the tree layout is preserved.
func Materialize(assets fs.FS, req Request, infraDir string) (moduleDir string, err error) {
	src := filepath.Join(req.WorkDir, "src")
	if err := os.RemoveAll(src); err != nil {
		return "", err
	}
	dir := req.Module
	if path.Ext(dir) != "" {
		dir = path.Dir(dir)
	}
	for _, root := range []string{infraDir, dir} {
		err := fs.WalkDir(assets, root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			target := filepath.Join(src, filepath.FromSlash(p))
			if d.IsDir() {
				return os.MkdirAll(target, 0o700)
			}
			if strings.HasSuffix(p, ".tftest.hcl") {
				return nil
			}
			raw, err := fs.ReadFile(assets, p)
			if err != nil {
				return err
			}
			return os.WriteFile(target, raw, 0o600)
		})
		if err != nil {
			return "", err
		}
	}
	return filepath.Join(src, filepath.FromSlash(dir)), nil
}
