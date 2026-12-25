package session

import (
	"errors"
	"testing"
	"time"
)

func TestTransitions(t *testing.T) {
	path := []State{Provisioning, SettingUp, Ready, Checking, Ready, Checking, Completed, Checking, Completed, Destroying, CleanupPending, Destroying, Destroyed}
	s := &Session{State: Planned}
	for _, to := range path {
		if err := s.Transition(to, ""); err != nil {
			t.Fatal(err)
		}
	}
	if !s.Terminal() {
		t.Fatal("not terminal")
	}
	for _, to := range []State{Provisioning, Ready, Destroying} {
		if err := s.Transition(to, ""); !errors.Is(err, ErrTransition) {
			t.Errorf("DESTROYED to %s allowed", to)
		}
	}
}

func TestEveryLiveStateCanBeDestroyed(t *testing.T) {
	for state := range transitions {
		s := &Session{State: state}
		if err := s.Transition(Destroying, ""); err != nil {
			t.Errorf("%s: %v", state, err)
		}
	}
}

func TestReadyRequiresSetup(t *testing.T) {
	for _, from := range []State{Planned, Provisioning, Failed} {
		s := &Session{State: from}
		if s.Transition(Ready, "") == nil {
			t.Errorf("%s to READY allowed", from)
		}
	}
}

func TestExpiry(t *testing.T) {
	now := time.Now()
	s := &Session{State: Ready, ExpiresAt: now}
	if !s.Expired(now) || s.Expired(now.Add(-time.Second)) {
		t.Fatal("expiry boundary")
	}
}
