# Solution: Secrets Without Secrets

## Root cause

Two things broke, one behind the other.

1. **Sign-in.** The federated credential of the managed identity trusts the subject
   `system:serviceaccount:orders:orders-api`. After the move the application presents
   `system:serviceaccount:akslab-app:orders-api`, so Entra ID finds no match.
2. **Authorization.** The managed identity has no role on the rebuilt vault, so the
   vault answers 403 as soon as the sign-in works.

## Repair

```bash
ISSUER=$(az aks show -g "$RESOURCE_GROUP" -n "$CLUSTER" --query oidcIssuerProfile.issuerUrl -o tsv)

az identity federated-credential update -g "$RESOURCE_GROUP" --identity-name "$IDENTITY" \
  --name orders-api --issuer "$ISSUER" --audiences api://AzureADTokenExchange \
  --subject system:serviceaccount:akslab-app:orders-api

az role assignment create --role "Key Vault Secrets User" \
  --assignee-object-id "$(az identity show -g "$RESOURCE_GROUP" -n "$IDENTITY" --query principalId -o tsv)" \
  --assignee-principal-type ServicePrincipal \
  --scope "$(az keyvault show -n "$VAULT" --query id -o tsv)"
```

The application retries every ten seconds. Role assignments take a few minutes.

## Expected state

- One federated credential, for this cluster's issuer and this service account.
- One role, *Key Vault Secrets User*, at the scope of this vault. The scope of the
  single secret (`<vault id>/secrets/orders-db-password`) is narrower still.

## Why not the alternatives?

| Shortcut | Problem |
|---|---|
| Copy the password into a Kubernetes Secret | A second copy to protect and rotate; anyone who may read Secrets has it |
| Keep the old federated credential next to the new one | Whoever creates namespace `orders` can act as this identity |
| *Key Vault Administrator* or *Secrets Officer* | The application could change or delete its own secrets |
| Give the kubelet identity access | Every Pod on the node could read the vault |
