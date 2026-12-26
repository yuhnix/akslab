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

run "identity_is_limited_to_the_nodes" {
  command = plan

  module {
    source = "../../../infra/terraform/modules/cluster-identity"
  }

  variables {
    name           = "id-test"
    network_scopes = { nodes = "/subscriptions/00000000-0000-0000-0000-000000000001/resourceGroups/rg-akslab-test000001/providers/Microsoft.Network/virtualNetworks/v/subnets/snet-nodes" }
  }

  assert {
    condition     = length(azurerm_role_assignment.network) == 1
    error_message = "The identity must not have rights on the office subnet."
  }
}

run "two_separate_subnets" {
  command = plan

  assert {
    condition     = azurerm_subnet.nodes.address_prefixes[0] == "10.20.0.0/24" && azurerm_subnet.office.address_prefixes[0] == "10.20.4.0/24"
    error_message = "The address must come from another subnet than the nodes."
  }
}
