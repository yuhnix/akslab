// AKS-026 infrastructure. The resource group is created and owned by the AKSLab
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
    subnetId: vnet::nodes.id
    identityId: clusterIdentity.outputs.resourceId
  }
}

resource vnet 'Microsoft.Network/virtualNetworks@2024-05-01' = {
  name: 'vnet-${namePrefix}'
  location: location
  tags: allTags
  properties: {
    addressSpace: {
      addressPrefixes: ['10.20.0.0/16']
    }
    // Inline, because Azure refuses parallel changes to subnets of one network.
    subnets: [
      {
        name: 'snet-nodes'
        properties: {
          addressPrefix: '10.20.0.0/24'
        }
      }
      {
        name: 'snet-office'
        properties: {
          addressPrefix: '10.20.4.0/24'
          // Known to the company firewall. Internal applications get their address here.
        }
      }
    ]
  }

  resource nodes 'subnets' existing = {
    name: 'snet-nodes'
  }

  resource office 'subnets' existing = {
    name: 'snet-office'
  }
}

// The starting fault: the identity has rights on the subnet of the nodes only.
module clusterIdentity '../../../infra/bicep/modules/cluster-identity/main.bicep' = {
  name: 'akslab-identity-${sessionId}'
  params: {
    name: 'id-aks-${namePrefix}'
    location: location
    tags: allTags
    virtualNetworkName: vnet.name
    subnetName: vnet::nodes.name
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
    vnet: {
      resourceId: vnet.id
      name: vnet.name
    }
    subnet: {
      resourceId: vnet::nodes.id
      name: vnet::nodes.name
    }
    officeSubnet: {
      resourceId: vnet::office.id
      name: vnet::office.name
    }
    identity: {
      resourceId: clusterIdentity.outputs.resourceId
      name: clusterIdentity.outputs.name
      clientId: clusterIdentity.outputs.clientId
      principalId: clusterIdentity.outputs.principalId
    }
  }
}
