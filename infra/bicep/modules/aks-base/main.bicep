// Disposable AKS baseline: Free control plane, Entra-only access and no optional
// paid add-ons. The defaults of the optional parameters give a public cluster with
// Azure CNI Overlay in a network that AKS manages. Keep in step with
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

// Optional: scenario features. The defaults describe the plain baseline.
param subnetId string = ''
@description('Control-plane identity; needed with a subnet of the scenario\'s own.')
param identityId string = ''
@description('"overlay", or empty to give Pods addresses from the node subnet.')
param networkPluginMode string = 'overlay'
param outboundType string = 'loadBalancer'
@description('Whether the cluster enforces Kubernetes network policies.')
param networkPolicy bool = false
param maxPods int?
param criticalAddonsOnly bool = false
param workloadIdentity bool = false
param privateCluster bool = false
param drainTimeoutMinutes int?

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
  identity: empty(identityId) ? {
    type: 'SystemAssigned'
  } : {
    type: 'UserAssigned'
    userAssignedIdentities: {
      '${identityId}': {}
    }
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
    securityProfile: {
      workloadIdentity: {
        enabled: workloadIdentity
      }
    }
    autoUpgradeProfile: {
      upgradeChannel: 'none'
      nodeOSUpgradeChannel: 'None'
    }
    nodeProvisioningProfile: {
      mode: 'Manual'
    }
    // A private API server has no public DNS name either.
    apiServerAccessProfile: privateCluster ? {
      enablePrivateCluster: true
      enablePrivateClusterPublicFQDN: false
      privateDNSZone: 'system'
      disableRunCommand: true
    } : {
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
        maxPods: maxPods
        vnetSubnetID: empty(subnetId) ? null : subnetId
        nodeTaints: criticalAddonsOnly ? ['CriticalAddonsOnly=true:NoSchedule'] : null
        upgradeSettings: {
          maxSurge: '10%'
          drainTimeoutInMinutes: drainTimeoutMinutes
        }
      }
    ]
    networkProfile: {
      networkPlugin: 'azure'
      networkPluginMode: empty(networkPluginMode) ? null : networkPluginMode
      loadBalancerSku: 'standard'
      outboundType: outboundType
      // Cilium enforces network policies. Without it AKS accepts and ignores them.
      networkDataplane: networkPolicy ? 'cilium' : 'azure'
      networkPolicy: networkPolicy ? 'cilium' : null
      loadBalancerProfile: outboundType == 'loadBalancer' ? {
        managedOutboundIPs: {
          count: 1
        }
      } : null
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
output oidcIssuerUrl string = aks.properties.oidcIssuerProfile.issuerURL
