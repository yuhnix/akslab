// Package store persists session metadata, operation logs and backend state in
// the per-user data directory with owner-only permissions.
package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"github.com/gofrs/flock"

	"github.com/yuhnix/akslab/internal/safety"
	"github.com/yuhnix/akslab/internal/session"
)

// Errors returned by the store.
var (
	ErrNotFound = errors.New("session not found")
	ErrLocked   = errors.New("another akslab command is changing sessions; wait for it to finish")
)

// Store is a directory of sessions.
type Store struct{ root string }

// Event is one line of a session's operation log.
type Event struct {
	Time    time.Time     `json:"time"`
	State   session.State `json:"state"`
	Message string        `json:"message"`
}

// DefaultRoot returns the OS-appropriate data directory.
func DefaultRoot() (string, error) {
	if dir := os.Getenv("AKSLAB_DATA_DIR"); dir != "" {
		return filepath.Abs(dir)
	}
	if runtime.GOOS == "windows" {
		dir, err := os.UserCacheDir()
		return filepath.Join(dir, "akslab"), err
	}
	if dir := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(dir) {
		return filepath.Join(dir, "akslab"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support", "akslab"), nil
	}
	return filepath.Join(home, ".local", "share", "akslab"), nil
}

// Open prepares the data directory.
func Open(root string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(root, "sessions"), 0o700); err != nil {
		return nil, err
	}
	return &Store{root: root}, nil
}

// Lock takes the exclusive, cross-process mutation lock.
func (s *Store) Lock() (unlock func(), err error) {
	l := flock.New(filepath.Join(s.root, "akslab.lock"), flock.SetPermissions(0o600))
	ok, err := l.TryLock()
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrLocked
	}
	return func() { _ = l.Unlock() }, nil
}

// Dir returns (and creates) a session's private directory.
func (s *Store) Dir(id string) (string, error) {
	if !safety.ValidSessionID(id) {
		return "", fmt.Errorf("%w: invalid ID %q", ErrNotFound, id)
	}
	dir := filepath.Join(s.root, "sessions", id)
	return dir, os.MkdirAll(dir, 0o700)
}

// KubeconfigPath is the session-local kubeconfig location.
func (s *Store) KubeconfigPath(id string) string {
	return filepath.Join(s.root, "sessions", id, "kubeconfig")
}

// ControlDir holds bootstrap state. CacheDir holds disposable data.
func (s *Store) ControlDir() string { return filepath.Join(s.root, "control") }

// CacheDir holds disposable data such as retail prices.
func (s *Store) CacheDir() string { return filepath.Join(s.root, "cache") }

// Save writes the session atomically.
func (s *Store) Save(sess *session.Session) error {
	dir, err := s.Dir(sess.ID)
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(sess, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(filepath.Join(dir, "session.json"), raw)
}

// Get loads one session.
func (s *Store) Get(id string) (*session.Session, error) {
	if !safety.ValidSessionID(id) {
		return nil, fmt.Errorf("%w: %q", ErrNotFound, id)
	}
	raw, err := os.ReadFile(filepath.Join(s.root, "sessions", id, "session.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	if err != nil {
		return nil, err
	}
	var sess session.Session
	if err := json.Unmarshal(raw, &sess); err != nil {
		return nil, fmt.Errorf("session %s is damaged, use `akslab cleanup`: %w", id, err)
	}
	return &sess, nil
}

// List returns all sessions, newest first.
func (s *Store) List() ([]*session.Session, error) {
	entries, err := os.ReadDir(filepath.Join(s.root, "sessions"))
	if err != nil {
		return nil, err
	}
	var out []*session.Session
	for _, e := range entries {
		sess, err := s.Get(e.Name())
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, sess)
	}
	slices.SortFunc(out, func(a, b *session.Session) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out, nil
}

// Active returns the session that still needs attention, if any.
func (s *Store) Active() (*session.Session, error) {
	all, err := s.List()
	if err != nil {
		return nil, err
	}
	for _, sess := range all {
		if !sess.Terminal() {
			return sess, nil
		}
	}
	return nil, fmt.Errorf("%w: no active session", ErrNotFound)
}

// MonthEstimate sums the estimates of sessions created in the same month.
func (s *Store) MonthEstimate(now time.Time) (float64, error) {
	all, err := s.List()
	if err != nil {
		return 0, err
	}
	var sum float64
	for _, sess := range all {
		if y, m, _ := sess.CreatedAt.UTC().Date(); y == now.UTC().Year() && m == now.UTC().Month() {
			sum += sess.EstimatedCostEUR
		}
	}
	return sum, nil
}

// Log appends a redacted event to the session's operation log.
func (s *Store) Log(sess *session.Session, message string) error {
	dir, err := s.Dir(sess.ID)
	if err != nil {
		return err
	}
	line, err := json.Marshal(Event{Time: time.Now().UTC(), State: sess.State, Message: safety.Redact(message)})
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, "operations.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(append(line, '\n'))
	return errors.Join(werr, f.Close())
}

// Events reads a session's operation log. An unfinished last line is skipped.
func (s *Store) Events(id string) ([]Event, error) {
	if !safety.ValidSessionID(id) {
		return nil, fmt.Errorf("%w: %q", ErrNotFound, id)
	}
	raw, err := os.ReadFile(filepath.Join(s.root, "sessions", id, "operations.jsonl"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var out []Event
	for line := range bytes.Lines(raw) {
		var e Event
		if json.Unmarshal(line, &e) == nil {
			out = append(out, e)
		}
	}
	return out, nil
}

// WriteFileAtomic replaces a file without ever exposing a partial version.
func WriteFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*") // created with 0600
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, werr := tmp.Write(data)
	if err := errors.Join(werr, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
