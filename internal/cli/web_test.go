package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/yuhnix/akslab/internal/config"
)

// The page must notice an expiry service that a command installed or removed.
func TestWebReadsTheCurrentServiceConfiguration(t *testing.T) {
	h := newHarness(t)
	var out bytes.Buffer
	a := newApp(strings.NewReader(""), &out, &out)
	a.configPath = h.config
	l := &lab{app: a}
	if s, err := l.Service(); err != nil || s.Installed || s.ResourceGroup != "rg-akslab-control" {
		t.Fatalf("%+v %v", s, err)
	}
	h.cfg.Bootstrap = config.Bootstrap{Backend: "bicep", Location: "westeurope", TableEndpoint: "https://x.table.core.windows.net", JanitorPrincipalID: tenant}
	if err := config.Save(h.config, h.cfg); err != nil {
		t.Fatal(err)
	}
	if s, err := l.Service(); err != nil || !s.Installed || s.Backend != "bicep" {
		t.Fatalf("%+v %v", s, err)
	}
}
