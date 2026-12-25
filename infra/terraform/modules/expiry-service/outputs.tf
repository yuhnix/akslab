output "automation_account_id" {
  value = azurerm_automation_account.janitor.id
}

output "runtime_environment_name" {
  value = azurerm_automation_runtime_environment.powershell.name
}

output "schedule_name" {
  value = azurerm_automation_schedule.sweep.name
}

output "janitor_principal_id" {
  value = azurerm_automation_account.janitor.identity[0].principal_id
}

output "storage_account_id" {
  value = azurerm_storage_account.registry.id
}

output "table_endpoint" {
  value = azurerm_storage_account.registry.primary_table_endpoint
}

output "table_name" {
  value = azurerm_storage_table.sessions.name
}
