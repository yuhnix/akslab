// Private Basic registry: Entra-only, classic registry-level RBAC.
// Keep in step with infra/terraform/modules/acr/main.tf.

param name string
param location string
param tags object

resource acr 'Microsoft.ContainerRegistry/registries@2025-11-01' = {
  name: name
  location: location
  tags: tags
  sku: {
    name: 'Basic'
  }
  properties: {
    adminUserEnabled: false
    anonymousPullEnabled: false
    roleAssignmentMode: 'LegacyRegistryPermissions'
  }
}

output resourceId string = acr.id
output name string = acr.name
output loginServer string = acr.properties.loginServer
