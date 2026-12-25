# Tests for AKS-001

| What | Where | Azure? |
|---|---|---|
| Baseline settings, no pull grant, output contract | `../terraform/baseline.tftest.hcl` | no, mocked provider |
| Terraform and Bicep accept the same inputs and settings | `test/contracts` | no |
| Score per repair and per forbidden workaround | `internal/validation/validation_test.go` | no, simulated |
| Full session, failure and cleanup paths | `internal/engine/engine_test.go` | no, simulated |
| Real fault, reference repair, 100/100, removal | `scripts/live-acceptance.sh <backend>` | **yes, paid** |

The scenario stays `experimental` until the last row has passed for both backends.
