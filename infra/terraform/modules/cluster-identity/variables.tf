variable "subscription_id" {
  type = string
}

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

# Resource IDs of the networks, subnets and route tables, by a name known at plan time.
variable "network_scopes" {
  type = map(string)
}
