# Persistent AKSLab control resources, installed once by `akslab bootstrap`.

terraform {
  required_version = ">= 1.9.0"
  required_providers {
    azurerm = {
      source  = "hashicorp/azurerm"
      version = "~> 5.16"
    }
  }
}

provider "azurerm" {
  subscription_id                 = var.subscription_id
  tenant_id                       = var.tenant_id
  use_cli                         = true
  storage_use_azuread             = true
  resource_provider_registrations = "none"
  features {}
}

module "expiry_service" {
  source = "../modules/expiry-service"

  subscription_id              = var.subscription_id
  resource_group_name          = var.resource_group_name
  location                     = var.location
  tags                         = var.tags
  storage_account_name         = var.storage_account_name
  operator_object_id           = var.operator_object_id
  operator_principal_type      = var.operator_principal_type
  janitor_role_definition_guid = var.janitor_role_definition_guid
  schedule_start_time          = var.schedule_start_time
  monthly_budget_amount        = var.monthly_budget_amount
  budget_contact_emails        = var.budget_contact_emails
  budget_start_date            = var.budget_start_date
}
