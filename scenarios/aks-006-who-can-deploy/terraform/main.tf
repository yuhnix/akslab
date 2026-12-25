# AKS-006 infrastructure. The resource group is created and owned by the AKSLab
# engine; this configuration only fills it.

terraform {
  required_version = ">= 1.9.0"
  required_providers {
    azurerm = {
      source  = "hashicorp/azurerm"
      version = "~> 5.16"
    }
  }
}

provider "azurerm" {
  subscription_id                 = var.subscription_id
  tenant_id                       = var.tenant_id
  use_cli                         = true
  resource_provider_registrations = "none"
  features {}
}

locals {
  tags = merge(var.tags, { "akslab-expires-at" = var.expires_at })
}

module "aks" {
  source = "../../../infra/terraform/modules/aks-base"

  subscription_id          = var.subscription_id
  tenant_id                = var.tenant_id
  name                     = "aks-${var.name_prefix}"
  resource_group_name      = var.resource_group_name
  node_resource_group_name = var.node_resource_group_name
  location                 = var.location
  tags                     = local.tags
  kubernetes_version       = var.kubernetes_version
  node_vm_size             = var.node_vm_size
  system_node_count        = var.system_node_count
  node_os_disk_size_gb     = var.node_os_disk_size_gb
  authorized_ip_ranges     = var.authorized_ip_ranges
  operator_object_id       = var.operator_object_id
  operator_principal_type  = var.operator_principal_type

  workload_identity = true
}

resource "azurerm_user_assigned_identity" "release" {
  name                = "id-release-${var.name_prefix}"
  resource_group_name = var.resource_group_name
  location            = var.location
  tags                = local.tags
}

resource "azurerm_federated_identity_credential" "release" {
  name                      = "release-agent"
  user_assigned_identity_id = azurerm_user_assigned_identity.release.id
  issuer                    = module.aks.oidc_issuer_url
  subject                   = "system:serviceaccount:akslab-app:release-agent"
  audience                  = ["api://AzureADTokenExchange"]
}
