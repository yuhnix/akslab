// Package pricing estimates session cost from the public Azure Retail Prices API.
// It fails closed: a mandatory meter that is missing or ambiguous stops a launch.
package pricing

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/yuhnix/akslab/internal/schema"
)

// ErrUnpriced means a mandatory component could not be priced.
var ErrUnpriced = errors.New("cannot price a mandatory component")

// HoursPerMonth is Azure's convention for converting monthly meters.
const HoursPerMonth = 730

// Profile lists the billable meters of an infrastructure profile.
type Profile struct {
	SchemaVersion int         `yaml:"schemaVersion"`
	Include       []string    `yaml:"include"` // profiles whose components also apply
	ID            string      `yaml:"id"`
	Version       int         `yaml:"version"`
	Expensive     bool        `yaml:"expensive"`
	MarginMinutes int         `yaml:"marginMinutes"`
	Components    []Component `yaml:"components"`
	Excluded      []string    `yaml:"excluded"`
}

// Component is one billable resource.
type Component struct {
	ID        string `yaml:"id"`
	Title     string `yaml:"title"`
	Mandatory bool   `yaml:"mandatory"`
	Meter     Meter  `yaml:"meter"`
	Quantity  struct {
		Per   string `yaml:"per"`
		Count string `yaml:"count"`
	} `yaml:"quantity"`
}

// Meter selects exactly one retail meter.
type Meter struct {
	Region                     string   `yaml:"region"`
	ServiceName                string   `yaml:"serviceName"`
	ProductName                string   `yaml:"productName"`
	SkuName                    string   `yaml:"skuName"`
	ArmSkuName                 string   `yaml:"armSkuName"`
	MeterName                  string   `yaml:"meterName"`
	UnitOfMeasure              string   `yaml:"unitOfMeasure"`
	ExcludeProductNameContains []string `yaml:"excludeProductNameContains"`
	ExcludeSkuNameContains     []string `yaml:"excludeSkuNameContains"`
	Tier                       string   `yaml:"tier"`
}

// LoadProfile reads a bundled pricing profile together with the profiles it
// includes.
func LoadProfile(assets fs.FS, id string) (*Profile, error) {
	p, err := readProfile(assets, id)
	if err != nil {
		return nil, err
	}
	var parts []Component
	var excluded []string
	for _, name := range p.Include {
		part, err := readProfile(assets, name)
		if err != nil {
			return nil, err
		}
		if len(part.Include) > 0 {
			return nil, fmt.Errorf("pricing profile %q: %q has includes of its own", id, name)
		}
		parts = append(parts, part.Components...)
		excluded = append(excluded, part.Excluded...)
		p.Expensive = p.Expensive || part.Expensive
		p.MarginMinutes = max(p.MarginMinutes, part.MarginMinutes)
	}
	p.Components = append(parts, p.Components...)
	p.Excluded = append(p.Excluded, excluded...)
	seen := map[string]bool{}
	for _, c := range p.Components {
		if seen[c.ID] {
			return nil, fmt.Errorf("pricing profile %q has component %q twice", id, c.ID)
		}
		seen[c.ID] = true
	}
	return p, nil
}

func readProfile(assets fs.FS, id string) (*Profile, error) {
	raw, err := fs.ReadFile(assets, path.Join("pricing", "profiles", id+".yaml"))
	if err != nil {
		return nil, fmt.Errorf("pricing profile %q: %w", id, err)
	}
	var p Profile
	if err := schema.DecodeYAML(schema.PricingProfile, raw, &p); err != nil {
		return nil, fmt.Errorf("pricing profile %q: %w", id, err)
	}
	return &p, nil
}

// Request describes what to estimate.
type Request struct {
	Profile  *Profile
	Region   string
	Duration time.Duration // without margin
	Values   map[string]string
	Currency string
	TaxRate  float64
}

// Line is one priced component.
type Line struct {
	ID        string  `json:"id"`
	Title     string  `json:"title"`
	UnitPrice float64 `json:"unitPrice"`
	Unit      string  `json:"unit"`
	Quantity  float64 `json:"quantity"`
	Cost      float64 `json:"cost"`
	Note      string  `json:"note,omitempty"`
}

// Estimate is an itemized retail estimate, not an invoice.
type Estimate struct {
	Profile         string    `json:"profile"`
	ProfileVersion  int       `json:"profileVersion"`
	Region          string    `json:"region"`
	Currency        string    `json:"currency"`
	DurationMinutes int       `json:"durationMinutes"`
	MarginMinutes   int       `json:"marginMinutes"`
	Lines           []Line    `json:"lines"`
	Unpriced        []string  `json:"unpriced,omitempty"`
	Excluded        []string  `json:"excluded"`
	Subtotal        float64   `json:"subtotal"`
	TaxRate         float64   `json:"taxRate"`
	Tax             float64   `json:"tax"`
	Total           float64   `json:"total"`
	PricesFetchedAt time.Time `json:"pricesFetchedAt"`
	Expensive       bool      `json:"expensive"`
}

// Price is one retail price row.
type Price struct {
	CurrencyCode     string  `json:"currencyCode"`
	TierMinimumUnits float64 `json:"tierMinimumUnits"`
	RetailPrice      float64 `json:"retailPrice"`
	ArmRegionName    string  `json:"armRegionName"`
	MeterID          string  `json:"meterId"`
	MeterName        string  `json:"meterName"`
	ProductName      string  `json:"productName"`
	SkuName          string  `json:"skuName"`
	ServiceName      string  `json:"serviceName"`
	UnitOfMeasure    string  `json:"unitOfMeasure"`
	Type             string  `json:"type"`
	ArmSkuName       string  `json:"armSkuName"`
}

// Source returns retail rows matching a filter.
type Source interface {
	Prices(ctx context.Context, currency, filter string) (rows []Price, fetchedAt time.Time, err error)
}

// Calculate prices every component of the profile.
func Calculate(ctx context.Context, src Source, r Request) (*Estimate, error) {
	est := &Estimate{
		Profile: r.Profile.ID, ProfileVersion: r.Profile.Version, Region: r.Region, Currency: r.Currency,
		DurationMinutes: int(r.Duration.Minutes()), MarginMinutes: r.Profile.MarginMinutes,
		Excluded: r.Profile.Excluded, TaxRate: r.TaxRate, Expensive: r.Profile.Expensive,
	}
	hours := (r.Duration + time.Duration(r.Profile.MarginMinutes)*time.Minute).Hours()
	var failures []error
	for _, c := range r.Profile.Components {
		line, fetched, err := priceComponent(ctx, src, r, c, hours)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if c.Mandatory {
				failures = append(failures, fmt.Errorf("%w: %s: %w", ErrUnpriced, c.Title, err))
			} else {
				est.Unpriced = append(est.Unpriced, fmt.Sprintf("%s: %v", c.Title, err))
			}
			continue
		}
		if est.PricesFetchedAt.IsZero() || fetched.Before(est.PricesFetchedAt) {
			est.PricesFetchedAt = fetched
		}
		est.Lines = append(est.Lines, line)
		est.Subtotal += line.Cost
	}
	if len(failures) > 0 {
		return nil, errors.Join(failures...)
	}
	est.Tax = est.Subtotal * r.TaxRate
	est.Total = est.Subtotal + est.Tax
	return est, nil
}

func priceComponent(ctx context.Context, src Source, r Request, c Component, hours float64) (Line, time.Time, error) {
	m := c.Meter
	if m.Region == "session" {
		m.Region = r.Region
	}
	var err error
	if m.ArmSkuName, err = substitute(m.ArmSkuName, r.Values); err != nil {
		return Line{}, time.Time{}, err
	}
	countText, err := substitute(c.Quantity.Count, r.Values)
	if err != nil {
		return Line{}, time.Time{}, err
	}
	count, err := strconv.ParseFloat(countText, 64)
	if err != nil {
		return Line{}, time.Time{}, err
	}
	rows, fetched, err := src.Prices(ctx, r.Currency, m.filter())
	if err != nil {
		return Line{}, time.Time{}, err
	}
	price, err := m.pick(rows, r.Currency)
	if err != nil {
		return Line{}, time.Time{}, err
	}
	quantity, note, err := billedUnits(m.UnitOfMeasure, c.Quantity.Per, count, hours)
	if err != nil {
		return Line{}, time.Time{}, err
	}
	return Line{ID: c.ID, Title: c.Title, UnitPrice: price.RetailPrice, Unit: m.UnitOfMeasure, Quantity: quantity, Cost: price.RetailPrice * quantity, Note: note}, fetched, nil
}

// billedUnits converts usage to the meter's own unit.
func billedUnits(unit, per string, count, hours float64) (float64, string, error) {
	switch {
	case (unit == "1 Hour" || unit == "1/Hour") && per == "hour":
		return count * hours, "", nil
	case unit == "1 Minute" && per == "hour":
		return count * hours, "one minute per hour", nil
	case (unit == "1/Month" || unit == "1 GB/Month") && per == "hour":
		return count * hours / HoursPerMonth, "prorated over 730 hours", nil
	case unit == "1/Day" && per == "startedDay":
		// A session can cross midnight UTC, so count one extra calendar day.
		return count * (math.Floor(hours/24) + 2), "worst case: session crosses midnight UTC", nil
	case unit == "1/Month" && per == "session": // a subscription that is not divided by hours
		return count, "", nil
	case unit == "1 GB" && per == "session":
		return count, "assumed usage", nil
	}
	return 0, "", fmt.Errorf("unsupported combination of unit %q and quantity per %q", unit, per)
}

func (m Meter) filter() string {
	parts := []string{"priceType eq 'Consumption'", "armRegionName eq '" + quote(m.Region) + "'"}
	for _, f := range [][2]string{{"serviceName", m.ServiceName}, {"productName", m.ProductName}, {"skuName", m.SkuName}, {"armSkuName", m.ArmSkuName}, {"meterName", m.MeterName}} {
		if f[1] != "" {
			parts = append(parts, fmt.Sprintf("%s eq '%s'", f[0], quote(f[1])))
		}
	}
	return strings.Join(parts, " and ")
}

func quote(s string) string { return strings.ReplaceAll(s, "'", "''") }

// pick reduces the rows to one price, or explains why it cannot.
func (m Meter) pick(rows []Price, currency string) (Price, error) {
	var best *Price
	meters := map[string]bool{}
	for _, p := range rows {
		if p.Type != "Consumption" || p.CurrencyCode != currency || p.UnitOfMeasure != m.UnitOfMeasure ||
			containsAny(p.ProductName, m.ExcludeProductNameContains) || containsAny(p.SkuName, m.ExcludeSkuNameContains) {
			continue
		}
		if m.Tier == "" && p.TierMinimumUnits != 0 {
			return Price{}, fmt.Errorf("meter %q has price tiers the profile does not handle", p.MeterName)
		}
		meters[p.MeterID] = true
		if best == nil || p.RetailPrice > best.RetailPrice {
			best = &p
		}
	}
	switch {
	case best == nil:
		return Price{}, fmt.Errorf("no retail price found for %s in %s", m.ServiceName, m.Region)
	case len(meters) > 1:
		return Price{}, fmt.Errorf("%d different meters match %s in %s", len(meters), m.ServiceName, m.Region)
	case best.RetailPrice <= 0:
		return Price{}, fmt.Errorf("retail price for %q is zero", best.MeterName)
	}
	return *best, nil
}

func containsAny(s string, parts []string) bool {
	for _, p := range parts {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

func substitute(s string, values map[string]string) (string, error) {
	name, ok := strings.CutPrefix(s, "${")
	if !ok {
		return s, nil
	}
	name = strings.TrimSuffix(name, "}")
	v, ok := values[name]
	if !ok {
		return "", fmt.Errorf("no value for pricing assumption %q", name)
	}
	return v, nil
}
