# Tests for AKS-014

| What | Where | Azure? |
|---|---|---|
| Steps and checks belong together | `internal/catalog` | no |
| Result per step, in every order and with common mistakes | `internal/validation/scenarios_test.go` | no, simulated |
| Starting state is accepted only when the group is empty | `internal/fault/fault_test.go` | no, simulated |
| Start without a cluster, connecting to it later, removal | `internal/engine/scenarios_test.go` | no, simulated |
| All steps, 100/100, removal | `scripts/live-acceptance.sh manual aks-014` | **yes, paid** |

The scenario stays `experimental` until the last row has passed.
