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
      hubVnet = {
        resourceId = azurerm_virtual_network.hub.id
        name       = azurerm_virtual_network.hub.name
      }
      dataVnet = {
        resourceId = azurerm_virtual_network.data.id
        name       = azurerm_virtual_network.data.name
      }
      dataSubnet = {
        resourceId = azurerm_subnet.data.id
        name       = azurerm_subnet.data.name
      }
      dataVm = {
        resourceId = module.data_vm.resource_id
        name       = module.data_vm.name
        privateIp  = module.data_vm.private_ip
      }
      routeTable = {
        resourceId = azurerm_route_table.data.id
        name       = azurerm_route_table.data.name
      }
      dnsZone = {
        resourceId = azurerm_private_dns_zone.data.id
        name       = azurerm_private_dns_zone.data.name
      }
      firewall = {
        resourceId = module.firewall.resource_id
        name       = module.firewall.name
        privateIp  = module.firewall.private_ip
      }
      firewallPolicy = {
        resourceId = module.firewall.policy_id
        name       = module.firewall.policy_name
      }
    }
  }
}
