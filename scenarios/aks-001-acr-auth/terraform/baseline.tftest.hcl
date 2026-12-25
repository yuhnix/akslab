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
  kubernetes_version       = "1.34"
  node_vm_size             = "Standard_D4as_v5"
  system_node_count        = 2
  node_os_disk_size_gb     = 64
  authorized_ip_ranges     = ["203.0.113.7/32"]
  operator_object_id       = "00000000-0000-0000-0000-000000000003"
  operator_principal_type  = "User"
}

run "aks_module_is_secure_and_cheap" {
  command = plan

  module {
    source = "../../../infra/terraform/modules/aks-base"
  }

  variables {
    name = "aks-akslabtest000001"
  }

  assert {
    condition     = azurerm_kubernetes_cluster.this.sku_tier == "Free"
    error_message = "The control plane must use the Free tier."
  }

  assert {
    condition     = azurerm_kubernetes_cluster.this.local_account_disabled && azurerm_kubernetes_cluster.this.azure_active_directory_role_based_access_control[0].azure_rbac_enabled
    error_message = "Access must be Entra-only with Azure RBAC."
  }

  assert {
    condition     = !azurerm_kubernetes_cluster.this.azure_policy_enabled && length(azurerm_kubernetes_cluster.this.microsoft_defender) == 0 && length(azurerm_kubernetes_cluster.this.oms_agent) == 0
    error_message = "No optional paid add-ons."
  }

  assert {
    condition     = azurerm_kubernetes_cluster.this.default_node_pool[0].node_count == 2 && azurerm_kubernetes_cluster.this.default_node_pool[0].os_disk_size_gb == 64
    error_message = "Two system nodes with 64 GB disks, as priced."
  }

  assert {
    condition     = contains(azurerm_kubernetes_cluster.this.api_server_access_profile[0].authorized_ip_ranges, "203.0.113.7/32")
    error_message = "Configured API server IP ranges must be applied."
  }
}

run "acr_module_is_private" {
  command = plan

  module {
    source = "../../../infra/terraform/modules/acr"
  }

  variables {
    name = "acrakslabtest000001"
  }

  assert {
    condition     = azurerm_container_registry.this.sku == "Basic" && !azurerm_container_registry.this.admin_enabled && !azurerm_container_registry.this.anonymous_pull_enabled
    error_message = "The registry must be Basic without admin user or anonymous pull."
  }

  assert {
    condition     = azurerm_container_registry.this.role_assignment_mode == "LegacyRegistryPermissions"
    error_message = "The scenario depends on registry-level RBAC."
  }
}

run "output_contract" {
  command = apply

  override_module {
    target = module.aks
    outputs = {
      resource_id       = "aks-resource-id"
      name              = "aks-akslabtest000001"
      kubelet_object_id = "00000000-0000-0000-0000-00000000000a"
    }
  }

  override_module {
    target = module.acr
    outputs = {
      resource_id  = "acr-resource-id"
      name         = "acrakslabtest000001"
      login_server = "acrakslabtest000001.azurecr.io"
    }
  }

  assert {
    condition     = output.akslab.schemaVersion == 1 && output.akslab.sessionId == "test000001"
    error_message = "The output contract must carry its version and session."
  }

  assert {
    condition     = output.akslab.aks.kubeletObjectId == "00000000-0000-0000-0000-00000000000a" && output.akslab.resources.acr.loginServer == "acrakslabtest000001.azurecr.io"
    error_message = "The output contract must expose the kubelet identity and registry."
  }
}
