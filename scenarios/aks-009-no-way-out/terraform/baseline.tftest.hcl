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

run "firewall_allows_only_aks" {
  command = plan

  module {
    source = "../../../infra/terraform/modules/firewall"
  }

  variables {
    name                   = "afw-test"
    subnet_id              = "/subscriptions/00000000-0000-0000-0000-000000000001/resourceGroups/rg-akslab-test000001/providers/Microsoft.Network/virtualNetworks/v/subnets/AzureFirewallSubnet"
    management_subnet_id   = "/subscriptions/00000000-0000-0000-0000-000000000001/resourceGroups/rg-akslab-test000001/providers/Microsoft.Network/virtualNetworks/v/subnets/AzureFirewallManagementSubnet"
    cluster_address_prefix = "10.20.0.0/24"
  }

  assert {
    condition     = azurerm_firewall.this.sku_tier == "Basic" && azurerm_firewall_policy.this.sku == "Basic"
    error_message = "The firewall must be the Basic tier, as priced."
  }

  assert {
    condition     = length(azurerm_firewall_policy_rule_collection_group.platform.network_rule_collection) == 0 && length(azurerm_firewall_policy_rule_collection_group.platform.application_rule_collection) == 1
    error_message = "The policy may only contain what AKS itself needs."
  }
}

run "default_route_goes_to_the_firewall" {
  command = plan

  assert {
    condition     = azurerm_route.default.address_prefix == "0.0.0.0/0" && azurerm_route.default.next_hop_type == "VirtualAppliance"
    error_message = "All outbound traffic must cross the firewall."
  }
}

run "no_load_balancer_way_out" {
  command = plan

  module {
    source = "../../../infra/terraform/modules/aks-base"
  }

  variables {
    name          = "aks-akslabtest000001"
    outbound_type = "userDefinedRouting"
    subnet_id     = "/subscriptions/00000000-0000-0000-0000-000000000001/resourceGroups/rg-akslab-test000001/providers/Microsoft.Network/virtualNetworks/v/subnets/s"
  }

  assert {
    condition     = azurerm_kubernetes_cluster.this.network_profile[0].outbound_type == "userDefinedRouting" && length(azurerm_kubernetes_cluster.this.network_profile[0].load_balancer_profile) == 0
    error_message = "The cluster may not have an outbound load balancer."
  }
}
