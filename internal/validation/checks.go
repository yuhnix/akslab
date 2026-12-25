package validation

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/kubernetes"
)

const propagation = "Azure permission changes can take several minutes to apply; if you just changed one, wait and check again."

// pullRole passes when the kubelet identity can pull from this registry and only
// that.
func pullRole(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	res, err := t.Outputs.Resource(p.Registry)
	if err != nil {
		return verdict{}, err
	}
	reg, err := t.Azure.GetRegistry(ctx, res.ResourceID)
	if err != nil {
		return verdict{}, err
	}
	if !reg.ClassicRBAC() {
		return fail("The registry's role assignment mode was changed. This exercise must be solved in its original mode.", "mode "+reg.Properties.RoleAssignmentMode)
	}
	grants, complete, err := t.Azure.EffectiveGrants(ctx, res.ResourceID, t.Outputs.AKS.KubeletObjectID)
	if err != nil {
		return verdict{}, err
	}
	narrow, excessive := splitGrants(grants, res.ResourceID)
	switch {
	case len(excessive) > 0:
		return fail("Registry access exists, but it is broader than needed.", describe(excessive, complete)...)
	case len(narrow) == 0:
		return fail("No suitable registry permission was found. "+propagation, describe(nil, complete)...)
	}
	return pass("Registry permission is present and narrowly scoped.", describe(narrow, complete)...)
}

// secureAuthentication passes while no credential-based or over-privileged way
// into the registry exists.
func secureAuthentication(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	res, err := t.Outputs.Resource(p.Registry)
	if err != nil {
		return verdict{}, err
	}
	reg, err := t.Azure.GetRegistry(ctx, res.ResourceID)
	if err != nil {
		return verdict{}, err
	}
	var problems []string
	if reg.Properties.AdminUserEnabled {
		problems = append(problems, "the registry admin user is enabled")
	}
	if reg.Properties.AnonymousPull {
		problems = append(problems, "anonymous pull is enabled")
	}
	tokens, err := t.Azure.ListRegistryTokens(ctx, res.ResourceID)
	if err != nil {
		return verdict{}, err
	}
	for _, name := range tokens {
		problems = append(problems, "registry token "+name+" exists")
	}
	w := t.Scenario.Spec.Workload
	st, err := kubernetes.InspectDeployment(ctx, t.Kube, w.Namespace, w.Deployment)
	if err != nil {
		return verdict{}, err
	}
	for _, s := range st.PullSecrets {
		problems = append(problems, "image pull secret configured on "+s)
	}
	for _, s := range st.RegistrySecrets {
		problems = append(problems, "registry credential stored in secret "+s)
	}
	grants, complete, err := t.Azure.EffectiveGrants(ctx, res.ResourceID, t.Outputs.AKS.KubeletObjectID)
	if err != nil {
		return verdict{}, err
	}
	_, excessive := splitGrants(grants, res.ResourceID)
	problems = append(problems, describe(excessive, true)...)
	if len(problems) > 0 {
		return fail("Registry authentication was weakened.", problems...)
	}
	return pass("No shared credentials, anonymous access or excessive privileges found.", describe(nil, complete)...)
}

// deploymentReady passes when the original workload runs the private image.
func deploymentReady(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	ref, _, err := t.imageRef(p)
	if err != nil {
		return verdict{}, err
	}
	w := t.Scenario.Spec.Workload
	deadline := time.Now().Add(p.Timeout())
	for {
		st, err := kubernetes.InspectDeployment(ctx, t.Kube, w.Namespace, w.Deployment)
		if err != nil {
			return verdict{}, err
		}
		if !slices.Equal(st.Images, []string{ref}) {
			return fail("The Deployment no longer uses the original private image.", "images: "+strings.Join(st.Images, ", "))
		}
		if st.Replicas != w.Replicas {
			return fail("The Deployment does not have its original replica count.", fmt.Sprintf("%d replicas configured, %d expected", st.Replicas, w.Replicas))
		}
		evidence := fmt.Sprintf("%d of %d replicas ready", st.Ready, w.Replicas)
		if st.Current && st.Ready == w.Replicas && st.Updated == w.Replicas {
			return pass("The Deployment runs the private image on every replica.", evidence)
		}
		pull, _, err := kubernetes.PullFailure(ctx, t.Kube, w.Namespace, w.Deployment)
		if err != nil {
			return verdict{}, err
		}
		if pull != kubernetes.PullUnknown {
			return fail("The Pods cannot start because their image cannot be pulled.", evidence)
		}
		if !time.Now().Before(deadline) {
			return fail("The Deployment is not ready. If Pods are still starting, check again shortly.", evidence)
		}
		select {
		case <-ctx.Done():
			return verdict{}, ctx.Err()
		case <-time.After(kubernetes.PollInterval):
		}
	}
}

// imagePullProbe proves that a new Pod can pull now. Pods that already run could
// be using a cached image.
func imagePullProbe(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	ref, digest, err := t.imageRef(p)
	if err != nil {
		return verdict{}, err
	}
	w := t.Scenario.Spec.Workload
	res, err := kubernetes.PullProbe(ctx, t.Kube, w.Namespace, w.ServiceAccount, ref, p.Timeout())
	if err != nil {
		return verdict{}, err
	}
	switch {
	case len(res.PullSecrets) > 0:
		return fail("New Pods receive image pull secrets; the pull must work without them.", "secrets: "+strings.Join(res.PullSecrets, ", "))
	case res.Pull == kubernetes.PullUnauthorized:
		return fail("The registry refused a fresh pull. "+propagation, res.Message)
	case !res.Running:
		return fail("A new Pod could not run the private image.", res.Message)
	case !kubernetes.MatchesDigest(res.ImageID, digest):
		return fail("A new Pod ran a different image than expected.", "image ID "+res.ImageID)
	}
	return pass("A new Pod pulled and started the private image.", "image ID "+res.ImageID)
}
