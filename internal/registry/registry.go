// Package registry is the Azure-side session registry. It is the authoritative
// expiry and ownership record: cleanup works from it even when every local file is
// gone. The janitor runbook reads and writes the same entities.
package registry

import (
	"context"
	"errors"
	"time"

	"github.com/yuhnix/akslab/internal/safety"
)

// Phase is the cloud-side lifecycle of a session.
type Phase string

// Registry phases.
const (
	Registered     Phase = "REGISTERED"
	Active         Phase = "ACTIVE"
	Destroying     Phase = "DESTROYING"
	CleanupPending Phase = "CLEANUP_PENDING"
	Conflict       Phase = "CONFLICT"
	Destroyed      Phase = "DESTROYED"
)

// Errors returned by registries.
var (
	ErrNotFound = errors.New("not in the session registry")
	ErrChanged  = errors.New("registry record was changed concurrently")
)

// Record is one registered session.
type Record struct {
	safety.Identity
	ScenarioID string
	Backend    string
	Location   string
	Phase      Phase
	CreatedAt  time.Time
	ExpiresAt  time.Time
	ClusterID  string
	LastError  string
	UpdatedAt  time.Time

	ETag string
}

// Open reports whether the record still represents possible resources.
func (r *Record) Open() bool { return r.Phase != Destroyed }

// Heartbeat is the janitor's health record.
type Heartbeat struct {
	LastSweepAt    time.Time
	LastDryRunAt   time.Time
	RunbookVersion string
	SessionsSeen   int
	Failures       int
}

// Registry stores sessions and the janitor heartbeat.
type Registry interface {
	Insert(ctx context.Context, r *Record) error
	Get(ctx context.Context, sessionID string) (*Record, error)
	Update(ctx context.Context, r *Record) error
	ListOpen(ctx context.Context) ([]*Record, error)
	Heartbeat(ctx context.Context) (*Heartbeat, error)
}
