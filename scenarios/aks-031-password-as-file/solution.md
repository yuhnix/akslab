# Solution: The Password as a File

## Idea

| Wish | Setting |
|---|---|
| A secret as a file | the add-on with the Secrets Store CSI Driver |
| No other password | workload identity: the managed identity trusts the service account |
| Nothing more than reading | role Key Vault Secrets User on this vault |
| No copy in the cluster | a `SecretProviderClass` without `secretObjects` |

## Steps

```bash
az aks enable-addons -g "$RESOURCE_GROUP" -n "$CLUSTER" --addons azure-keyvault-secrets-provider

az identity federated-credential create -g "$RESOURCE_GROUP" --identity-name "$IDENTITY" \
  --name webshop --audiences api://AzureADTokenExchange \
  --issuer "$(az aks show -g "$RESOURCE_GROUP" -n "$CLUSTER" --query oidcIssuerProfile.issuerUrl -o tsv)" \
  --subject system:serviceaccount:akslab-app:webshop

az role assignment create --role "Key Vault Secrets User" \
  --scope "$(az keyvault show -n "$VAULT" --query id -o tsv)" \
  --assignee-object-id "$(az identity show -g "$RESOURCE_GROUP" -n "$IDENTITY" --query principalId -o tsv)" \
  --assignee-principal-type ServicePrincipal

CLIENT_ID=$(az identity show -g "$RESOURCE_GROUP" -n "$IDENTITY" --query clientId -o tsv)
TENANT_ID=$(az account show --query tenantId -o tsv)

kubectl apply -f - <<EOF
apiVersion: secrets-store.csi.x-k8s.io/v1
kind: SecretProviderClass
metadata:
  name: webshop
  namespace: akslab-app
spec:
  provider: azure
  parameters:
    usePodIdentity: "false"
    clientID: "$CLIENT_ID"
    keyvaultName: "$VAULT"
    tenantId: "$TENANT_ID"
    objects: |
      array:
        - |
          objectName: shop-db-password
          objectType: secret
EOF

kubectl -n akslab-app patch deployment webshop -p '{"spec":{"template":{"spec":{"volumes":[{
  "name":"secrets","emptyDir":null,
  "csi":{"driver":"secrets-store.csi.k8s.io","readOnly":true,
         "volumeAttributes":{"secretProviderClass":"webshop"}}}]}}}}'
```

A new role needs some minutes before the vault accepts it. Until then the Pod waits and
tries again.

## Expected state

- The application reports `password file of ... bytes found`.
- `kubectl -n akslab-app get secrets` shows no copy.

## Why not the alternatives?

| Alternative | Problem |
|---|---|
| `secretObjects` in the class | Makes a Kubernetes Secret, which the security officer forbids |
| The identity of the add-on itself | Every Pod on the node could use it, not just the web shop |
| Key Vault Administrator | May also change and delete everything in the vault |
| `kubectl create secret` | A copy that stays when the password changes |

Tell the customer that a new password in the vault does not appear by itself: switch on
rotation of the add-on for that, and check that the software reads the file again.
