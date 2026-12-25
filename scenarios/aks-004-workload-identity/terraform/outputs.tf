# The common AKSLab output contract (schemas/outputs-v1.schema.json).
output "akslab" {
  value = {
    schemaVersion         = 1
    sessionId             = var.session_id
    subscriptionId        = var.subscription_id
    tenantId              = var.tenant_id
    resourceGroupName     = var.resource_group_name
    nodeResourceGroupName = var.node_resource_group_name
    aks = {
      resourceId      = module.aks.resource_id
      name            = module.aks.name
      kubeletObjectId = module.aks.kubelet_object_id
    }
    resources = {
      identity = {
        resourceId  = azurerm_user_assigned_identity.app.id
        name        = azurerm_user_assigned_identity.app.name
        clientId    = azurerm_user_assigned_identity.app.client_id
        principalId = azurerm_user_assigned_identity.app.principal_id
      }
      vault = {
        resourceId = azurerm_key_vault.this.id
        name       = azurerm_key_vault.this.name
        uri        = azurerm_key_vault.this.vault_uri
      }
    }
  }
}
