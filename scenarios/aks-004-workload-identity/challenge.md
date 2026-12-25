# Incident: orders API cannot read its password

**Severity:** 2 | **Approximate duration:** 45 minutes

The orders API reads its database password from Azure Key Vault at runtime. It holds
no credential of its own: Entra ID exchanges its Kubernetes service account token
for an Azure token. Yesterday the application moved from namespace `orders` to
`akslab-app`. Since then it does not become Ready.

The vault was also rebuilt during the move. Its secret is in place.

## Objective

Restore the orders API's access to its secret, without any stored credential.

## Constraints

- Keep the application, its service account and its namespace unchanged.
- Use the existing managed identity and key vault.
- Do not store the password, or any other credential, in the cluster.
- The managed identity may be used by this application only, and may do nothing in
  the vault but read secrets.
- Keep the vault on Azure role-based access control.

## Done when

- Deployment `orders-api` in namespace `akslab-app` is Ready.
- The managed identity trusts exactly this application's service account.
- That identity has read access to secrets in this vault and nothing broader.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
Azure permission changes can take a few minutes to take effect.
