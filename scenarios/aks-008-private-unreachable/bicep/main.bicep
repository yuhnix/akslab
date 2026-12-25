// AKS-008 infrastructure. The resource group is created and owned by the AKSLab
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
// The 2-vCPU size of the same series, as priced and approved by the engine.
var smallVmSize = replace(nodeVmSize, 'D4as', 'D2as')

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
    privateCluster: true
  }
}

resource vnet 'Microsoft.Network/virtualNetworks@2024-05-01' = {
  name: 'vnet-aks-${namePrefix}'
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
    ]
  }

  resource nodes 'subnets' existing = {
    name: 'snet-nodes'
  }
}

// No rule of its own: Azure's defaults refuse everything from the internet.
resource managementNsg 'Microsoft.Network/networkSecurityGroups@2024-05-01' = {
  name: 'nsg-management-${namePrefix}'
  location: location
  tags: allTags
}

resource managementVnet 'Microsoft.Network/virtualNetworks@2024-05-01' = {
  name: 'vnet-management-${namePrefix}'
  location: location
  tags: allTags
  properties: {
    addressSpace: {
      addressPrefixes: ['10.30.0.0/16']
    }
    // Inline, because Azure refuses parallel changes to subnets of one network.
    subnets: [
      {
        name: 'snet-management'
        properties: {
          addressPrefix: '10.30.0.0/24'
          networkSecurityGroup: {
            id: managementNsg.id
          }
        }
      }
    ]
  }

  resource management 'subnets' existing = {
    name: 'snet-management'
  }
}

resource toManagement 'Microsoft.Network/virtualNetworks/virtualNetworkPeerings@2024-05-01' = {
  parent: vnet
  name: 'aks-to-management'
  properties: {
    remoteVirtualNetwork: {
      id: managementVnet.id
    }
    allowVirtualNetworkAccess: true
    allowForwardedTraffic: true
  }
}

resource fromManagement 'Microsoft.Network/virtualNetworks/virtualNetworkPeerings@2024-05-01' = {
  parent: managementVnet
  name: 'management-to-aks'
  properties: {
    remoteVirtualNetwork: {
      id: vnet.id
    }
    allowVirtualNetworkAccess: true
    allowForwardedTraffic: true
  }
}

module clusterIdentity '../../../infra/bicep/modules/cluster-identity/main.bicep' = {
  name: 'akslab-identity-${sessionId}'
  params: {
    name: 'id-aks-${namePrefix}'
    location: location
    tags: allTags
    virtualNetworkName: vnet.name
  }
}

module managementVm '../../../infra/bicep/modules/linux-vm/main.bicep' = {
  name: 'akslab-vm-${sessionId}'
  params: {
    name: 'vm-management'
    location: location
    tags: allTags
    vmSize: smallVmSize
    subnetId: managementVnet::management.id
    publicIp: true // outbound only: the VM agent needs it to report results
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
    managementVnet: {
      resourceId: managementVnet.id
      name: managementVnet.name
    }
    managementVm: {
      resourceId: managementVm.outputs.resourceId
      name: managementVm.outputs.name
      privateIp: managementVm.outputs.privateIp
    }
  }
}
