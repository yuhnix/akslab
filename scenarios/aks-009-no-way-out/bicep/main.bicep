// AKS-009 infrastructure. The resource group is created and owned by the AKSLab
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
    authorizedIpRanges: empty(authorizedIpRanges) ? [] : concat(authorizedIpRanges, ['${firewall.outputs.publicIp}/32'])
    operatorObjectId: operatorObjectId
    operatorPrincipalType: operatorPrincipalType
    subnetId: vnet::nodes.id
    identityId: clusterIdentity.outputs.resourceId
    outboundType: 'userDefinedRouting'
  }
  dependsOn: [defaultRoute]
}

var nodesPrefix = '10.20.0.0/24'

resource routeTable 'Microsoft.Network/routeTables@2024-05-01' = {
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
    // Azure prescribes the names of the firewall subnets.
    // Inline, because Azure refuses parallel changes to subnets of one network.
    subnets: [
      {
        name: 'snet-nodes'
        properties: {
          addressPrefix: nodesPrefix
          routeTable: {
            id: routeTable.id
          }
        }
      }
      {
        name: 'AzureFirewallSubnet'
        properties: {
          addressPrefix: '10.20.1.0/26'
        }
      }
      {
        name: 'AzureFirewallManagementSubnet'
        properties: {
          addressPrefix: '10.20.1.64/26'
        }
      }
    ]
  }

  resource nodes 'subnets' existing = {
    name: 'snet-nodes'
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
    subnetId: vnet::firewallSubnet.id
    managementSubnetId: vnet::firewallManagementSubnet.id
    clusterAddressPrefix: nodesPrefix
  }
}

// Everything that leaves the virtual network goes to the firewall.
resource defaultRoute 'Microsoft.Network/routeTables/routes@2024-05-01' = {
  parent: routeTable
  name: 'default'
  properties: {
    addressPrefix: '0.0.0.0/0'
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
    routeTableName: routeTable.name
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
    routeTable: {
      resourceId: routeTable.id
      name: routeTable.name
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
