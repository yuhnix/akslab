# Changelog

## Unreleased

First implementation. Not accepted on live Azure.

- CLI with `init`, `doctor`, `bootstrap`, `list`, `describe`, `estimate`, `start`,
  `status`, `challenge`, `context`, `hint`, `check`, `solution`, `reset`, `destroy`
  and `cleanup`.
- Terraform and Bicep backends with one input and output contract.
- Cloud-side expiry service with a session registry.
- Retail estimates in EUR from the Azure Retail Prices API.
- Scenario AKS-001, The Forbidden Registry (`experimental`).

Schema versions: scenario `akslab.io/v1alpha1`, outputs 1, report 1, registry 1.
