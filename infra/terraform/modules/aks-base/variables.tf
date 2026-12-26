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

# Optional: scenario features. The defaults describe the plain baseline.

variable "subnet_id" {
  type    = string
  default = null
}

# Control-plane identity; needed with a subnet of the scenario's own.
variable "identity_id" {
  type    = string
  default = null
}

# "overlay", or null to give Pods addresses from the node subnet.
variable "network_plugin_mode" {
  type    = string
  default = "overlay"
}

variable "outbound_type" {
  type    = string
  default = "loadBalancer"
}

# Whether the cluster enforces Kubernetes network policies.
variable "network_policy" {
  type    = bool
  default = false
}

variable "max_pods" {
  type    = number
  default = null
}

variable "critical_addons_only" {
  type    = bool
  default = false
}

variable "workload_identity" {
  type    = bool
  default = false
}

variable "private_cluster" {
  type    = bool
  default = false
}

variable "drain_timeout_minutes" {
  type    = number
  default = null
}
