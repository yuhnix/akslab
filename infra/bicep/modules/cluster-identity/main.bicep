// Control-plane identity for a cluster in a network of the scenario's own. It must
// be able to manage that network before the cluster is created. Keep in step with
// infra/terraform/modules/cluster-identity/main.tf.

param name string
param location string
param tags object
param virtualNetworkName string
@description('Limits the role to one subnet. Empty for the whole network.')
param subnetName string = ''
@description('Empty when the cluster does not use a route table.')
param routeTableName string = ''

@description('Built-in role "Network Contributor".')
var networkContributorRole = '4d97b98b-1d4f-4787-a291-c67834d212e7'

resource identity 'Microsoft.ManagedIdentity/userAssignedIdentities@2024-11-30' = {
  name: name
  location: location
  tags: tags
}

resource vnet 'Microsoft.Network/virtualNetworks@2024-05-01' existing = {
  name: virtualNetworkName
}

resource subnet 'Microsoft.Network/virtualNetworks/subnets@2024-05-01' existing = if (!empty(subnetName)) {
  parent: vnet
  name: empty(subnetName) ? 'unused' : subnetName
}

resource routeTable 'Microsoft.Network/routeTables@2024-05-01' existing = if (!empty(routeTableName)) {
  name: empty(routeTableName) ? 'unused' : routeTableName
}

resource onNetwork 'Microsoft.Authorization/roleAssignments@2022-04-01' = if (empty(subnetName)) {
  name: guid(vnet.id, identity.id, networkContributorRole)
  scope: vnet
  properties: {
    roleDefinitionId: subscriptionResourceId('Microsoft.Authorization/roleDefinitions', networkContributorRole)
    principalId: identity.properties.principalId
    principalType: 'ServicePrincipal'
  }
}

resource onSubnet 'Microsoft.Authorization/roleAssignments@2022-04-01' = if (!empty(subnetName)) {
  name: guid(vnet.id, subnetName, identity.id, networkContributorRole)
  scope: subnet
  properties: {
    roleDefinitionId: subscriptionResourceId('Microsoft.Authorization/roleDefinitions', networkContributorRole)
    principalId: identity.properties.principalId
    principalType: 'ServicePrincipal'
  }
}

resource onRouteTable 'Microsoft.Authorization/roleAssignments@2022-04-01' = if (!empty(routeTableName)) {
  name: guid(resourceGroup().id, routeTableName, identity.id, networkContributorRole)
  scope: routeTable
  properties: {
    roleDefinitionId: subscriptionResourceId('Microsoft.Authorization/roleDefinitions', networkContributorRole)
    principalId: identity.properties.principalId
    principalType: 'ServicePrincipal'
  }
}

output resourceId string = identity.id
output name string = identity.name
output clientId string = identity.properties.clientId
output principalId string = identity.properties.principalId
