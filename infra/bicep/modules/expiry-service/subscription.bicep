// Subscription-scoped part of the expiry service: a metadata-only reader role for
// the janitor and an optional budget. Delete rights are granted per session, on
// the session resource groups, by the engine.

targetScope = 'subscription'

param janitorPrincipalId string
param janitorRoleDefinitionGuid string
param monthlyBudgetAmount int
param budgetContactEmails array
param budgetStartDate string

resource groupReader 'Microsoft.Authorization/roleDefinitions@2022-04-01' = {
  name: janitorRoleDefinitionGuid
  properties: {
    roleName: 'AKSLab Janitor Group Reader ${substring(subscription().subscriptionId, 0, 8)}'
    description: 'Read resource group metadata only. Used by the AKSLab expiry service.'
    type: 'CustomRole'
    permissions: [
      {
        actions: ['Microsoft.Resources/subscriptions/resourceGroups/read']
        notActions: []
      }
    ]
    assignableScopes: [subscription().id]
  }
}

resource groupReaderAssignment 'Microsoft.Authorization/roleAssignments@2022-04-01' = {
  name: guid(subscription().id, janitorPrincipalId, groupReader.id)
  properties: {
    roleDefinitionId: groupReader.id
    principalId: janitorPrincipalId
    principalType: 'ServicePrincipal'
  }
}

var thresholds = [50, 80, 100]

resource budget 'Microsoft.Consumption/budgets@2024-08-01' = if (monthlyBudgetAmount > 0) {
  name: 'akslab-monthly'
  properties: {
    category: 'Cost'
    amount: monthlyBudgetAmount
    timeGrain: 'Monthly'
    timePeriod: {
      startDate: budgetStartDate
    }
    notifications: toObject(thresholds, threshold => 'actual${threshold}', threshold => {
      enabled: true
      operator: 'GreaterThanOrEqualTo'
      threshold: threshold
      thresholdType: 'Actual'
      contactEmails: budgetContactEmails
    })
  }
}
