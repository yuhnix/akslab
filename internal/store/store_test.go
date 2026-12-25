package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yuhnix/akslab/internal/session"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSaveGetActive(t *testing.T) {
	s := open(t)
	if _, err := s.Active(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v", err)
	}
	now := time.Now()
	old := &session.Session{ID: "aaaaaaaaaa", State: session.Destroyed, CreatedAt: now.Add(-time.Hour), EstimatedCostEUR: 1}
	live := &session.Session{ID: "bbbbbbbbbb", State: session.Ready, CreatedAt: now, EstimatedCostEUR: 2}
	for _, sess := range []*session.Session{old, live} {
		if err := s.Save(sess); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Active()
	if err != nil || got.ID != live.ID {
		t.Fatalf("%v %v", got, err)
	}
	info, _ := os.Stat(filepath.Join(s.root, "sessions", live.ID, "session.json"))
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", info.Mode())
	}
}

func TestLockIsExclusive(t *testing.T) {
	s := open(t)
	unlock, err := s.Lock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Lock(); !errors.Is(err, ErrLocked) {
		t.Fatalf("got %v", err)
	}
	unlock()
	unlock, err = s.Lock()
	if err != nil {
		t.Fatal(err)
	}
	unlock()
}

func TestPathTraversalIsRejected(t *testing.T) {
	s := open(t)
	if _, err := s.Get("../../etc"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v", err)
	}
	if _, err := s.Dir("../escape"); err == nil {
		t.Fatal("traversal accepted")
	}
}

func TestLogIsRedacted(t *testing.T) {
	s := open(t)
	sess := &session.Session{ID: "aaaaaaaaaa", State: session.Failed}
	if err := s.Log(sess, "failed: password=supersecretvalue"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(s.root, "sessions", sess.ID, "operations.jsonl"))
	if strings.Contains(string(raw), "supersecretvalue") {
		t.Fatal("secret in operation log")
	}
}

func TestEvents(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &session.Session{ID: "abcdefgh23", State: session.Ready}
	if events, err := st.Events(s.ID); err != nil || len(events) != 0 {
		t.Fatalf("%v %v", events, err)
	}
	for _, msg := range []string{"one", "two"} {
		if err := st.Log(s, msg); err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.OpenFile(filepath.Join(st.root, "sessions", s.ID, "operations.jsonl"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"time":`)
	_ = f.Close()
	if events, err := st.Events(s.ID); err != nil || len(events) != 2 || events[1].Message != "two" {
		t.Errorf("%+v %v", events, err)
	}
	if _, err := st.Events("../x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("got %v", err)
	}
}
