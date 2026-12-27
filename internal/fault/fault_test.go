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
	target := Target{Scenario: s.Scenario, Outputs: s.Outputs, Azure: s, Kube: s.Client(), Location: "westeurope", Report: func(string) {}}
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
	"aks-015": {
		"works":    func(s *labtest.Site) { s.Running("system-0") },
		"no name":  func(s *labtest.Site) { s.Stuck("Unhealthy", "cannot fetch the menu: curl exit 6, HTTP 000") },
		"app down": func(s *labtest.Site) { s.Stuck("Unhealthy", "cannot fetch the menu: curl exit 0, HTTP 500") },
	},
	"aks-016": {
		"works":         func(s *labtest.Site) { s.Running("system-0") },
		"another crash": func(s *labtest.Site) { s.Stuck("BackOff", "x"); s.Terminated("Error", 1) },
	},
	"aks-017": {
		"works":        func(s *labtest.Site) { s.Running("system-0", "system-0", "system-0") },
		"other reason": func(s *labtest.Site) { s.Refused("violates PodSecurity") },
	},
	"aks-018": {
		"works":        func(s *labtest.Site) { s.Running("system-0") },
		"other reason": func(s *labtest.Site) { s.Stuck("FailedScheduling", "waiting for a volume") },
	},
	"aks-019": {
		"works":   func(s *labtest.Site) { s.Running("system-0") },
		"refused": func(s *labtest.Site) { s.Stuck("Unhealthy", "cannot reach the stock service: curl exit 7, HTTP 000") },
	},
	"aks-020": {
		"works":            func(s *labtest.Site) { s.Scaling(true, "") },
		"not measured yet": func(s *labtest.Site) { s.Scaling(false, "no metrics returned from resource metrics API") },
		"not running":      func(s *labtest.Site) { s.Stuck("Unhealthy", "x") },
	},
	"aks-021": {
		"works": func(s *labtest.Site) { s.Running("system-0") },
		"no account": func(s *labtest.Site) {
			s.Stuck("Unhealthy", "the cluster refused to list the Pods: curl exit 0, HTTP 401")
		},
	},
	"aks-022": {
		"works":         func(s *labtest.Site) { s.Running("system-0") },
		"still loading": func(s *labtest.Site) { s.Stuck("Unhealthy", "Readiness probe failed: loading the road map") },
	},
	"aks-023": {
		"works":    func(s *labtest.Site) { s.Running("system-0") },
		"no route": func(s *labtest.Site) { s.Stuck("Unhealthy", "cannot reach the order data: curl exit 7, HTTP 000") },
	},
	"aks-024": {
		"works":       func(s *labtest.Site) { s.Running("system-0") },
		"not running": func(s *labtest.Site) { s.Stuck("FailedScheduling", "x") },
	},
	"aks-025": {
		"works":        func(s *labtest.Site) { s.Running("system-0", "system-0") },
		"other reason": func(s *labtest.Site) { s.Refused("exceeded quota") },
	},
	"aks-026": {
		"has an address": func(s *labtest.Site) { s.Address("intranet", "10.20.4.4") },
		"other reason": func(s *labtest.Site) {
			s.Running("system-0", "system-0")
			s.ServiceWarning("intranet", "subnet not found")
		},
		"not running": func(s *labtest.Site) { s.Stuck("Unhealthy", "x") },
	},
	"aks-033": {"already deployed": func(s *labtest.Site) {
		s.Write("{apiVersion: apps/v1, kind: Deployment, metadata: {name: webshop, namespace: akslab-app}}")
	}},
	"aks-034": {"not running": broken["not running"]},
	"aks-035": {"not running": broken["not running"]},
	"aks-036": broken,
	"aks-037": {
		"web shop not ready": func(s *labtest.Site) { s.Ready("webshop", 1) },
		"already deployed": func(s *labtest.Site) {
			s.Write("{apiVersion: apps/v1, kind: Deployment, metadata: {name: mcp, namespace: akslab-app}}")
		},
	},
	"aks-038": {
		"works":        func(s *labtest.Site) { s.Running("system-0", "system-0") },
		"other reason": func(s *labtest.Site) { s.Stuck("Failed", "Error: ImagePullBackOff") },
	},
	"aks-039": {"already deployed": func(s *labtest.Site) {
		s.Write("{apiVersion: apps/v1, kind: Deployment, metadata: {name: predictor, namespace: akslab-app}}")
	}},
	"aks-040": {"already deployed": func(s *labtest.Site) {
		s.Write("{apiVersion: apps/v1, kind: Deployment, metadata: {name: assistant, namespace: akslab-app}}")
	}},
	"aks-041": {
		"works":       func(s *labtest.Site) { s.Running("system-0") },
		"no forecast": func(s *labtest.Site) { s.Stuck("Unhealthy", "cannot ask the predictor: timed out") },
	},
	"aks-042": {
		"works":     func(s *labtest.Site) { s.Running("system-0") },
		"no answer": func(s *labtest.Site) { s.Stuck("Unhealthy", "cannot ask the assistant: timed out") },
	},
	"aks-043": {"not running": broken["not running"]},
	"aks-044": {"not running": broken["not running"]},
	"aks-027": broken,
	"aks-028": broken,
	"aks-029": broken,
	"aks-030": {"not running": broken["not running"]},
	"aks-031": {"not running": broken["not running"]},
	"aks-032": broken,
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
