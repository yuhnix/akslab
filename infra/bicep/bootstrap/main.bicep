// Persistent AKSLab control resources, installed once by `akslab bootstrap`.
// Subscription, tenant and resource group come from the deployment scope.

targetScope = 'resourceGroup'

param location string
param tags object
param storageAccountName string
param operatorObjectId string
@allowed(['User', 'ServicePrincipal'])
param operatorPrincipalType string
param janitorRoleDefinitionGuid string
param scheduleStartTime string
param monthlyBudgetAmount int
param budgetContactEmails array
param budgetStartDate string

module expiryService '../modules/expiry-service/main.bicep' = {
  name: 'akslab-expiry-service'
  params: {
    location: location
    tags: tags
    storageAccountName: storageAccountName
    operatorObjectId: operatorObjectId
    operatorPrincipalType: operatorPrincipalType
    janitorRoleDefinitionGuid: janitorRoleDefinitionGuid
    scheduleStartTime: scheduleStartTime
    monthlyBudgetAmount: monthlyBudgetAmount
    budgetContactEmails: budgetContactEmails
    budgetStartDate: budgetStartDate
  }
}

// schemas/bootstrap-outputs-v1.schema.json
output akslab object = {
  schemaVersion: 1
  subscriptionId: subscription().subscriptionId
  tenantId: tenant().tenantId
  resourceGroupName: resourceGroup().name
  automationAccountId: expiryService.outputs.automationAccountId
  runtimeEnvironmentName: expiryService.outputs.runtimeEnvironmentName
  scheduleName: expiryService.outputs.scheduleName
  janitorPrincipalId: expiryService.outputs.janitorPrincipalId
  storageAccountId: expiryService.outputs.storageAccountId
  tableEndpoint: expiryService.outputs.tableEndpoint
  tableName: expiryService.outputs.tableName
}
