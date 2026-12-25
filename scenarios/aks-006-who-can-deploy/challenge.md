# Request: let the release pipeline deploy

**Priority:** high | **Approximate duration:** 40 minutes

The orders team automates its releases. Its pipeline runs as Deployment
`release-agent` and uses a managed identity, without any stored credential. Signing
in works; the cluster then refuses every deployment. The agent tests this every ten
seconds with a dry run, so it never really deploys anything.

Security reviews access in Azure, not in the cluster: every permission has to be
visible as an Azure role assignment.

## Objective

Allow the pipeline's identity to create and update Deployments in namespace
`akslab-app`, and nowhere else.

## Constraints

- The access must be an Azure role assignment on the managed identity shown by
  `akslab context` (`IDENTITY`).
- No access to other namespaces, to the cluster as a whole, or to its Azure settings.
- The pipeline may not hand out permissions itself.
- No Kubernetes `RoleBinding` or `ClusterRoleBinding` for it, and no local accounts.
- Keep the agent, its service account and its image unchanged.

## Done when

- Deployment `release-agent` in namespace `akslab-app` is Ready.
- The identity can write Deployments in that namespace only.
- Azure RBAC for Kubernetes is still on and local accounts are still off.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
Azure permission changes can take a few minutes to take effect.
