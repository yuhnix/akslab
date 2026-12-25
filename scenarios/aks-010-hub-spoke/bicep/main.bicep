// AKS-010 infrastructure. The resource group is created and owned by the AKSLab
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

var nodesPrefix = '10.20.0.0/24'
var dataPrefix = '10.40.0.0/24'

// Spoke 1: the cluster.
resource nodesRouteTable 'Microsoft.Network/routeTables@2024-05-01' = {
  name: 'rt-nodes-${namePrefix}'
  location: location
  tags: allTags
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
          addressPrefix: nodesPrefix
          routeTable: {
            id: nodesRouteTable.id
          }
        }
      }
    ]
  }

  resource nodes 'subnets' existing = {
    name: 'snet-nodes'
  }
}

// Hub: the firewall. Azure prescribes the names of its two subnets.
resource hubVnet 'Microsoft.Network/virtualNetworks@2024-05-01' = {
  name: 'vnet-hub-${namePrefix}'
  location: location
  tags: allTags
  properties: {
    addressSpace: {
      addressPrefixes: ['10.30.0.0/16']
    }
    // Inline, because Azure refuses parallel changes to subnets of one network.
    subnets: [
      {
        name: 'AzureFirewallSubnet'
        properties: {
          addressPrefix: '10.30.0.0/26'
        }
      }
      {
        name: 'AzureFirewallManagementSubnet'
        properties: {
          addressPrefix: '10.30.0.64/26'
        }
      }
    ]
  }

  resource firewallSubnet 'subnets' existing = {
    name: 'AzureFirewallSubnet'
  }

  resource firewallManagementSubnet 'subnets' existing = {
    name: 'AzureFirewallManagementSubnet'
  }
}

module firewall '../../../infra/bicep/modules/firewall/main.bicep' = {
  name: 'akslab-firewall-${sessionId}'
  params: {
    name: 'afw-${namePrefix}'
    location: location
    tags: allTags
    subnetId: hubVnet::firewallSubnet.id
    managementSubnetId: hubVnet::firewallManagementSubnet.id
    clusterAddressPrefix: nodesPrefix
  }
}

// Spoke 2: the data service. It has no way to or from the internet.
resource dataRouteTable 'Microsoft.Network/routeTables@2024-05-01' = {
  name: 'rt-data-${namePrefix}'
  location: location
  tags: allTags
}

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
          sourceAddressPrefix: nodesPrefix
          sourcePortRange: '*'
          destinationAddressPrefix: dataPrefix
          destinationPortRange: '8080'
        }
      }
    ]
  }
}

resource dataVnet 'Microsoft.Network/virtualNetworks@2024-05-01' = {
  name: 'vnet-data-${namePrefix}'
  location: location
  tags: allTags
  properties: {
    addressSpace: {
      addressPrefixes: ['10.40.0.0/16']
    }
    // Inline, because Azure refuses parallel changes to subnets of one network.
    subnets: [
      {
        name: 'snet-data'
        properties: {
          addressPrefix: dataPrefix
          defaultOutboundAccess: false
          networkSecurityGroup: {
            id: dataNsg.id
          }
          routeTable: {
            id: dataRouteTable.id
          }
        }
      }
    ]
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
    subnetId: dataVnet::data.id
    publicIp: false
    customData: loadFileAsBase64('../data-vm.cloud-init.yaml')
  }
}

resource dnsZone 'Microsoft.Network/privateDnsZones@2024-06-01' = {
  name: 'data.akslab.internal'
  location: 'global'
  tags: allTags

  resource orders 'A' = {
    name: 'orders'
    properties: {
      ttl: 60
      aRecords: [
        {
          ipv4Address: dataVm.outputs.privateIp
        }
      ]
    }
  }

  resource hub 'virtualNetworkLinks' = {
    name: 'hub'
    location: 'global'
    properties: {
      registrationEnabled: false
      virtualNetwork: {
        id: hubVnet.id
      }
    }
  }
}

// Already there: spoke 1 to the hub, and its route to the data network. The data
// network has a route table, but nothing connects it to the hub yet.
resource aksToHub 'Microsoft.Network/virtualNetworks/virtualNetworkPeerings@2024-05-01' = {
  parent: vnet
  name: 'aks-to-hub'
  properties: {
    remoteVirtualNetwork: {
      id: hubVnet.id
    }
    allowVirtualNetworkAccess: true
    allowForwardedTraffic: true
  }
}

resource hubToAks 'Microsoft.Network/virtualNetworks/virtualNetworkPeerings@2024-05-01' = {
  parent: hubVnet
  name: 'hub-to-aks'
  properties: {
    remoteVirtualNetwork: {
      id: vnet.id
    }
    allowVirtualNetworkAccess: true
    allowForwardedTraffic: true
  }
}

resource dataRoute 'Microsoft.Network/routeTables/routes@2024-05-01' = {
  parent: nodesRouteTable
  name: 'data-network'
  properties: {
    addressPrefix: '10.40.0.0/16'
    nextHopType: 'VirtualAppliance'
    nextHopIpAddress: firewall.outputs.privateIp
  }
}

module clusterIdentity '../../../infra/bicep/modules/cluster-identity/main.bicep' = {
  name: 'akslab-identity-${sessionId}'
  params: {
    name: 'id-aks-${namePrefix}'
    location: location
    tags: allTags
    virtualNetworkName: vnet.name
    routeTableName: nodesRouteTable.name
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
    hubVnet: {
      resourceId: hubVnet.id
      name: hubVnet.name
    }
    dataVnet: {
      resourceId: dataVnet.id
      name: dataVnet.name
    }
    dataSubnet: {
      resourceId: dataVnet::data.id
      name: dataVnet::data.name
    }
    dataVm: {
      resourceId: dataVm.outputs.resourceId
      name: dataVm.outputs.name
      privateIp: dataVm.outputs.privateIp
    }
    routeTable: {
      resourceId: dataRouteTable.id
      name: dataRouteTable.name
    }
    dnsZone: {
      resourceId: dnsZone.id
      name: dnsZone.name
    }
    firewall: {
      resourceId: firewall.outputs.resourceId
      name: firewall.outputs.name
      privateIp: firewall.outputs.privateIp
    }
    firewallPolicy: {
      resourceId: firewall.outputs.policyId
      name: firewall.outputs.policyName
    }
  }
}
