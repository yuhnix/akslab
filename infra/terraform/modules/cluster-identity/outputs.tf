# Known only after the role assignments exist, so a cluster waits for them.
output "resource_id" {
  value      = azurerm_user_assigned_identity.this.id
  depends_on = [azurerm_role_assignment.network]
}
