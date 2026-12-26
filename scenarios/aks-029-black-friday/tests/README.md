# Tests for AKS-029

| What | Where | Azure? |
|---|---|---|
| Baseline settings that the exercise depends on | `../terraform/baseline.tftest.hcl` | no, mocked provider |
| Terraform and Bicep accept the same inputs and settings | `test/contracts` | no |
| Score per solution and per shortcut | `internal/validation/scenarios_test.go` | no, simulated |
| Starting state is accepted, and refused when the application is not healthy | `internal/fault/fault_test.go` | no, simulated |
| Full session, failure and cleanup paths | `internal/engine/engine_test.go` | no, simulated |
| Healthy start, reference solution, 100/100, removal | `scripts/live-acceptance.sh <backend> aks-029` | **yes, paid** |

The scenario stays `experimental` until the last row has passed for both backends.
