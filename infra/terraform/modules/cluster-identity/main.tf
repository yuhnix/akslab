# Control-plane identity for a cluster in a network of the scenario's own. It must
# be able to manage that network before the cluster is created. Keep in step with
# infra/bicep/modules/cluster-identity/main.bicep.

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
  # Built-in role "Network Contributor".
  network_contributor_role = "4d97b98b-1d4f-4787-a291-c67834d212e7"
}

resource "azurerm_user_assigned_identity" "this" {
  name                = var.name
  resource_group_name = var.resource_group_name
  location            = var.location
  tags                = var.tags
}

resource "azurerm_role_assignment" "network" {
  for_each = var.network_scopes

  scope              = each.value
  role_definition_id = "/subscriptions/${var.subscription_id}/providers/Microsoft.Authorization/roleDefinitions/${local.network_contributor_role}"
  principal_id       = azurerm_user_assigned_identity.this.principal_id
  principal_type     = "ServicePrincipal"
}
