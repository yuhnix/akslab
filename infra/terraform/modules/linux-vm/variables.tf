variable "name" {
  type = string
}

variable "resource_group_name" {
  type = string
}

variable "location" {
  type = string
}

variable "tags" {
  type = map(string)
}

variable "vm_size" {
  type = string
}

variable "subnet_id" {
  type = string
}

# For outbound traffic only; the network security group decides what comes in.
variable "public_ip" {
  type = bool
}

# Base64-encoded cloud-init.
variable "custom_data" {
  type    = string
  default = null
}
