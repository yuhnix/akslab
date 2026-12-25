// Package session defines a lab session and its lifecycle.
package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/yuhnix/akslab/internal/safety"
)

// State is a lifecycle state.
type State string

// Lifecycle states, see docs/architecture.md.
const (
	Planned        State = "PLANNED"
	Provisioning   State = "PROVISIONING"
	SettingUp      State = "SETTING_UP"
	Ready          State = "READY"
	Checking       State = "CHECKING"
	Completed      State = "COMPLETED"
	Failed         State = "FAILED"
	Destroying     State = "DESTROYING"
	CleanupPending State = "CLEANUP_PENDING"
	Destroyed      State = "DESTROYED"
)

var transitions = map[State][]State{
	Planned:        {Provisioning, Failed, Destroying},
	Provisioning:   {SettingUp, Failed, Destroying},
	SettingUp:      {Ready, Failed, Destroying},
	Ready:          {Checking, Destroying},
	Checking:       {Ready, Completed, Destroying},
	Completed:      {Checking, Destroying},
	Failed:         {Destroying},
	Destroying:     {CleanupPending, Destroyed, Destroying},
	CleanupPending: {Destroying},
}

// ErrTransition marks an illegal lifecycle change.
var ErrTransition = errors.New("illegal session transition")

// Outputs is the common provisioning output contract.
type Outputs struct {
	SchemaVersion         int                 `json:"schemaVersion"`
	SessionID             string              `json:"sessionId"`
	SubscriptionID        string              `json:"subscriptionId"`
	TenantID              string              `json:"tenantId"`
	ResourceGroupName     string              `json:"resourceGroupName"`
	NodeResourceGroupName string              `json:"nodeResourceGroupName"`
	AKS                   AKS                 `json:"aks"`
	Resources             map[string]Resource `json:"resources"`
}

// AKS identifies the session cluster.
type AKS struct {
	ResourceID      string `json:"resourceId"`
	Name            string `json:"name"`
	KubeletObjectID string `json:"kubeletObjectId"`
}

// Resource identifies an additional session resource.
type Resource struct {
	ResourceID  string `json:"resourceId"`
	Name        string `json:"name"`
	LoginServer string `json:"loginServer,omitempty"`
	URI         string `json:"uri,omitempty"`
	ClientID    string `json:"clientId,omitempty"`
	PrincipalID string `json:"principalId,omitempty"`
	PrivateIP   string `json:"privateIp,omitempty"`
}

// Resource returns a named resource.
func (o Outputs) Resource(key string) (Resource, error) {
	r, ok := o.Resources[key]
	if !ok {
		return r, fmt.Errorf("session has no resource %q", key)
	}
	return r, nil
}

// Session is the local record of one lab.
type Session struct {
	SchemaVersion     int             `json:"schemaVersion"`
	ID                string          `json:"id"`
	Nonce             string          `json:"nonce"`
	ScenarioID        string          `json:"scenarioId"`
	ScenarioVersion   string          `json:"scenarioVersion"`
	ScenarioHash      string          `json:"scenarioHash"`
	Backend           string          `json:"backend"`
	SubscriptionID    string          `json:"subscriptionId"`
	TenantID          string          `json:"tenantId"`
	Location          string          `json:"location"`
	NodeVMSize        string          `json:"nodeVmSize"`
	KubernetesVersion string          `json:"kubernetesVersion,omitempty"`
	State             State           `json:"state"`
	StateReason       string          `json:"stateReason,omitempty"`
	CreatedAt         time.Time       `json:"createdAt"`
	ExpiresAt         time.Time       `json:"expiresAt"`
	ReadyAt           *time.Time      `json:"readyAt,omitempty"`
	EndedAt           *time.Time      `json:"endedAt,omitempty"`
	EstimatedCostEUR  float64         `json:"estimatedCostEur"`
	Outputs           *Outputs        `json:"outputs,omitempty"`
	HintsRevealed     int             `json:"hintsRevealed"`
	SolutionRevealed  bool            `json:"solutionRevealed"`
	LastReport        json.RawMessage `json:"lastReport,omitempty"`
}

// Transition moves the session to a new state if the lifecycle allows it.
func (s *Session) Transition(to State, reason string) error {
	if !slices.Contains(transitions[s.State], to) {
		return fmt.Errorf("%w: %s to %s", ErrTransition, s.State, to)
	}
	s.State, s.StateReason = to, reason
	return nil
}

// Terminal reports whether nothing is left to clean up.
func (s *Session) Terminal() bool { return s.State == Destroyed }

// Expired reports whether the billing deadline has passed. It is independent of
// the lifecycle state.
func (s *Session) Expired(now time.Time) bool { return !now.Before(s.ExpiresAt) }

// Usable reports whether the learner can work in the session.
func (s *Session) Usable() bool {
	return s.State == Ready || s.State == Checking || s.State == Completed
}

// StepsDone counts the checks that passed one after another in the last report.
func (s *Session) StepsDone() int {
	var rep struct {
		Checks []struct{ State string }
	}
	if len(s.LastReport) == 0 || json.Unmarshal(s.LastReport, &rep) != nil {
		return 0
	}
	for i, c := range rep.Checks {
		if c.State != "PASS" {
			return i
		}
	}
	return len(rep.Checks)
}

// Identity returns the ownership identity shared with the cloud registry.
func (s *Session) Identity() safety.Identity {
	return safety.Identity{
		SessionID: s.ID, SubscriptionID: s.SubscriptionID, TenantID: s.TenantID, Nonce: s.Nonce,
		ResourceGroupName:     safety.ResourceGroupName(s.ID),
		NodeResourceGroupName: safety.NodeResourceGroupName(s.ID),
	}
}
