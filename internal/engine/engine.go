// Package engine orchestrates the session lifecycle: preflight, provisioning,
// fault setup, validation and verified cleanup.
package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"time"

	k8s "k8s.io/client-go/kubernetes"

	"github.com/yuhnix/akslab/internal/azure"
	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/config"
	"github.com/yuhnix/akslab/internal/fault"
	"github.com/yuhnix/akslab/internal/kubernetes"
	"github.com/yuhnix/akslab/internal/pricing"
	"github.com/yuhnix/akslab/internal/providers"
	"github.com/yuhnix/akslab/internal/registry"
	"github.com/yuhnix/akslab/internal/session"
	"github.com/yuhnix/akslab/internal/store"
	"github.com/yuhnix/akslab/internal/validation"
)

// Errors that callers map to exit codes.
var (
	ErrPreflight      = errors.New("preflight failed")
	ErrActiveSession  = errors.New("another session is still active")
	ErrExpired        = errors.New("the session has expired")
	ErrNotReady       = errors.New("the session is not ready")
	ErrCleanupPending = errors.New("cleanup is not complete")
)

// Cloud is the Azure access the engine uses; *azure.Client implements it.
type Cloud interface {
	fault.Azure
	validation.AzureReader

	Whoami(ctx context.Context) (azure.Principal, error)
	GetSubscription(ctx context.Context) (azure.Subscription, error)
	ProviderState(ctx context.Context, namespace string) (string, error)
	MissingActions(ctx context.Context, actions []string) ([]string, error)
	VMSku(ctx context.Context, location, name string) (*azure.SkuInfo, error)
	ComputeQuota(ctx context.Context, location, family string) (familyQuota, total azure.Quota, err error)
	KubernetesVersion(ctx context.Context, location string, previousMinor bool) (string, error)
	DefenderForContainers(ctx context.Context) (bool, error)

	GetResourceGroup(ctx context.Context, name string) (*azure.ResourceGroup, error)
	CreateResourceGroup(ctx context.Context, name, location string, tags map[string]string) error
	DeleteResourceGroup(ctx context.Context, name string) error
	ListSessionResources(ctx context.Context, sessionID string) ([]azure.GenericResource, error)
	CancelDeployments(ctx context.Context, group string) error
	AssignRole(ctx context.Context, scope, roleID, principalID, principalType, name, description string) error

	GetCluster(ctx context.Context, id string) (*azure.Cluster, error)
	UserKubeconfig(ctx context.Context, clusterID string) ([]byte, error)
	KubernetesToken(ctx context.Context) (string, error)

	PublishRunbook(ctx context.Context, accountID, location, runtimeEnv, schedule string, content []byte, params map[string]string) error
	RunRunbook(ctx context.Context, accountID, jobName string, params map[string]string) (string, error)
	RemoveSubscriptionRole(ctx context.Context, roleID, principalID string) error
	RemoveBudget(ctx context.Context, name string) error
	PurgeVault(ctx context.Context, location, name, groupID string) error
}

// Engine wires the components together.
type Engine struct {
	Config       config.Config
	Catalog      *catalog.Catalog
	Assets       fs.FS
	Store        *store.Store
	Cloud        Cloud
	Registry     registry.Registry // nil until bootstrap completed
	Provisioners map[string]providers.Provisioner
	Prices       pricing.Source
	Report       func(message string)

	// Seams for tests.
	Now          func() time.Time
	Poll         time.Duration
	ConnectKube  func(ep kubernetes.Endpoint, token kubernetes.TokenFunc) (k8s.Interface, error)
	OpenRegistry func(b config.Bootstrap) (registry.Registry, error)
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e *Engine) poll() time.Duration {
	if e.Poll > 0 {
		return e.Poll
	}
	return 15 * time.Second
}

func (e *Engine) say(format string, args ...any) {
	if e.Report != nil {
		e.Report(fmt.Sprintf(format, args...))
	}
}

// step records progress for the user and in the session's operation log.
func (e *Engine) step(s *session.Session, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	e.say("%s", msg)
	if err := e.Store.Log(s, msg); err != nil {
		slog.Warn("operation log", "error", err)
	}
}

// move transitions and persists a session.
func (e *Engine) move(s *session.Session, to session.State, reason string) error {
	if err := s.Transition(to, reason); err != nil {
		return err
	}
	return e.Store.Save(s)
}

// RunbookFile is the embedded janitor runbook.
const RunbookFile = "janitor/runbook/" + azure.RunbookName + ".ps1"

// Runbook returns the embedded janitor and its content version.
func Runbook(assets fs.FS) (content []byte, version string, err error) {
	content, err = fs.ReadFile(assets, RunbookFile)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(content)
	return content, hex.EncodeToString(sum[:6]), nil
}

// updateRegistry applies a change to a registry record, retrying when the janitor
// updated it at the same time.
func (e *Engine) updateRegistry(ctx context.Context, sessionID string, change func(*registry.Record)) error {
	if e.Registry == nil {
		return errors.New("the session registry is not configured, run `akslab bootstrap`")
	}
	var err error
	for range 5 {
		var rec *registry.Record
		if rec, err = e.Registry.Get(ctx, sessionID); err != nil {
			return err
		}
		change(rec)
		if err = e.Registry.Update(ctx, rec); !errors.Is(err, registry.ErrChanged) {
			return err
		}
	}
	return err
}
