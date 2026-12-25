package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func valid() Config {
	return Default("00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000002", "westeurope")
}

func TestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.yaml")
	if _, err := Load(path); !errors.Is(err, ErrNotInitialized) {
		t.Fatalf("got %v", err)
	}
	if err := Save(path, valid()); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || got.Safety.SubscriptionID != valid().Safety.SubscriptionID {
		t.Fatalf("%+v %v", got, err)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", info.Mode())
	}
}

func TestUnknownKeysAreRejected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := Save(path, valid()); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	_ = os.WriteFile(path, []byte(strings.Replace(string(raw), "maxTtlMinutes", "maxTTLMinutes", 1)), 0o600)
	if _, err := Load(path); err == nil {
		t.Fatal("a mistyped safety key was accepted")
	}
}

func TestSafeguardsCannotBeDisabled(t *testing.T) {
	for name, mutate := range map[string]func(*Config){
		"janitor off":       func(c *Config) { c.Safety.RequireCloudJanitor = false },
		"parallel sessions": func(c *Config) { c.Safety.MaxActiveSessions = 5 },
		"endless ttl":       func(c *Config) { c.Safety.MaxTTLMinutes = 10000 },
		"open api":          func(c *Config) { c.Safety.AuthorizedIPRanges = []string{"0.0.0.0/0"} },
		"stale heartbeat":   func(c *Config) { c.Safety.JanitorMaxHeartbeatHours = 48 },
		"bad subscription":  func(c *Config) { c.Safety.SubscriptionID = "prod" },
	} {
		c := valid()
		mutate(&c)
		if c.Validate() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
