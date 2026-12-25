# AKS-010 infrastructure. The resource group is created and owned by the AKSLab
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

  depends_on = [azurerm_subnet_route_table_association.nodes]
}

# Spoke 1: the cluster.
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

# Hub: the firewall. Azure prescribes the names of its two subnets.
resource "azurerm_virtual_network" "hub" {
  name                = "vnet-hub-${var.name_prefix}"
  resource_group_name = var.resource_group_name
  location            = var.location
  address_space       = ["10.30.0.0/16"]
  tags                = local.tags
}

resource "azurerm_subnet" "firewall" {
  name                 = "AzureFirewallSubnet"
  resource_group_name  = var.resource_group_name
  virtual_network_name = azurerm_virtual_network.hub.name
  address_prefixes     = ["10.30.0.0/26"]
}

resource "azurerm_subnet" "firewall_management" {
  name                 = "AzureFirewallManagementSubnet"
  resource_group_name  = var.resource_group_name
  virtual_network_name = azurerm_virtual_network.hub.name
  address_prefixes     = ["10.30.0.64/26"]
}

module "firewall" {
  source = "../../../infra/terraform/modules/firewall"

  name                   = "afw-${var.name_prefix}"
  resource_group_name    = var.resource_group_name
  location               = var.location
  tags                   = local.tags
  subnet_id              = azurerm_subnet.firewall.id
  management_subnet_id   = azurerm_subnet.firewall_management.id
  cluster_address_prefix = azurerm_subnet.nodes.address_prefixes[0]
}

# Spoke 2: the data service. It has no way to or from the internet.
resource "azurerm_virtual_network" "data" {
  name                = "vnet-data-${var.name_prefix}"
  resource_group_name = var.resource_group_name
  location            = var.location
  address_space       = ["10.40.0.0/16"]
  tags                = local.tags
}

resource "azurerm_subnet" "data" {
  name                 = "snet-data"
  resource_group_name  = var.resource_group_name
  virtual_network_name = azurerm_virtual_network.data.name
  address_prefixes     = ["10.40.0.0/24"]

  default_outbound_access_enabled = false
}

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
  source_address_prefix       = azurerm_subnet.nodes.address_prefixes[0]
  source_port_range           = "*"
  destination_address_prefix  = azurerm_subnet.data.address_prefixes[0]
  destination_port_range      = "8080"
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

resource "azurerm_private_dns_zone" "data" {
  name                = "data.akslab.internal"
  resource_group_name = var.resource_group_name
  tags                = local.tags
}

resource "azurerm_private_dns_a_record" "orders" {
  name                = "orders"
  private_dns_zone_id = azurerm_private_dns_zone.data.id
  ttl                 = 60
  records             = [module.data_vm.private_ip]
}

resource "azurerm_private_dns_zone_virtual_network_link" "hub" {
  name                = "hub"
  private_dns_zone_id = azurerm_private_dns_zone.data.id
  virtual_network_id  = azurerm_virtual_network.hub.id
}

# Already there: spoke 1 to the hub, and its route to the data network. The data
# network has a route table, but nothing connects it to the hub yet.
resource "azurerm_virtual_network_peering" "aks_to_hub" {
  name                      = "aks-to-hub"
  resource_group_name       = var.resource_group_name
  virtual_network_name      = azurerm_virtual_network.this.name
  remote_virtual_network_id = azurerm_virtual_network.hub.id
  allow_forwarded_traffic   = true
}

resource "azurerm_virtual_network_peering" "hub_to_aks" {
  name                      = "hub-to-aks"
  resource_group_name       = var.resource_group_name
  virtual_network_name      = azurerm_virtual_network.hub.name
  remote_virtual_network_id = azurerm_virtual_network.this.id
  allow_forwarded_traffic   = true
}

resource "azurerm_route_table" "nodes" {
  name                = "rt-nodes-${var.name_prefix}"
  resource_group_name = var.resource_group_name
  location            = var.location
  tags                = local.tags
}

resource "azurerm_route" "data" {
  name                   = "data-network"
  resource_group_name    = var.resource_group_name
  route_table_name       = azurerm_route_table.nodes.name
  address_prefix         = "10.40.0.0/16"
  next_hop_type          = "VirtualAppliance"
  next_hop_in_ip_address = module.firewall.private_ip
}

resource "azurerm_subnet_route_table_association" "nodes" {
  subnet_id      = azurerm_subnet.nodes.id
  route_table_id = azurerm_route_table.nodes.id
}

resource "azurerm_route_table" "data" {
  name                = "rt-data-${var.name_prefix}"
  resource_group_name = var.resource_group_name
  location            = var.location
  tags                = local.tags
}

resource "azurerm_subnet_route_table_association" "data" {
  subnet_id      = azurerm_subnet.data.id
  route_table_id = azurerm_route_table.data.id
}

module "cluster_identity" {
  source = "../../../infra/terraform/modules/cluster-identity"

  subscription_id     = var.subscription_id
  name                = "id-aks-${var.name_prefix}"
  resource_group_name = var.resource_group_name
  location            = var.location
  tags                = local.tags
  network_scopes      = { network = azurerm_virtual_network.this.id, routes = azurerm_route_table.nodes.id }
}
