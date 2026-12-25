# Disposable AKS baseline: Free control plane, Entra-only access, Azure CNI
# Overlay and no optional paid add-ons. Keep in step with
# infra/bicep/modules/aks-base/main.bicep.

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
  # Built-in role "Azure Kubernetes Service RBAC Cluster Admin".
  aks_rbac_cluster_admin_role = "b1ff04bb-8a4e-4dc4-8eb5-8693973ce19b"
}

resource "azurerm_kubernetes_cluster" "this" {
  name                = var.name
  location            = var.location
  resource_group_name = var.resource_group_name
  node_resource_group = var.node_resource_group_name
  dns_prefix          = var.name
  kubernetes_version  = var.kubernetes_version
  sku_tier            = "Free"
  support_plan        = "KubernetesOfficial"
  tags                = var.tags

  local_account_disabled            = true
  role_based_access_control_enabled = true
  oidc_issuer_enabled               = true
  azure_policy_enabled              = false
  run_command_enabled               = false
  node_os_upgrade_channel           = "None"

  azure_active_directory_role_based_access_control {
    azure_rbac_enabled = true
    tenant_id          = var.tenant_id
  }

  default_node_pool {
    name                 = "system"
    vm_size              = var.node_vm_size
    node_count           = var.system_node_count
    auto_scaling_enabled = false
    os_sku               = "Ubuntu"
    os_disk_type         = "Managed"
    os_disk_size_gb      = var.node_os_disk_size_gb
    type                 = "VirtualMachineScaleSets"
    tags                 = var.tags

    upgrade_settings {
      max_surge = "10%"
    }
  }

  identity {
    type = "SystemAssigned"
  }

  network_profile {
    network_plugin      = "azure"
    network_plugin_mode = "overlay"
    load_balancer_sku   = "standard"
    outbound_type       = "loadBalancer"

    load_balancer_profile {
      managed_outbound_ip_count = 1
    }
  }

  node_provisioning_profile {
    mode = "Manual"
  }

  dynamic "api_server_access_profile" {
    for_each = length(var.authorized_ip_ranges) > 0 ? [1] : []
    content {
      authorized_ip_ranges = var.authorized_ip_ranges
    }
  }
}

# The operator needs Kubernetes data-plane access inside this disposable cluster.
resource "azurerm_role_assignment" "operator" {
  scope              = azurerm_kubernetes_cluster.this.id
  role_definition_id = "/subscriptions/${var.subscription_id}/providers/Microsoft.Authorization/roleDefinitions/${local.aks_rbac_cluster_admin_role}"
  principal_id       = var.operator_object_id
  principal_type     = var.operator_principal_type
}
