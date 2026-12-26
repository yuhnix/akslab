# Tests for AKS-033

| What | Where | Azure? |
|---|---|---|
| Steps and checks belong together | `internal/catalog` | no |
| Baseline settings that the exercise depends on | `../terraform/baseline.tftest.hcl` | no, mocked provider |
| Terraform and Bicep accept the same inputs and settings | `test/contracts` | no |
| Result per step, in every order and with common mistakes | `internal/validation/scenarios_advanced_test.go` | no, simulated |
| Starting state is accepted, and refused when it is different | `internal/fault/fault_test.go` | no, simulated |
| All steps, 100/100, removal | `scripts/live-acceptance.sh <backend> aks-033` | **yes, paid** |

The scenario stays `experimental` until the last row has passed for both backends.
