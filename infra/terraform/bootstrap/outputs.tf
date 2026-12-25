# schemas/bootstrap-outputs-v1.schema.json
output "akslab" {
  value = {
    schemaVersion          = 1
    subscriptionId         = var.subscription_id
    tenantId               = var.tenant_id
    resourceGroupName      = var.resource_group_name
    automationAccountId    = module.expiry_service.automation_account_id
    runtimeEnvironmentName = module.expiry_service.runtime_environment_name
    scheduleName           = module.expiry_service.schedule_name
    janitorPrincipalId     = module.expiry_service.janitor_principal_id
    storageAccountId       = module.expiry_service.storage_account_id
    tableEndpoint          = module.expiry_service.table_endpoint
    tableName              = module.expiry_service.table_name
  }
}
