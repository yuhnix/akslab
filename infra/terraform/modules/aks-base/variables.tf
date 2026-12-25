variable "subscription_id" {
  type = string
}

variable "tenant_id" {
  type = string
}

variable "name" {
  type = string
}

variable "resource_group_name" {
  type = string
}

variable "node_resource_group_name" {
  type = string
}

variable "location" {
  type = string
}

variable "tags" {
  type = map(string)
}

variable "kubernetes_version" {
  type = string
}

variable "node_vm_size" {
  type = string
}

variable "system_node_count" {
  type = number
}

variable "node_os_disk_size_gb" {
  type = number
}

variable "authorized_ip_ranges" {
  type = list(string)
}

variable "operator_object_id" {
  type = string
}

variable "operator_principal_type" {
  type = string
}
