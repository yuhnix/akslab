# Cloud-side expiry service ("janitor") and session registry. Keep in step with
# infra/bicep/modules/expiry-service/main.bicep. The runbook content, its
# schedule link and the first health check are applied by `akslab bootstrap`.

terraform {
  required_version = ">= 1.9.0"
  required_providers {
    azurerm = {
      source  = "hashicorp/azurerm"
      version = "~> 5.16"
    }
  }
}

locals {
  # Built-in role "Storage Table Data Contributor".
  table_data_contributor = "/subscriptions/${var.subscription_id}/providers/Microsoft.Authorization/roleDefinitions/0a9a7e1f-b9d0-4cc4-a60d-0319b160aaa3"
}

resource "azurerm_storage_account" "registry" {
  name                            = var.storage_account_name
  resource_group_name             = var.resource_group_name
  location                        = var.location
  account_tier                    = "Standard"
  account_replication_type        = "LRS"
  account_kind                    = "StorageV2"
  min_tls_version                 = "TLS1_2"
  https_traffic_only_enabled      = true
  shared_access_key_enabled       = false
  default_to_oauth_authentication = true
  allow_nested_items_to_be_public = false
  tags                            = var.tags
}

resource "azurerm_storage_table" "sessions" {
  name               = "akslabsessions"
  storage_account_id = azurerm_storage_account.registry.id
}

resource "azurerm_automation_account" "janitor" {
  name                         = "aa-akslab-janitor"
  resource_group_name          = var.resource_group_name
  location                     = var.location
  sku_name                     = "Basic"
  local_authentication_enabled = false
  tags                         = var.tags

  identity {
    type = "SystemAssigned"
  }
}

resource "azurerm_automation_runtime_environment" "powershell" {
  name                  = "akslab-powershell-74"
  automation_account_id = azurerm_automation_account.janitor.id
  location              = var.location
  runtime_language      = "PowerShell"
  runtime_version       = "7.4"
  description           = "Module-free PowerShell 7.4 runtime for the AKSLab janitor"
  tags                  = var.tags
}

resource "azurerm_automation_schedule" "sweep" {
  name                    = "akslab-hourly-sweep"
  resource_group_name     = var.resource_group_name
  automation_account_name = azurerm_automation_account.janitor.name
  frequency               = "Hour"
  interval                = 1
  timezone                = "Etc/UTC"
  start_time              = var.schedule_start_time
  description             = "Hourly AKSLab expiry sweep"

  lifecycle {
    ignore_changes = [start_time]
  }
}

resource "azurerm_role_assignment" "janitor_registry" {
  scope              = azurerm_storage_account.registry.id
  role_definition_id = local.table_data_contributor
  principal_id       = azurerm_automation_account.janitor.identity[0].principal_id
  principal_type     = "ServicePrincipal"
}

resource "azurerm_role_assignment" "operator_registry" {
  scope              = azurerm_storage_account.registry.id
  role_definition_id = local.table_data_contributor
  principal_id       = var.operator_object_id
  principal_type     = var.operator_principal_type
}

# Subscription-wide the janitor can only read resource group metadata, which it
# needs to confirm that a group is really gone. Delete rights are granted per
# session, on the session resource groups, by the engine.
resource "azurerm_role_definition" "janitor_reader" {
  name               = "AKSLab Janitor Group Reader ${substr(var.subscription_id, 0, 8)}"
  role_definition_id = var.janitor_role_definition_guid
  scope              = "/subscriptions/${var.subscription_id}"
  description        = "Read resource group metadata only. Used by the AKSLab expiry service."
  assignable_scopes  = ["/subscriptions/${var.subscription_id}"]

  permissions {
    actions = ["Microsoft.Resources/subscriptions/resourceGroups/read"]
  }
}

resource "azurerm_role_assignment" "janitor_reader" {
  scope              = "/subscriptions/${var.subscription_id}"
  role_definition_id = azurerm_role_definition.janitor_reader.role_definition_resource_id
  principal_id       = azurerm_automation_account.janitor.identity[0].principal_id
  principal_type     = "ServicePrincipal"
}

resource "azurerm_consumption_budget_subscription" "monthly" {
  count           = var.monthly_budget_amount > 0 ? 1 : 0
  name            = "akslab-monthly"
  subscription_id = "/subscriptions/${var.subscription_id}"
  amount          = var.monthly_budget_amount
  time_grain      = "Monthly"

  time_period {
    start_date = var.budget_start_date
  }

  dynamic "notification" {
    for_each = [50, 80, 100]
    content {
      enabled        = true
      operator       = "GreaterThanOrEqualTo"
      threshold      = notification.value
      threshold_type = "Actual"
      contact_emails = var.budget_contact_emails
    }
  }
}
