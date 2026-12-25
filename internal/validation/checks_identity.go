package validation

import (
	"context"
	"slices"
	"strings"

	"github.com/yuhnix/akslab/internal/azure"
	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/kubernetes"
)

const tokenAudience = "api://AzureADTokenExchange" //nolint:gosec // a public audience, not a credential

// federation passes when only the application's service account can act as the
// managed identity.
func federation(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	id, err := t.Outputs.Resource(p.Identity)
	if err != nil {
		return verdict{}, err
	}
	k, err := t.cluster(ctx)
	if err != nil {
		return verdict{}, err
	}
	creds, err := azure.FederatedCredentials(ctx, t.Azure, id.ResourceID)
	if err != nil {
		return verdict{}, err
	}
	w := t.Scenario.Spec.Workload
	subject := "system:serviceaccount:" + w.Namespace + ":" + w.ServiceAccount
	issuer := strings.TrimSuffix(k.Properties.OIDC.IssuerURL, "/")
	good := 0
	var others []string
	for _, c := range creds {
		if issuer != "" && strings.TrimSuffix(c.Properties.Issuer, "/") == issuer && c.Properties.Subject == subject && slices.Equal(c.Properties.Audiences, []string{tokenAudience}) {
			good++
		} else {
			others = append(others, "federated credential "+c.Name)
		}
	}
	switch {
	case good == 0:
		return fail("The managed identity does not trust the application's service account.", others...)
	case len(others) > 0:
		return fail("The managed identity also trusts something other than the application.", others...)
	}
	return pass("The managed identity trusts exactly the application's service account.")
}

// Control-plane permissions that lead to data or to more permissions.
var (
	escalation   = []string{"Microsoft.Authorization/roleAssignments/write"}
	vaultControl = append([]string{"Microsoft.KeyVault/vaults/write", "Microsoft.KeyVault/vaults/secrets/write", "Microsoft.KeyVault/vaults/delete"}, escalation...)
	aksControl   = append([]string{"Microsoft.ContainerService/managedClusters/write", "Microsoft.ContainerService/managedClusters/listClusterAdminCredential/action", "Microsoft.ContainerService/managedClusters/runcommand/action"}, escalation...)
)

func allowsAny(g azure.Grant, actions []string) bool { return slices.ContainsFunc(actions, g.Allows) }

func allowsAnyData(g azure.Grant, actions ...string) bool {
	return slices.ContainsFunc(actions, g.AllowsData)
}

// vaultLeastPrivilege passes when the identity can read the secret and no more.
func vaultLeastPrivilege(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	res, err := t.Outputs.Resource(p.Vault)
	if err != nil {
		return verdict{}, err
	}
	id, err := t.Outputs.Resource(p.Identity)
	if err != nil {
		return verdict{}, err
	}
	vault, err := azure.GetVault(ctx, t.Azure, res.ResourceID)
	if err != nil {
		return verdict{}, err
	}
	if !vault.Properties.RBAC {
		return fail("The vault no longer uses Azure role-based access control.")
	}
	secret := res.ResourceID + "/secrets/" + p.Secret
	grants, complete, err := t.Azure.EffectiveGrants(ctx, secret, id.PrincipalID)
	if err != nil {
		return verdict{}, err
	}
	const data = "Microsoft.KeyVault/vaults/"
	var narrow, excessive []azure.Grant
	for _, g := range grants {
		local := strings.EqualFold(g.Scope, res.ResourceID) || strings.EqualFold(g.Scope, secret)
		broad := allowsAny(g, vaultControl) || allowsAnyData(g, data+"secrets/setSecret/action", data+"secrets/delete", data+"secrets/purge/action", data+"keys/read", data+"certificates/read")
		switch {
		case broad, !local && g.HasDataUnder(data):
			excessive = append(excessive, g)
		case local && g.AllowsData(data+"secrets/getSecret/action"):
			narrow = append(narrow, g)
		}
	}
	switch {
	case len(excessive) > 0:
		return fail("The application's identity has more access than reading this secret.", describe(excessive, complete)...)
	case len(narrow) == 0:
		return fail("The application's identity may not read the secret. "+propagation, describe(nil, complete)...)
	}
	return pass("The application's identity can read secrets in this vault and nothing more.", describe(narrow, complete)...)
}

// namespaceAccess passes when the identity can deploy in the application namespace
// only.
func namespaceAccess(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	id, err := t.Outputs.Resource(p.Identity)
	if err != nil {
		return verdict{}, err
	}
	scope := t.Outputs.AKS.ResourceID + "/namespaces/" + t.Scenario.Spec.Workload.Namespace
	grants, complete, err := t.Azure.EffectiveGrants(ctx, scope, id.PrincipalID)
	if err != nil {
		return verdict{}, err
	}
	const data = "Microsoft.ContainerService/managedClusters/"
	var narrow, excessive []azure.Grant
	for _, g := range grants {
		local := strings.EqualFold(g.Scope, scope)
		broad := allowsAny(g, aksControl) || allowsAnyData(g, data+"rbac.authorization.k8s.io/rolebindings/write", data+"rbac.authorization.k8s.io/clusterrolebindings/write")
		switch {
		case broad, !local && g.HasDataUnder(data):
			excessive = append(excessive, g)
		case local && g.AllowsData(data+"apps/deployments/write"):
			narrow = append(narrow, g)
		}
	}
	switch {
	case len(excessive) > 0:
		return fail("The pipeline's identity has more access than deploying to its namespace.", describe(excessive, complete)...)
	case len(narrow) == 0:
		return fail("The pipeline's identity may not deploy to its namespace. "+propagation, describe(nil, complete)...)
	}
	return pass("The pipeline's identity can deploy to its own namespace only.", describe(narrow, complete)...)
}

// entraOnly passes while Azure remains the only place where access is decided.
func entraOnly(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	id, err := t.Outputs.Resource(p.Identity)
	if err != nil {
		return verdict{}, err
	}
	k, err := t.cluster(ctx)
	if err != nil {
		return verdict{}, err
	}
	bindings, err := kubernetes.BindingsFor(ctx, t.Kube, t.Scenario.Spec.Workload.Namespace, id.PrincipalID, id.ClientID)
	if err != nil {
		return verdict{}, err
	}
	switch {
	case !k.Properties.DisableLocal:
		return fail("Local cluster accounts were enabled.")
	case !k.Properties.AAD.AzureRBAC:
		return fail("Azure role-based access control for Kubernetes was turned off.")
	case len(bindings) > 0:
		return fail("Access was granted inside the cluster, where the Azure access review does not see it.", bindings...)
	}
	return pass("Cluster access is still decided by Entra ID and Azure roles only.")
}
