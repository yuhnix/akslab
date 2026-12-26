# Disposable AKS baseline: Free control plane, Entra-only access and no optional
# paid add-ons. The defaults of the optional variables give a public cluster with
# Azure CNI Overlay in a network that AKS manages. Keep in step with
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
  workload_identity_enabled         = var.workload_identity
  azure_policy_enabled              = false
  run_command_enabled               = false
  node_os_upgrade_channel           = "None"

  # A private API server has no public DNS name either.
  private_cluster_enabled             = var.private_cluster
  private_cluster_public_fqdn_enabled = false
  private_dns_zone_id                 = var.private_cluster ? "System" : null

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
    max_pods             = var.max_pods
    vnet_subnet_id       = var.subnet_id

    only_critical_addons_enabled = var.critical_addons_only

    upgrade_settings {
      max_surge                = "10%"
      drain_timeout_in_minutes = var.drain_timeout_minutes
    }
  }

  identity {
    type         = var.identity_id == null ? "SystemAssigned" : "UserAssigned"
    identity_ids = var.identity_id == null ? null : [var.identity_id]
  }

  network_profile {
    network_plugin      = "azure"
    network_plugin_mode = var.network_plugin_mode
    load_balancer_sku   = "standard"
    outbound_type       = var.outbound_type

    # Cilium enforces network policies. Without it AKS accepts and ignores them.
    network_data_plane = var.network_policy ? "cilium" : "azure"
    network_policy     = var.network_policy ? "cilium" : null

    dynamic "load_balancer_profile" {
      for_each = var.outbound_type == "loadBalancer" ? [1] : []
      content {
        managed_outbound_ip_count = 1
      }
    }
  }

  node_provisioning_profile {
    mode = "Manual"
  }

  dynamic "api_server_access_profile" {
    for_each = length(var.authorized_ip_ranges) > 0 && !var.private_cluster ? [1] : []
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
