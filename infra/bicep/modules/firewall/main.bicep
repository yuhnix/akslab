// Azure Firewall Basic with a policy that allows what AKS itself needs and nothing
// else. Billed per hour while it exists. Keep in step with
// infra/terraform/modules/firewall/main.tf.

param name string
param location string
param tags object
param subnetId string
param managementSubnetId string
param clusterAddressPrefix string

// Basic needs a second address and subnet for its own management traffic.
resource pips 'Microsoft.Network/publicIPAddresses@2024-05-01' = [for purpose in ['data', 'management']: {
  name: 'pip-${name}-${purpose}'
  location: location
  tags: tags
  sku: {
    name: 'Standard'
  }
  properties: {
    publicIPAllocationMethod: 'Static'
  }
}]

resource policy 'Microsoft.Network/firewallPolicies@2024-05-01' = {
  name: '${name}-policy'
  location: location
  tags: tags
  properties: {
    sku: {
      tier: 'Basic'
    }
  }

  resource platform 'ruleCollectionGroups' = {
    name: 'platform'
    properties: {
      priority: 200
      ruleCollections: [
        {
          ruleCollectionType: 'FirewallPolicyFilterRuleCollection'
          name: 'aks-required'
          priority: 200
          action: {
            type: 'Allow'
          }
          rules: [
            {
              ruleType: 'ApplicationRule'
              name: 'aks-fqdn-tag'
              sourceAddresses: [clusterAddressPrefix]
              fqdnTags: ['AzureKubernetesService']
              protocols: [
                {
                  protocolType: 'Http'
                  port: 80
                }
                {
                  protocolType: 'Https'
                  port: 443
                }
              ]
            }
          ]
        }
      ]
    }
  }
}

resource firewall 'Microsoft.Network/azureFirewalls@2024-05-01' = {
  name: name
  location: location
  tags: tags
  properties: {
    sku: {
      name: 'AZFW_VNet'
      tier: 'Basic'
    }
    firewallPolicy: {
      id: policy.id
    }
    ipConfigurations: [
      {
        name: 'data'
        properties: {
          subnet: {
            id: subnetId
          }
          publicIPAddress: {
            id: pips[0].id
          }
        }
      }
    ]
    managementIpConfiguration: {
      name: 'management'
      properties: {
        subnet: {
          id: managementSubnetId
        }
        publicIPAddress: {
          id: pips[1].id
        }
      }
    }
  }
  // Azure refuses parallel changes to a policy and the firewall that uses it.
  dependsOn: [policy::platform]
}

output resourceId string = firewall.id
output name string = firewall.name
output privateIp string = firewall.properties.ipConfigurations[0].properties.privateIPAddress
output publicIp string = pips[0].properties.ipAddress
output policyId string = policy.id
output policyName string = policy.name
