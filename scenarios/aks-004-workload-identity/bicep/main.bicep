// AKS-004 infrastructure. The resource group is created and owned by the AKSLab
// engine; this template only fills it. Parameter names map one to one to the
// snake_case variables of ../terraform. Subscription, tenant and resource group
// come from the deployment scope instead of parameters.

targetScope = 'resourceGroup'

param sessionId string
param nodeResourceGroupName string
param location string
param expiresAt string
param tags object
param namePrefix string
param kubernetesVersion string
param nodeVmSize string
param systemNodeCount int
param nodeOsDiskSizeGb int
param authorizedIpRanges array
param operatorObjectId string
@allowed(['User', 'ServicePrincipal'])
param operatorPrincipalType string

var allTags = union(tags, { 'akslab-expires-at': expiresAt })

module aks '../../../infra/bicep/modules/aks-base/main.bicep' = {
  name: 'akslab-aks-${sessionId}'
  params: {
    name: 'aks-${namePrefix}'
    location: location
    nodeResourceGroupName: nodeResourceGroupName
    tenantId: tenant().tenantId
    tags: allTags
    kubernetesVersion: kubernetesVersion
    nodeVmSize: nodeVmSize
    systemNodeCount: systemNodeCount
    nodeOsDiskSizeGb: nodeOsDiskSizeGb
    authorizedIpRanges: authorizedIpRanges
    operatorObjectId: operatorObjectId
    operatorPrincipalType: operatorPrincipalType
    workloadIdentity: true
  }
}

resource identity 'Microsoft.ManagedIdentity/userAssignedIdentities@2024-11-30' = {
  name: 'id-orders-${namePrefix}'
  location: location
  tags: allTags

  // The starting fault: the application no longer lives in namespace "orders".
  resource app 'federatedIdentityCredentials' = {
    name: 'orders-api'
    properties: {
      issuer: aks.outputs.oidcIssuerUrl
      subject: 'system:serviceaccount:orders:orders-api'
      audiences: ['api://AzureADTokenExchange']
    }
  }
}

// The engine stores a random secret here after deployment.
resource vault 'Microsoft.KeyVault/vaults@2024-11-01' = {
  name: 'kv-${namePrefix}'
  location: location
  tags: allTags
  properties: {
    tenantId: tenant().tenantId
    sku: {
      family: 'A'
      name: 'standard'
    }
    enableRbacAuthorization: true
    publicNetworkAccess: 'Enabled'
    // Purge protection stays off: the vault is disposable and the engine purges it.
    enableSoftDelete: true
    softDeleteRetentionInDays: 7
  }
}

// The common AKSLab output contract (schemas/outputs-v1.schema.json).
output akslab object = {
  schemaVersion: 1
  sessionId: sessionId
  subscriptionId: subscription().subscriptionId
  tenantId: tenant().tenantId
  resourceGroupName: resourceGroup().name
  nodeResourceGroupName: nodeResourceGroupName
  aks: {
    resourceId: aks.outputs.resourceId
    name: aks.outputs.name
    kubeletObjectId: aks.outputs.kubeletObjectId
  }
  resources: {
    identity: {
      resourceId: identity.id
      name: identity.name
      clientId: identity.properties.clientId
      principalId: identity.properties.principalId
    }
    vault: {
      resourceId: vault.id
      name: vault.name
      uri: vault.properties.vaultUri
    }
  }
}
