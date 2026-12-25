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

run "system_pool_is_reserved" {
  command = plan

  module {
    source = "../../../infra/terraform/modules/aks-base"
  }

  variables {
    name                 = "aks-akslabtest000001"
    critical_addons_only = true
  }

  assert {
    condition     = azurerm_kubernetes_cluster.this.default_node_pool[0].only_critical_addons_enabled
    error_message = "The system pool must refuse application Pods."
  }

  assert {
    condition     = azurerm_kubernetes_cluster.this.default_node_pool[0].node_count == 1 && !azurerm_kubernetes_cluster.this.default_node_pool[0].auto_scaling_enabled
    error_message = "One fixed system node, as priced."
  }
}
