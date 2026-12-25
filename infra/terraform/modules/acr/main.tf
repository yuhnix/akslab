# Private Basic registry: Entra-only, classic registry-level RBAC.
# Keep in step with infra/bicep/modules/acr/main.bicep.

terraform {
  required_version = ">= 1.9.0"
  required_providers {
    azurerm = {
      source  = "hashicorp/azurerm"
      version = "~> 5.16"
    }
  }
}

resource "azurerm_container_registry" "this" {
  name                   = var.name
  resource_group_name    = var.resource_group_name
  location               = var.location
  sku                    = "Basic"
  admin_enabled          = false
  anonymous_pull_enabled = false
  role_assignment_mode   = "LegacyRegistryPermissions"
  tags                   = var.tags
}
