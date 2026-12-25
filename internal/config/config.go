// Package config reads and writes the user's AKSLab configuration.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/yuhnix/akslab/internal/safety"
)

// ErrNotInitialized means `akslab init` has not been run.
var ErrNotInitialized = errors.New("AKSLab is not initialized: run `akslab init --subscription <id>`")

// Config is the complete configuration file.
type Config struct {
	SchemaVersion int       `yaml:"schemaVersion"`
	Location      string    `yaml:"location"`
	Safety        Safety    `yaml:"safety"`
	Pricing       Pricing   `yaml:"pricing"`
	Bootstrap     Bootstrap `yaml:"bootstrap,omitempty"`
}

// Safety binds AKSLab to one enrolled subscription and limits what it may start.
type Safety struct {
	SubscriptionID           string   `yaml:"subscriptionId"`
	TenantID                 string   `yaml:"tenantId"`
	AllowedRegions           []string `yaml:"allowedRegions"`
	AllowedVMSkus            []string `yaml:"allowedVmSkus"`
	AuthorizedIPRanges       []string `yaml:"authorizedIpRanges"`
	MaxActiveSessions        int      `yaml:"maxActiveSessions"`
	DefaultTTLMinutes        int      `yaml:"defaultTtlMinutes"`
	MaxTTLMinutes            int      `yaml:"maxTtlMinutes"`
	PlannedMonthlyBudgetEUR  float64  `yaml:"plannedMonthlyBudgetEur"`
	MaxEstimatedSessionCost  float64  `yaml:"maxEstimatedSessionCostEur"`
	RequireCloudJanitor      bool     `yaml:"requireCloudJanitor"`
	AllowExpensiveProfiles   bool     `yaml:"allowExpensiveProfiles"`
	JanitorMaxHeartbeatHours float64  `yaml:"janitorMaxHeartbeatHours"`
}

// Pricing controls how estimates are presented.
type Pricing struct {
	Currency        string  `yaml:"currency"`
	TaxRateEstimate float64 `yaml:"taxRateEstimate"`
}

// Bootstrap records the installed expiry service. It is written by AKSLab.
type Bootstrap struct {
	Backend             string    `yaml:"backend,omitempty"`
	Location            string    `yaml:"location,omitempty"`
	ResourceGroup       string    `yaml:"resourceGroup,omitempty"`
	AutomationAccountID string    `yaml:"automationAccountId,omitempty"`
	JanitorPrincipalID  string    `yaml:"janitorPrincipalId,omitempty"`
	StorageAccountID    string    `yaml:"storageAccountId,omitempty"`
	TableEndpoint       string    `yaml:"tableEndpoint,omitempty"`
	TableName           string    `yaml:"tableName,omitempty"`
	InstalledAt         time.Time `yaml:"installedAt,omitempty"`
}

// Installed reports whether bootstrap completed.
func (b Bootstrap) Installed() bool { return b.TableEndpoint != "" && b.JanitorPrincipalID != "" }

// Default returns the conservative settings proposed for a new enrolment.
func Default(subscriptionID, tenantID, location string) Config {
	return Config{
		SchemaVersion: 1,
		Location:      location,
		Safety: Safety{
			SubscriptionID: subscriptionID, TenantID: tenantID,
			AllowedRegions: []string{location}, AllowedVMSkus: []string{"Standard_D4as_v5"},
			AuthorizedIPRanges: []string{}, MaxActiveSessions: 1,
			DefaultTTLMinutes: 120, MaxTTLMinutes: 240,
			PlannedMonthlyBudgetEUR: 25, MaxEstimatedSessionCost: 5,
			RequireCloudJanitor: true, JanitorMaxHeartbeatHours: 2.5,
		},
		Pricing: Pricing{Currency: "EUR", TaxRateEstimate: 0.21},
	}
}

var locationPattern = regexp.MustCompile(`^[a-z][a-z0-9]{2,30}$`)

// Validate rejects settings that are malformed or would disable a mandatory
// safeguard.
func (c Config) Validate() error {
	var errs []error
	add := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	s := c.Safety
	if c.SchemaVersion != 1 {
		add("schemaVersion must be 1")
	}
	if !safety.ValidGUID(s.SubscriptionID) {
		add("safety.subscriptionId must be a subscription GUID")
	}
	if !safety.ValidGUID(s.TenantID) {
		add("safety.tenantId must be a tenant GUID")
	}
	if !locationPattern.MatchString(c.Location) {
		add("location %q is not a region name such as westeurope", c.Location)
	}
	if len(s.AllowedRegions) == 0 || len(s.AllowedVMSkus) == 0 {
		add("safety.allowedRegions and safety.allowedVmSkus must not be empty")
	}
	for _, r := range s.AuthorizedIPRanges {
		if p, err := netip.ParsePrefix(r); err != nil || !p.Addr().Is4() || p.Bits() == 0 {
			add("safety.authorizedIpRanges: %q is not an IPv4 CIDR narrower than /0", r)
		}
	}
	if s.MaxActiveSessions != 1 {
		add("safety.maxActiveSessions must be 1 in this release")
	}
	if !s.RequireCloudJanitor {
		add("safety.requireCloudJanitor cannot be disabled")
	}
	if s.JanitorMaxHeartbeatHours < 1 || s.JanitorMaxHeartbeatHours > 6 {
		add("safety.janitorMaxHeartbeatHours must be between 1 and 6")
	}
	if time.Duration(s.MaxTTLMinutes)*time.Minute > safety.AbsoluteMaxTTL || s.DefaultTTLMinutes < int(safety.MinTTL/time.Minute) || s.DefaultTTLMinutes > s.MaxTTLMinutes {
		add("session lifetimes must satisfy %s <= default <= maximum <= %s", safety.MinTTL, safety.AbsoluteMaxTTL)
	}
	if s.MaxEstimatedSessionCost <= 0 || s.PlannedMonthlyBudgetEUR <= 0 {
		add("cost limits must be positive")
	}
	if c.Pricing.Currency != "EUR" {
		add("pricing.currency must be EUR in this release")
	}
	if c.Pricing.TaxRateEstimate < 0 || c.Pricing.TaxRateEstimate > 1 {
		add("pricing.taxRateEstimate must be between 0 and 1")
	}
	return errors.Join(errs...)
}

// Policy converts the settings to the launch policy.
func (c Config) Policy() safety.Policy {
	return safety.Policy{
		AllowedRegions: c.Safety.AllowedRegions, AllowedVMSkus: c.Safety.AllowedVMSkus,
		MaxTTL:            time.Duration(c.Safety.MaxTTLMinutes) * time.Minute,
		MaxSessionCostEUR: c.Safety.MaxEstimatedSessionCost, AllowExpensiveProfiles: c.Safety.AllowExpensiveProfiles,
	}
}

// DefaultPath returns the per-user configuration file location.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "akslab", "config.yaml"), nil
}

// Load reads and validates a configuration file. Unknown keys are errors, so a
// mistyped safety setting never goes unnoticed.
func Load(path string) (Config, error) {
	var c Config
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, ErrNotInitialized
	}
	if err != nil {
		return c, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	if err := c.Validate(); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// Save validates and atomically writes the configuration.
func Save(path string, c Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	raw, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
