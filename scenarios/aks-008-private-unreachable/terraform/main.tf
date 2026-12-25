# AKS-008 infrastructure. The resource group is created and owned by the AKSLab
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

  # The 2-vCPU size of the same series, as priced and approved by the engine.
  small_vm_size = replace(var.node_vm_size, "D4as", "D2as")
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

  subnet_id       = azurerm_subnet.nodes.id
  identity_id     = module.cluster_identity.resource_id
  private_cluster = true
}

resource "azurerm_virtual_network" "this" {
  name                = "vnet-aks-${var.name_prefix}"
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

resource "azurerm_virtual_network" "management" {
  name                = "vnet-management-${var.name_prefix}"
  resource_group_name = var.resource_group_name
  location            = var.location
  address_space       = ["10.30.0.0/16"]
  tags                = local.tags
}

resource "azurerm_subnet" "management" {
  name                 = "snet-management"
  resource_group_name  = var.resource_group_name
  virtual_network_name = azurerm_virtual_network.management.name
  address_prefixes     = ["10.30.0.0/24"]
}

resource "azurerm_virtual_network_peering" "to_management" {
  name                      = "aks-to-management"
  resource_group_name       = var.resource_group_name
  virtual_network_name      = azurerm_virtual_network.this.name
  remote_virtual_network_id = azurerm_virtual_network.management.id
  allow_forwarded_traffic   = true
}

resource "azurerm_virtual_network_peering" "from_management" {
  name                      = "management-to-aks"
  resource_group_name       = var.resource_group_name
  virtual_network_name      = azurerm_virtual_network.management.name
  remote_virtual_network_id = azurerm_virtual_network.this.id
  allow_forwarded_traffic   = true
}

# No rule of its own: Azure's defaults refuse everything from the internet.
resource "azurerm_network_security_group" "management" {
  name                = "nsg-management-${var.name_prefix}"
  resource_group_name = var.resource_group_name
  location            = var.location
  security_rule       = []
  tags                = local.tags
}

resource "azurerm_subnet_network_security_group_association" "management" {
  subnet_id                 = azurerm_subnet.management.id
  network_security_group_id = azurerm_network_security_group.management.id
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

module "management_vm" {
  source = "../../../infra/terraform/modules/linux-vm"

  name                = "vm-management"
  resource_group_name = var.resource_group_name
  location            = var.location
  tags                = local.tags
  vm_size             = local.small_vm_size
  subnet_id           = azurerm_subnet.management.id
  public_ip           = true # outbound only: the VM agent needs it to report results

  depends_on = [azurerm_subnet_network_security_group_association.management]
}
