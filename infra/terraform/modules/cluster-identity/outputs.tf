# Known only after the role assignments exist, so a cluster waits for them.
output "resource_id" {
  value      = azurerm_user_assigned_identity.this.id
  depends_on = [azurerm_role_assignment.network]
}

output "name" {
  value = azurerm_user_assigned_identity.this.name
}

output "client_id" {
  value = azurerm_user_assigned_identity.this.client_id
}

output "principal_id" {
  value = azurerm_user_assigned_identity.this.principal_id
}
