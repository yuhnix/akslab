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
      vnet = {
        resourceId = azurerm_virtual_network.this.id
        name       = azurerm_virtual_network.this.name
      }
      subnet = {
        resourceId = azurerm_subnet.nodes.id
        name       = azurerm_subnet.nodes.name
      }
      officeSubnet = {
        resourceId = azurerm_subnet.office.id
        name       = azurerm_subnet.office.name
      }
      identity = {
        resourceId  = module.cluster_identity.resource_id
        name        = module.cluster_identity.name
        clientId    = module.cluster_identity.client_id
        principalId = module.cluster_identity.principal_id
      }
    }
  }
}
