variable "tenant_id" {
  type = string
}

variable "subscription_id" {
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

variable "storage_account_name" {
  type = string
}

variable "operator_object_id" {
  type = string
}

variable "operator_principal_type" {
  type = string
}

variable "janitor_role_definition_guid" {
  type = string
}

variable "schedule_start_time" {
  type = string
}

variable "monthly_budget_amount" {
  type = number
}

variable "budget_contact_emails" {
  type = list(string)
}

variable "budget_start_date" {
  type = string
}
