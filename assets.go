// Package akslab embeds the version-matched scenarios, infrastructure code,
// schemas and janitor runbook, so a released binary only ever runs the trusted
// content it was built with.
package akslab

import "embed"

// Assets holds everything AKSLab deploys or validates against.
//
//go:embed schemas pricing janitor/runbook infra scenarios
//go:embed scenarios/*/terraform/.terraform.lock.hcl
//go:embed infra/terraform/bootstrap/.terraform.lock.hcl
var Assets embed.FS
