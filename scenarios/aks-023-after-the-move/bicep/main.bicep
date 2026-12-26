// AKS-023 infrastructure. The resource group is created and owned by the AKSLab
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
  }
}

// The starting fault: the cluster used to be in 10.20.100.0/24.
resource dataNsg 'Microsoft.Network/networkSecurityGroups@2024-05-01' = {
  name: 'nsg-data-${namePrefix}'
  location: location
  tags: allTags
  properties: {
    securityRules: [
      {
        name: 'cluster-to-orders'
        properties: {
          priority: 200
          direction: 'Inbound'
          access: 'Allow'
          protocol: 'Tcp'
          sourceAddressPrefix: '10.20.100.0/24'
          sourcePortRange: '*'
          destinationAddressPrefix: '10.20.8.0/24'
          destinationPortRange: '8080'
        }
      }
      {
        name: 'deny-other-traffic'
        properties: {
          priority: 4000
          direction: 'Inbound'
          access: 'Deny'
          protocol: '*'
          sourceAddressPrefix: '*'
          sourcePortRange: '*'
          destinationAddressPrefix: '*'
          destinationPortRange: '*'
        }
      }
    ]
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
        name: 'snet-data'
        properties: {
          addressPrefix: '10.20.8.0/24'
          // The data service has no way to the internet.
          defaultOutboundAccess: false
          networkSecurityGroup: {
            id: dataNsg.id
          }
        }
      }
    ]
  }

  resource nodes 'subnets' existing = {
    name: 'snet-nodes'
  }

  resource data 'subnets' existing = {
    name: 'snet-data'
  }
}

module dataVm '../../../infra/bicep/modules/linux-vm/main.bicep' = {
  name: 'akslab-vm-${sessionId}'
  params: {
    name: 'vm-data'
    location: location
    tags: allTags
    vmSize: smallVmSize
    subnetId: vnet::data.id
    publicIp: false
    customData: loadFileAsBase64('../data-vm.cloud-init.yaml')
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
    dataSubnet: {
      resourceId: vnet::data.id
      name: vnet::data.name
    }
    securityGroup: {
      resourceId: dataNsg.id
      name: dataNsg.name
    }
    dataVm: {
      resourceId: dataVm.outputs.resourceId
      name: dataVm.outputs.name
      privateIp: dataVm.outputs.privateIp
    }
  }
}
