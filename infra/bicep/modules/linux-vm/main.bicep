// A small Linux VM that nobody can sign in to: Azure insists on an SSH key, so this
// is the public half of a key pair whose private half was destroyed. It is used
// through the VM agent only. Keep in step with
// infra/terraform/modules/linux-vm/main.tf.

param name string
param location string
param tags object
param vmSize string
param subnetId string
@description('For outbound traffic only; the network security group decides what comes in.')
param publicIp bool
@description('Base64-encoded cloud-init.')
param customData string = ''
param adminUsername string = 'akslab'

var unusablePublicKey = 'ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABgQDiRPeG9kO+uvtEkuXWy2QTYlqB1mlZtYoBCuXSHvp90Rav3yriT7AFUhzPOanmsKTXE0KFyi97vUHKsVqqE0cTPFYTDrUDRpm6SzxGULKY2RFg1fBOtR84U16yQhnV4c+yrFbSX3DlPJizqOsC3Dq8WPByaSZxvrSk2R85hBM8Wuw++8gqJf0BZySOukTIkj31zh5HlLA09XYrqLeLV/Sv+DdJejwR1o+jj7Poe5DYZ1zmN7RK4QT8/rwN5BGblzHBOJSvgvPvWMEP57HQPjFgaVi6kd+1GSLKBW25fYSQA/bwKYL/Hl/ltTBB9mxw9saNKzb9CxWc1hfLhOW4WIXza8Of/7PuV2cX4KDYFDOvynK80tD4Xrzsr7C2iVlDmHTB52IXQsW8DWiDdvCQz2KI8L6qdiaD/woO8LW5cwnGPyGHtoRnyv+SDg8ARbVQZwYOLt0WMQaBjkfVMKfI1G4oXwE4sCtPqp64rc0hmqFCYafdrGSzX2GTwVPpQMWwRKc= akslab-no-login'
// v6 sizes have no SCSI controller.
var nvme = endsWith(vmSize, '_v6')

resource pip 'Microsoft.Network/publicIPAddresses@2024-05-01' = if (publicIp) {
  name: 'pip-${name}'
  location: location
  tags: tags
  sku: {
    name: 'Standard'
  }
  properties: {
    publicIPAllocationMethod: 'Static'
  }
}

resource nic 'Microsoft.Network/networkInterfaces@2024-05-01' = {
  name: 'nic-${name}'
  location: location
  tags: tags
  properties: {
    ipConfigurations: [
      {
        name: 'primary'
        properties: {
          subnet: {
            id: subnetId
          }
          privateIPAllocationMethod: 'Dynamic'
          publicIPAddress: publicIp ? {
            id: pip.id
          } : null
        }
      }
    ]
  }
}

resource vm 'Microsoft.Compute/virtualMachines@2024-07-01' = {
  name: name
  location: location
  tags: tags
  properties: {
    hardwareProfile: {
      vmSize: vmSize
    }
    securityProfile: {
      securityType: 'TrustedLaunch'
      uefiSettings: {
        secureBootEnabled: true
        vTpmEnabled: true
      }
    }
    osProfile: {
      computerName: name
      adminUsername: adminUsername
      customData: empty(customData) ? null : customData
      linuxConfiguration: {
        disablePasswordAuthentication: true
        ssh: {
          publicKeys: [
            {
              path: '/home/${adminUsername}/.ssh/authorized_keys'
              keyData: unusablePublicKey
            }
          ]
        }
      }
    }
    storageProfile: {
      diskControllerType: nvme ? 'NVMe' : 'SCSI'
      imageReference: {
        publisher: 'Canonical'
        offer: 'ubuntu-24_04-lts'
        sku: 'server'
        version: 'latest'
      }
      osDisk: {
        name: 'disk-${name}'
        createOption: 'FromImage'
        caching: 'ReadWrite'
        deleteOption: 'Delete'
        diskSizeGB: 32
        managedDisk: {
          storageAccountType: 'StandardSSD_LRS'
        }
      }
    }
    networkProfile: {
      networkInterfaces: [
        {
          id: nic.id
        }
      ]
    }
  }
}

output resourceId string = vm.id
output name string = vm.name
output privateIp string = nic.properties.ipConfigurations[0].properties.privateIPAddress
