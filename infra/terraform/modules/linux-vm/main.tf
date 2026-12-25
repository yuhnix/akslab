# A small Linux VM that nobody can sign in to: Azure insists on an SSH key, so this
# is the public half of a key pair whose private half was destroyed. It is used
# through the VM agent only. Keep in step with
# infra/bicep/modules/linux-vm/main.bicep.

terraform {
  required_version = ">= 1.9.0"
  required_providers {
    azurerm = {
      source  = "hashicorp/azurerm"
      version = "~> 5.16"
    }
  }
}

locals {
  unusable_public_key = "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABgQDiRPeG9kO+uvtEkuXWy2QTYlqB1mlZtYoBCuXSHvp90Rav3yriT7AFUhzPOanmsKTXE0KFyi97vUHKsVqqE0cTPFYTDrUDRpm6SzxGULKY2RFg1fBOtR84U16yQhnV4c+yrFbSX3DlPJizqOsC3Dq8WPByaSZxvrSk2R85hBM8Wuw++8gqJf0BZySOukTIkj31zh5HlLA09XYrqLeLV/Sv+DdJejwR1o+jj7Poe5DYZ1zmN7RK4QT8/rwN5BGblzHBOJSvgvPvWMEP57HQPjFgaVi6kd+1GSLKBW25fYSQA/bwKYL/Hl/ltTBB9mxw9saNKzb9CxWc1hfLhOW4WIXza8Of/7PuV2cX4KDYFDOvynK80tD4Xrzsr7C2iVlDmHTB52IXQsW8DWiDdvCQz2KI8L6qdiaD/woO8LW5cwnGPyGHtoRnyv+SDg8ARbVQZwYOLt0WMQaBjkfVMKfI1G4oXwE4sCtPqp64rc0hmqFCYafdrGSzX2GTwVPpQMWwRKc= akslab-no-login"
  nvme                = endswith(var.vm_size, "_v6") # v6 sizes have no SCSI controller
}

resource "azurerm_public_ip" "this" {
  count = var.public_ip ? 1 : 0

  name                = "pip-${var.name}"
  resource_group_name = var.resource_group_name
  location            = var.location
  allocation_method   = "Static"
  sku                 = "Standard"
  tags                = var.tags
}

resource "azurerm_network_interface" "this" {
  name                = "nic-${var.name}"
  resource_group_name = var.resource_group_name
  location            = var.location
  tags                = var.tags

  ip_configuration {
    name                          = "primary"
    subnet_id                     = var.subnet_id
    private_ip_address_allocation = "Dynamic"
    public_ip_address_id          = one(azurerm_public_ip.this[*].id)
  }
}

resource "azurerm_linux_virtual_machine" "this" {
  name                            = var.name
  resource_group_name             = var.resource_group_name
  location                        = var.location
  size                            = var.vm_size
  admin_username                  = "akslab"
  disable_password_authentication = true
  network_interface_ids           = [azurerm_network_interface.this.id]
  disk_controller_type            = local.nvme ? "NVMe" : "SCSI"
  secure_boot_enabled             = true
  vtpm_enabled                    = true
  custom_data                     = var.custom_data
  tags                            = var.tags

  admin_ssh_key {
    username   = "akslab"
    public_key = local.unusable_public_key
  }

  os_disk {
    name                 = "disk-${var.name}"
    caching              = "ReadWrite"
    storage_account_type = "StandardSSD_LRS"
    disk_size_gb         = 32
  }

  source_image_reference {
    publisher = "Canonical"
    offer     = "ubuntu-24_04-lts"
    sku       = "server"
    version   = "latest"
  }
}
