package registry

import (
	"context"
	"strconv"
	"sync"
)

// Memory is an in-memory registry for tests.
type Memory struct {
	mu      sync.Mutex
	records map[string]Record
	etag    int
	Beat    *Heartbeat
}

// NewMemory returns an empty registry.
func NewMemory() *Memory { return &Memory{records: map[string]Record{}} }

func (m *Memory) store(r *Record) {
	m.etag++
	r.ETag = strconv.Itoa(m.etag)
	m.records[r.SessionID] = *r
}

// Insert implements Registry.
func (m *Memory) Insert(_ context.Context, r *Record) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.records[r.SessionID]; exists {
		return ErrChanged
	}
	m.store(r)
	return nil
}

// Get implements Registry.
func (m *Memory) Get(_ context.Context, id string) (*Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.records[id]
	if !ok {
		return nil, ErrNotFound
	}
	return &r, nil
}

// Update implements Registry.
func (m *Memory) Update(_ context.Context, r *Record) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cur, ok := m.records[r.SessionID]; !ok || cur.ETag != r.ETag {
		return ErrChanged
	}
	m.store(r)
	return nil
}

// ListOpen implements Registry.
func (m *Memory) ListOpen(context.Context) ([]*Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*Record
	for _, r := range m.records {
		if r.Open() {
			out = append(out, &r)
		}
	}
	return out, nil
}

// Heartbeat implements Registry.
func (m *Memory) Heartbeat(context.Context) (*Heartbeat, error) {
	if m.Beat == nil {
		return nil, ErrNotFound
	}
	return m.Beat, nil
}
