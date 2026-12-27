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

run "network_policies_are_enforced" {
  command = plan

  module {
    source = "../../../infra/terraform/modules/aks-base"
  }

  variables {
    name           = "aks-akslabtest000001"
    network_policy = true
  }

  assert {
    condition     = azurerm_kubernetes_cluster.this.network_profile[0].network_policy == "cilium" && azurerm_kubernetes_cluster.this.network_profile[0].network_data_plane == "cilium"
    error_message = "The exercise depends on a cluster that enforces network policies."
  }
}

run "no_policy_engine_by_default" {
  command = plan

  module {
    source = "../../../infra/terraform/modules/aks-base"
  }

  variables {
    name = "aks-akslabtest000001"
  }

  assert {
    condition     = azurerm_kubernetes_cluster.this.network_profile[0].network_data_plane == "azure"
    error_message = "Other scenarios keep the plain baseline."
  }
}
