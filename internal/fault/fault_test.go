package fault

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/yuhnix/akslab/internal/kubernetes"
	"github.com/yuhnix/akslab/internal/labtest"
)

func init() { kubernetes.PollInterval = time.Millisecond }

func initialState(s *labtest.Site) error {
	target := Target{Scenario: s.Scenario, Outputs: s.Outputs, Azure: s, Kube: s.Kube, Location: "westeurope", Report: func(string) {}}
	if s.Scenario.Spec.PrivateCluster {
		target.Kube = nil
	}
	ops := s.Scenario.Spec.Setup.Operations
	p := ops[len(ops)-1].Params
	p.TimeoutSeconds = 1
	return expectInitialState(context.Background(), target, p)
}

// broken lists states in which a customer request must not start.
var broken = map[string]func(*labtest.Site){
	"not running": func(s *labtest.Site) { s.Stuck("Unhealthy", "x") },
	"one replica": func(s *labtest.Site) { s.Running("system-0") },
}

// wrong lists, per scenario, states that must not be offered as the exercise.
var wrong = map[string]map[string]func(*labtest.Site){
	"aks-002": {
		"works":        func(s *labtest.Site) { s.Running("system-0") },
		"other reason": func(s *labtest.Site) { s.Stuck("FailedScheduling", "0/1 nodes are available: 1 Insufficient cpu.") },
	},
	"aks-003": {
		"works":        func(s *labtest.Site) { s.Running("system-0", "system-0") },
		"other reason": func(s *labtest.Site) { s.Stuck("FailedScheduling", "0/1 nodes are available: 1 Insufficient cpu.") },
	},
	"aks-004": {
		"works": func(s *labtest.Site) { s.Running("system-0") },
		"signed in already": func(s *labtest.Site) {
			s.Stuck("Unhealthy", "Readiness probe failed: the key vault refused the request: HTTP 403")
		},
	},
	"aks-005": {
		"room left": func(s *labtest.Site) {
			s.Properties(s.Outputs.Resources["subnet"].ResourceID)["addressPrefix"] = "10.20.0.0/24"
		},
		"other reason": func(s *labtest.Site) { s.Stuck("FailedScheduling", "0/1 nodes are available: 1 Insufficient cpu.") },
	},
	"aks-006": {
		"works":         func(s *labtest.Site) { s.Running("system-0") },
		"sign-in fails": func(s *labtest.Site) { s.Stuck("Unhealthy", "sign-in to Entra ID failed: AADSTS700213") },
	},
	"aks-007": {
		"nothing blocked": func(s *labtest.Site) { s.Budget(1, 1) },
		"not running":     func(s *labtest.Site) { s.Stuck("FailedScheduling", "x") },
	},
	"aks-008": {
		"resolves already": func(s *labtest.Site) { s.VM = labtest.Probe("10.20.0.4", "401") },
	},
	"aks-009": {
		"works":          func(s *labtest.Site) { s.Running("system-0") },
		"name not found": func(s *labtest.Site) { s.Stuck("Unhealthy", "cannot reach prices.azure.com: curl exit 6, HTTP 000") },
		"service down":   func(s *labtest.Site) { s.Stuck("Unhealthy", "cannot reach prices.azure.com: curl exit 0, HTTP 503") },
	},
	"aks-010": {
		"works":       func(s *labtest.Site) { s.Running("system-0") },
		"name exists": func(s *labtest.Site) { s.Stuck("Unhealthy", "cannot reach the order data: curl exit 28, HTTP 000") },
	},
	"aks-011": broken,
	"aks-012": broken,
	"aks-013": broken,
	"aks-014": {
		"not empty": func(s *labtest.Site) { s.Append(labtest.Group+"/resources", "by-policy", nil) },
	},
}

func TestInitialStates(t *testing.T) {
	for _, sc := range labtest.Catalog(t).List() {
		id := sc.Metadata.ID
		if id == "aks-001" {
			continue // covered by the engine tests
		}
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			if err := initialState(labtest.New(t, id)); err != nil {
				t.Errorf("the intended state was refused: %v", err)
			}
			if len(wrong[id]) == 0 {
				t.Error("no wrong states are tested")
			}
			for name, change := range wrong[id] {
				t.Run(name, func(t *testing.T) {
					t.Parallel()
					s := labtest.New(t, id)
					change(s)
					if err := initialState(s); !errors.Is(err, ErrNotDemonstrated) {
						t.Errorf("got %v", err)
					}
				})
			}
		})
	}
}

func TestPutSecretIsRandomAndSilent(t *testing.T) {
	seen := map[string]bool{}
	for range 2 {
		s := labtest.New(t, "aks-004")
		op := s.Scenario.Spec.Setup.Operations[0]
		if err := putSecret(context.Background(), Target{Scenario: s.Scenario, Outputs: s.Outputs, Azure: s, Report: func(string) {}}, op.Params); err != nil {
			t.Fatal(err)
		}
		value := s.Secrets[labtest.VaultID+"/orders-db-password"]
		if len(value) < 20 || seen[value] {
			t.Fatal("the secret is short or repeated")
		}
		seen[value] = true
	}
}
