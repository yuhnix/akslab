// AKS-006 infrastructure. The resource group is created and owned by the AKSLab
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
  name: 'id-release-${namePrefix}'
  location: location
  tags: allTags

  resource release 'federatedIdentityCredentials' = {
    name: 'release-agent'
    properties: {
      issuer: aks.outputs.oidcIssuerUrl
      subject: 'system:serviceaccount:akslab-app:release-agent'
      audiences: ['api://AzureADTokenExchange']
    }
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
  }
}
