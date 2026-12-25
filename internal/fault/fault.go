// Package fault runs a scenario's trusted setup operations and proves that the
// intended starting fault is really there before the exercise begins.
package fault

import (
	"context"
	"errors"
	"fmt"
	"time"

	k8s "k8s.io/client-go/kubernetes"

	"github.com/yuhnix/akslab/internal/azure"
	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/kubernetes"
	"github.com/yuhnix/akslab/internal/session"
)

// ErrNotDemonstrated means the environment does not show the intended fault, so
// the exercise would be misleading.
var ErrNotDemonstrated = errors.New("the intended starting state could not be demonstrated")

// Azure is the access that setup operations need.
type Azure interface {
	EffectiveGrants(ctx context.Context, scope, principalID string) (grants []azure.Grant, complete bool, err error)
	ImportImage(ctx context.Context, registryID, source, repository, tag string) error
	VerifyImage(ctx context.Context, loginServer, repository, digest string) error
}

// Target is the verified session being set up.
type Target struct {
	Scenario *catalog.Scenario
	Outputs  session.Outputs
	Azure    Azure
	Kube     k8s.Interface
	Report   func(string)
}

type operation func(ctx context.Context, t Target, p catalog.Params) error

// operations maps the types in schemas/scenario-v1.schema.json to code.
var operations = map[string]operation{
	"acr.assertNoPullGrant": assertNoPullGrant,
	"acr.importImage":       importImage,
	"kubernetes.apply":      apply,
	"expectInitialState":    expectInitialState,
}

// Run executes the setup operations in order and stops at the first problem.
func Run(ctx context.Context, t Target) error {
	for i, op := range t.Scenario.Spec.Setup.Operations {
		fn, ok := operations[op.Type]
		if !ok {
			return fmt.Errorf("no implementation for setup operation %q", op.Type)
		}
		if err := fn(ctx, t, op.Params); err != nil {
			return fmt.Errorf("setup step %d (%s): %w", i+1, op.Type, err)
		}
	}
	return nil
}

func (t Target) registry(name string) (session.Resource, error) {
	r, ok := t.Outputs.Resources[name]
	if !ok {
		return r, fmt.Errorf("session has no resource %q", name)
	}
	return r, nil
}

// assertNoPullGrant detects inherited permissions that would hide the fault.
func assertNoPullGrant(ctx context.Context, t Target, p catalog.Params) error {
	reg, err := t.registry(p.Registry)
	if err != nil {
		return err
	}
	grants, _, err := t.Azure.EffectiveGrants(ctx, reg.ResourceID, t.Outputs.AKS.KubeletObjectID)
	if err != nil {
		return err
	}
	for _, g := range grants {
		if g.GivesPull() {
			return fmt.Errorf("%w: role %q at %s already applies to the cluster", ErrNotDemonstrated, g.RoleName, g.Scope)
		}
	}
	return nil
}

func importImage(ctx context.Context, t Target, p catalog.Params) error {
	reg, err := t.registry(p.Registry)
	if err != nil {
		return err
	}
	img, ok := t.Scenario.Image(p.Image)
	if !ok {
		return fmt.Errorf("unknown image %q", p.Image)
	}
	t.Report("Importing the application image into the private registry")
	if err := t.Azure.ImportImage(ctx, reg.ResourceID, img.Source, img.Repository, img.Tag); err != nil {
		return err
	}
	return t.Azure.VerifyImage(ctx, reg.LoginServer, img.Repository, img.Digest())
}

func apply(ctx context.Context, t Target, p catalog.Params) error {
	reg, err := t.registry(p.Registry)
	if err != nil {
		return err
	}
	raw, err := t.Scenario.ReadFile(p.Manifest)
	if err != nil {
		return err
	}
	values := map[string]string{}
	for _, img := range t.Scenario.Spec.Images {
		values["image."+img.Name] = img.PrivateRef(reg.LoginServer)
	}
	// Comments may mention placeholders; only the YAML content is rendered.
	manifest, err := kubernetes.Render(stripComments(raw), values)
	if err != nil {
		return err
	}
	t.Report("Deploying the workload")
	return kubernetes.Apply(ctx, t.Kube, manifest, t.Scenario.Spec.Workload.Namespace)
}

// expectInitialState waits until the Pods show the intended failure for the
// intended reason.
func expectInitialState(ctx context.Context, t Target, p catalog.Params) error {
	if p.Condition != "registryAuthenticationFailure" {
		return fmt.Errorf("unknown initial condition %q", p.Condition)
	}
	t.Report("Verifying the starting state")
	w := t.Scenario.Spec.Workload
	ctx, cancel := context.WithTimeout(ctx, p.Timeout())
	defer cancel()
	last := "no Pod reported a result"
	for {
		status, message, err := kubernetes.PullFailure(ctx, t.Kube, w.Namespace, w.Deployment)
		switch {
		case err != nil && ctx.Err() == nil:
			return err
		case status == kubernetes.PullUnauthorized:
			return nil
		case status == kubernetes.PullMissing:
			return fmt.Errorf("%w: the image is missing: %s", ErrNotDemonstrated, message)
		case status == kubernetes.PullOther:
			last = message
		}
		if st, err := kubernetes.InspectDeployment(ctx, t.Kube, w.Namespace, w.Deployment); err == nil && st.Ready > 0 {
			return fmt.Errorf("%w: the workload started successfully", ErrNotDemonstrated)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w within %s: %s", ErrNotDemonstrated, p.Timeout(), last)
		case <-time.After(kubernetes.PollInterval):
		}
	}
}
