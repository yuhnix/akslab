package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/data/aztables"
)

// Entity layout shared with janitor/runbook/Invoke-AksLabJanitor.ps1. All values
// are strings, with RFC 3339 UTC times, so both sides parse them identically.
const (
	partitionSession = "session"
	partitionJanitor = "janitor"
	rowHeartbeat     = "heartbeat"
)

type entity struct {
	PartitionKey          string `json:"PartitionKey"`
	RowKey                string `json:"RowKey"`
	SubscriptionID        string `json:"SubscriptionId"`
	TenantID              string `json:"TenantId"`
	ResourceGroupName     string `json:"ResourceGroupName"`
	NodeResourceGroupName string `json:"NodeResourceGroupName"`
	Nonce                 string `json:"Nonce"`
	ScenarioID            string `json:"ScenarioId"`
	Backend               string `json:"Backend"`
	Location              string `json:"Location"`
	Phase                 string `json:"Phase"`
	CreatedAt             string `json:"CreatedAt"`
	ExpiresAt             string `json:"ExpiresAt"`
	ClusterID             string `json:"ClusterId"`
	LastError             string `json:"LastError"`
	UpdatedAt             string `json:"UpdatedAt"`
	ETag                  string `json:"odata.etag,omitempty"`
}

type heartbeatEntity struct {
	LastSweepAt    string `json:"LastSweepAt"`
	LastDryRunAt   string `json:"LastDryRunAt"`
	RunbookVersion string `json:"RunbookVersion"`
	SessionsSeen   int    `json:"SessionsSeen"`
	Failures       int    `json:"Failures"`
}

// Table is the Azure Table Storage registry.
type Table struct{ client *aztables.Client }

// NewTable connects to an existing table with Entra authentication only.
func NewTable(endpoint, table string, cred azcore.TokenCredential, opts *aztables.ClientOptions) (*Table, error) {
	if !strings.HasPrefix(endpoint, "https://") {
		return nil, errors.New("registry endpoint must use https")
	}
	c, err := aztables.NewClient(strings.TrimRight(endpoint, "/")+"/"+table, cred, opts)
	if err != nil {
		return nil, err
	}
	return &Table{client: c}, nil
}

func toEntity(r *Record) entity {
	return entity{
		PartitionKey: partitionSession, RowKey: r.SessionID,
		SubscriptionID: r.SubscriptionID, TenantID: r.TenantID,
		ResourceGroupName: r.ResourceGroupName, NodeResourceGroupName: r.NodeResourceGroupName, Nonce: r.Nonce,
		ScenarioID: r.ScenarioID, Backend: r.Backend, Location: r.Location, Phase: string(r.Phase),
		CreatedAt: r.CreatedAt.UTC().Format(time.RFC3339), ExpiresAt: r.ExpiresAt.UTC().Format(time.RFC3339),
		ClusterID: r.ClusterID, LastError: r.LastError, UpdatedAt: time.Now().UTC().Format(time.RFC3339),
	}
}

func fromEntity(raw []byte) (*Record, error) {
	var e entity
	if err := json.Unmarshal(raw, &e); err != nil {
		return nil, fmt.Errorf("registry record: %w", err)
	}
	r := &Record{ScenarioID: e.ScenarioID, Backend: e.Backend, Location: e.Location, Phase: Phase(e.Phase), ClusterID: e.ClusterID, LastError: e.LastError, ETag: e.ETag}
	r.SessionID, r.SubscriptionID, r.TenantID, r.Nonce = e.RowKey, e.SubscriptionID, e.TenantID, e.Nonce
	r.ResourceGroupName, r.NodeResourceGroupName = e.ResourceGroupName, e.NodeResourceGroupName
	var err1, err2 error
	r.CreatedAt, err1 = time.Parse(time.RFC3339, e.CreatedAt)
	r.ExpiresAt, err2 = time.Parse(time.RFC3339, e.ExpiresAt)
	r.UpdatedAt, _ = time.Parse(time.RFC3339, e.UpdatedAt)
	if err := errors.Join(err1, err2); err != nil {
		return nil, fmt.Errorf("registry record %s: %w", e.RowKey, err)
	}
	return r, nil
}

func translate(err error) error {
	var re *azcore.ResponseError
	if !errors.As(err, &re) {
		return err
	}
	switch re.StatusCode {
	case http.StatusNotFound:
		return fmt.Errorf("%w (%s)", ErrNotFound, re.ErrorCode)
	case http.StatusConflict, http.StatusPreconditionFailed:
		return ErrChanged
	case http.StatusForbidden, http.StatusUnauthorized:
		return fmt.Errorf("no access to the session registry (%s): your identity needs Storage Table Data Contributor on it; new role assignments can take minutes to apply", re.ErrorCode)
	}
	return fmt.Errorf("session registry: HTTP %d %s", re.StatusCode, re.ErrorCode)
}

// Insert implements Registry. It fails if the session already exists.
func (t *Table) Insert(ctx context.Context, r *Record) error {
	raw, err := json.Marshal(toEntity(r))
	if err != nil {
		return err
	}
	resp, err := t.client.AddEntity(ctx, raw, nil)
	if err != nil {
		return translate(err)
	}
	r.ETag = string(resp.ETag)
	return nil
}

// Get implements Registry.
func (t *Table) Get(ctx context.Context, id string) (*Record, error) {
	resp, err := t.client.GetEntity(ctx, partitionSession, id, nil)
	if err != nil {
		return nil, translate(err)
	}
	r, err := fromEntity(resp.Value)
	if err != nil {
		return nil, err
	}
	r.ETag = string(resp.ETag)
	return r, nil
}

// Update implements Registry with optimistic concurrency.
func (t *Table) Update(ctx context.Context, r *Record) error {
	raw, err := json.Marshal(toEntity(r))
	if err != nil {
		return err
	}
	etag := azcore.ETag(r.ETag)
	resp, err := t.client.UpdateEntity(ctx, raw, &aztables.UpdateEntityOptions{IfMatch: &etag, UpdateMode: aztables.UpdateModeReplace})
	if err != nil {
		return translate(err)
	}
	r.ETag = string(resp.ETag)
	return nil
}

// ListOpen implements Registry.
func (t *Table) ListOpen(ctx context.Context) ([]*Record, error) {
	filter := fmt.Sprintf("PartitionKey eq '%s' and Phase ne '%s'", partitionSession, Destroyed)
	format := aztables.MetadataFormatFull
	pager := t.client.NewListEntitiesPager(&aztables.ListEntitiesOptions{Filter: &filter, Format: &format})
	var out []*Record
	for pager.More() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return nil, translate(err)
		}
		for _, raw := range page.Entities {
			r, err := fromEntity(raw)
			if err != nil {
				return nil, err
			}
			out = append(out, r)
		}
	}
	return out, nil
}

// Heartbeat implements Registry.
func (t *Table) Heartbeat(ctx context.Context) (*Heartbeat, error) {
	resp, err := t.client.GetEntity(ctx, partitionJanitor, rowHeartbeat, nil)
	if err != nil {
		return nil, translate(err)
	}
	var e heartbeatEntity
	if err := json.Unmarshal(resp.Value, &e); err != nil {
		return nil, fmt.Errorf("janitor heartbeat: %w", err)
	}
	h := &Heartbeat{RunbookVersion: e.RunbookVersion, SessionsSeen: e.SessionsSeen, Failures: e.Failures}
	h.LastSweepAt, _ = time.Parse(time.RFC3339, e.LastSweepAt)
	h.LastDryRunAt, _ = time.Parse(time.RFC3339, e.LastDryRunAt)
	return h, nil
}
