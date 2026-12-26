# AKS-024 infrastructure. The resource group is created and owned by the AKSLab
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

  subnet_id   = azurerm_subnet.nodes.id
  identity_id = module.cluster_identity.resource_id

  depends_on = [azurerm_private_dns_zone_virtual_network_link.this]
}

resource "azurerm_virtual_network" "this" {
  name                = "vnet-${var.name_prefix}"
  resource_group_name = var.resource_group_name
  location            = var.location
  address_space       = ["10.20.0.0/16"]
  tags                = local.tags
}

resource "azurerm_subnet" "nodes" {
  name                 = "snet-nodes"
  resource_group_name  = var.resource_group_name
  virtual_network_name = azurerm_virtual_network.this.name
  address_prefixes     = ["10.20.0.0/24"]
}

# The zone that replaces the DNS server of the data team. Nothing listens on the
# address: the application only looks it up.
resource "azurerm_private_dns_zone" "data" {
  name                = "data.akslab.internal"
  resource_group_name = var.resource_group_name
  tags                = local.tags
}

resource "azurerm_private_dns_a_record" "customers" {
  name                = "customers"
  private_dns_zone_id = azurerm_private_dns_zone.data.id
  ttl                 = 60
  records             = ["10.20.8.10"]
}

resource "azurerm_private_dns_zone_virtual_network_link" "this" {
  name                = "cluster-network"
  private_dns_zone_id = azurerm_private_dns_zone.data.id
  virtual_network_id  = azurerm_virtual_network.this.id
}

module "cluster_identity" {
  source = "../../../infra/terraform/modules/cluster-identity"

  subscription_id     = var.subscription_id
  name                = "id-aks-${var.name_prefix}"
  resource_group_name = var.resource_group_name
  location            = var.location
  tags                = local.tags
  network_scopes      = { network = azurerm_virtual_network.this.id }
}
