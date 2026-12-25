// Cloud-side expiry service ("janitor") and session registry. Keep in step with
// infra/terraform/modules/expiry-service/main.tf. The runbook content, its
// schedule link and the first health check are applied by `akslab bootstrap`.

param location string
param tags object
param storageAccountName string
param operatorObjectId string
param operatorPrincipalType string
param janitorRoleDefinitionGuid string
param scheduleStartTime string
param monthlyBudgetAmount int
param budgetContactEmails array
param budgetStartDate string

@description('Built-in role "Storage Table Data Contributor".')
var tableDataContributor = subscriptionResourceId('Microsoft.Authorization/roleDefinitions', '0a9a7e1f-b9d0-4cc4-a60d-0319b160aaa3')

resource registry 'Microsoft.Storage/storageAccounts@2025-01-01' = {
  name: storageAccountName
  location: location
  tags: tags
  kind: 'StorageV2'
  sku: {
    name: 'Standard_LRS'
  }
  properties: {
    minimumTlsVersion: 'TLS1_2'
    supportsHttpsTrafficOnly: true
    allowSharedKeyAccess: false
    defaultToOAuthAuthentication: true
    allowBlobPublicAccess: false
  }
}

resource tableService 'Microsoft.Storage/storageAccounts/tableServices@2025-01-01' = {
  parent: registry
  name: 'default'
}

resource sessions 'Microsoft.Storage/storageAccounts/tableServices/tables@2025-01-01' = {
  parent: tableService
  name: 'akslabsessions'
}

resource janitor 'Microsoft.Automation/automationAccounts@2024-10-23' = {
  name: 'aa-akslab-janitor'
  location: location
  tags: tags
  identity: {
    type: 'SystemAssigned'
  }
  properties: {
    sku: {
      name: 'Basic'
    }
    disableLocalAuth: true
    publicNetworkAccess: true
  }
}

resource runtimeEnvironment 'Microsoft.Automation/automationAccounts/runtimeEnvironments@2024-10-23' = {
  parent: janitor
  name: 'akslab-powershell-74'
  location: location
  tags: tags
  properties: {
    description: 'Module-free PowerShell 7.4 runtime for the AKSLab janitor'
    runtime: {
      language: 'PowerShell'
      version: '7.4'
    }
  }
}

resource sweep 'Microsoft.Automation/automationAccounts/schedules@2024-10-23' = {
  parent: janitor
  name: 'akslab-hourly-sweep'
  properties: {
    description: 'Hourly AKSLab expiry sweep'
    frequency: 'Hour'
    interval: 1
    timeZone: 'Etc/UTC'
    startTime: scheduleStartTime
  }
}

resource janitorRegistry 'Microsoft.Authorization/roleAssignments@2022-04-01' = {
  name: guid(registry.id, janitor.id, tableDataContributor)
  scope: registry
  properties: {
    roleDefinitionId: tableDataContributor
    principalId: janitor.identity.principalId
    principalType: 'ServicePrincipal'
  }
}

resource operatorRegistry 'Microsoft.Authorization/roleAssignments@2022-04-01' = {
  name: guid(registry.id, operatorObjectId, tableDataContributor)
  scope: registry
  properties: {
    roleDefinitionId: tableDataContributor
    principalId: operatorObjectId
    principalType: operatorPrincipalType
  }
}

module subscriptionScope 'subscription.bicep' = {
  name: 'akslab-janitor-subscription'
  scope: subscription()
  params: {
    janitorPrincipalId: janitor.identity.principalId
    janitorRoleDefinitionGuid: janitorRoleDefinitionGuid
    monthlyBudgetAmount: monthlyBudgetAmount
    budgetContactEmails: budgetContactEmails
    budgetStartDate: budgetStartDate
  }
}

output automationAccountId string = janitor.id
output runtimeEnvironmentName string = runtimeEnvironment.name
output scheduleName string = sweep.name
output janitorPrincipalId string = janitor.identity.principalId
output storageAccountId string = registry.id
output tableEndpoint string = registry.properties.primaryEndpoints.table
output tableName string = sessions.name
