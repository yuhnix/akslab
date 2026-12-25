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
      managementVnet = {
        resourceId = azurerm_virtual_network.management.id
        name       = azurerm_virtual_network.management.name
      }
      managementVm = {
        resourceId = module.management_vm.resource_id
        name       = module.management_vm.name
        privateIp  = module.management_vm.private_ip
      }
    }
  }
}
