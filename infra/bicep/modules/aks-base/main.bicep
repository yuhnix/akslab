// Disposable AKS baseline: Free control plane, Entra-only access, Azure CNI
// Overlay and no optional paid add-ons. Keep in step with
// infra/terraform/modules/aks-base/main.tf.

param name string
param location string
param nodeResourceGroupName string
param tenantId string
param tags object
param kubernetesVersion string
param nodeVmSize string
param systemNodeCount int
param nodeOsDiskSizeGb int
param authorizedIpRanges array
param operatorObjectId string
param operatorPrincipalType string

@description('Built-in role "Azure Kubernetes Service RBAC Cluster Admin".')
var aksRbacClusterAdminRole = 'b1ff04bb-8a4e-4dc4-8eb5-8693973ce19b'

resource aks 'Microsoft.ContainerService/managedClusters@2025-10-01' = {
  name: name
  location: location
  tags: tags
  sku: {
    name: 'Base'
    tier: 'Free'
  }
  identity: {
    type: 'SystemAssigned'
  }
  properties: {
    kubernetesVersion: kubernetesVersion
    dnsPrefix: name
    nodeResourceGroup: nodeResourceGroupName
    supportPlan: 'KubernetesOfficial'
    disableLocalAccounts: true
    enableRBAC: true
    aadProfile: {
      managed: true
      enableAzureRBAC: true
      tenantID: tenantId
    }
    oidcIssuerProfile: {
      enabled: true
    }
    autoUpgradeProfile: {
      upgradeChannel: 'none'
      nodeOSUpgradeChannel: 'None'
    }
    nodeProvisioningProfile: {
      mode: 'Manual'
    }
    apiServerAccessProfile: {
      authorizedIPRanges: authorizedIpRanges
      disableRunCommand: true
    }
    addonProfiles: {
      azurepolicy: {
        enabled: false
      }
    }
    agentPoolProfiles: [
      {
        name: 'system'
        mode: 'System'
        type: 'VirtualMachineScaleSets'
        count: systemNodeCount
        enableAutoScaling: false
        vmSize: nodeVmSize
        osType: 'Linux'
        osSKU: 'Ubuntu'
        osDiskType: 'Managed'
        osDiskSizeGB: nodeOsDiskSizeGb
        tags: tags
        upgradeSettings: {
          maxSurge: '10%'
        }
      }
    ]
    networkProfile: {
      networkPlugin: 'azure'
      networkPluginMode: 'overlay'
      loadBalancerSku: 'standard'
      outboundType: 'loadBalancer'
      loadBalancerProfile: {
        managedOutboundIPs: {
          count: 1
        }
      }
    }
  }
}

// The operator needs Kubernetes data-plane access inside this disposable cluster.
resource operatorAccess 'Microsoft.Authorization/roleAssignments@2022-04-01' = {
  name: guid(aks.id, operatorObjectId, aksRbacClusterAdminRole)
  scope: aks
  properties: {
    roleDefinitionId: subscriptionResourceId('Microsoft.Authorization/roleDefinitions', aksRbacClusterAdminRole)
    principalId: operatorObjectId
    principalType: operatorPrincipalType
  }
}

output resourceId string = aks.id
output name string = aks.name
output kubeletObjectId string = aks.properties.identityProfile.kubeletidentity.objectId
