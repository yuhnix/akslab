# AKS-023 infrastructure. The resource group is created and owned by the AKSLab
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

  subnet_id   = azurerm_subnet.nodes.id
  identity_id = module.cluster_identity.resource_id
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

# The data service. It has no way to the internet.
resource "azurerm_subnet" "data" {
  name                 = "snet-data"
  resource_group_name  = var.resource_group_name
  virtual_network_name = azurerm_virtual_network.this.name
  address_prefixes     = ["10.20.8.0/24"]

  default_outbound_access_enabled = false
}

# The starting fault: the cluster used to be in 10.20.100.0/24.
resource "azurerm_network_security_group" "data" {
  name                = "nsg-data-${var.name_prefix}"
  resource_group_name = var.resource_group_name
  location            = var.location
  tags                = local.tags
}

resource "azurerm_network_security_rule" "orders" {
  name                        = "cluster-to-orders"
  resource_group_name         = var.resource_group_name
  network_security_group_name = azurerm_network_security_group.data.name
  priority                    = 200
  direction                   = "Inbound"
  access                      = "Allow"
  protocol                    = "Tcp"
  source_address_prefix       = "10.20.100.0/24"
  source_port_range           = "*"
  destination_address_prefix  = azurerm_subnet.data.address_prefixes[0]
  destination_port_range      = "8080"
}

resource "azurerm_network_security_rule" "others" {
  name                        = "deny-other-traffic"
  resource_group_name         = var.resource_group_name
  network_security_group_name = azurerm_network_security_group.data.name
  priority                    = 4000
  direction                   = "Inbound"
  access                      = "Deny"
  protocol                    = "*"
  source_address_prefix       = "*"
  source_port_range           = "*"
  destination_address_prefix  = "*"
  destination_port_range      = "*"
}

resource "azurerm_subnet_network_security_group_association" "data" {
  subnet_id                 = azurerm_subnet.data.id
  network_security_group_id = azurerm_network_security_group.data.id
}

module "data_vm" {
  source = "../../../infra/terraform/modules/linux-vm"

  name                = "vm-data"
  resource_group_name = var.resource_group_name
  location            = var.location
  tags                = local.tags
  vm_size             = local.small_vm_size
  subnet_id           = azurerm_subnet.data.id
  public_ip           = false
  custom_data         = filebase64("${path.module}/../data-vm.cloud-init.yaml")

  depends_on = [azurerm_subnet_network_security_group_association.data]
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
