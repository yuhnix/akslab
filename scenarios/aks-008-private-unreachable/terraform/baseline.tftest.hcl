# Offline contract test: `terraform test` with a mocked provider, no Azure calls.

mock_provider "azurerm" {}

variables {
  session_id               = "test000001"
  subscription_id          = "00000000-0000-0000-0000-000000000001"
  tenant_id                = "00000000-0000-0000-0000-000000000002"
  resource_group_name      = "rg-akslab-test000001"
  node_resource_group_name = "rg-akslab-test000001-nodes"
  location                 = "westeurope"
  expires_at               = "2026-01-01T00:00:00Z"
  tags                     = { "akslab-managed" = "true" }
  name_prefix              = "akslabtest000001"
  kubernetes_version       = "1.36"
  node_vm_size             = "Standard_D4as_v6"
  system_node_count        = 1
  node_os_disk_size_gb     = 64
  authorized_ip_ranges     = ["203.0.113.7/32"]
  operator_object_id       = "00000000-0000-0000-0000-000000000003"
  operator_principal_type  = "User"
}

run "api_server_is_private" {
  command = plan

  module {
    source = "../../../infra/terraform/modules/aks-base"
  }

  variables {
    name            = "aks-akslabtest000001"
    private_cluster = true
  }

  assert {
    condition     = azurerm_kubernetes_cluster.this.private_cluster_enabled && !azurerm_kubernetes_cluster.this.private_cluster_public_fqdn_enabled && !azurerm_kubernetes_cluster.this.run_command_enabled
    error_message = "There must be no public way to the API server."
  }

  assert {
    condition     = length(azurerm_kubernetes_cluster.this.api_server_access_profile) == 0
    error_message = "Authorized IP ranges do not apply to a private API server."
  }
}

run "management_network" {
  command = plan

  assert {
    condition     = local.small_vm_size == "Standard_D2as_v6"
    error_message = "The VM must have the small size, as priced."
  }

  assert {
    condition     = length(azurerm_network_security_group.management.security_rule) == 0
    error_message = "Nothing may come in from the internet."
  }
}
