package safety

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// ErrPolicy marks a request that local safety settings forbid.
var ErrPolicy = errors.New("blocked by safety policy")

// Absolute ceilings that configuration cannot raise.
const (
	MinTTL         = 30 * time.Minute
	AbsoluteMaxTTL = 8 * time.Hour
)

// Policy is the user's safety configuration.
type Policy struct {
	AllowedRegions         []string
	AllowedVMSkus          []string
	MaxTTL                 time.Duration
	MaxSessionCostEUR      float64
	AllowExpensiveProfiles bool
}

// LaunchRequest is what a new session would deploy.
type LaunchRequest struct {
	Region         string
	VMSku          string
	ScenarioSkus   []string
	TTL            time.Duration
	ScenarioMaxTTL time.Duration
	Expensive      bool
}

// ErrExpensive refuses a scenario only because of its price class.
var ErrExpensive = fmt.Errorf("%w: this scenario uses an expensive profile; set safety.allowExpensiveProfiles to true in the configuration to allow it", ErrPolicy)

// Check validates a launch before any Azure write.
func (p Policy) Check(r LaunchRequest) error {
	var errs []error
	if !containsFold(p.AllowedRegions, r.Region) {
		errs = append(errs, fmt.Errorf("%w: region %q is not in allowedRegions", ErrPolicy, r.Region))
	}
	if !SizeApproved(p.AllowedVMSkus, r.VMSku) {
		errs = append(errs, fmt.Errorf("%w: VM size %q is not in allowedVmSkus", ErrPolicy, r.VMSku))
	}
	if !containsFold(r.ScenarioSkus, r.VMSku) {
		errs = append(errs, fmt.Errorf("%w: VM size %q is not approved for this scenario", ErrPolicy, r.VMSku))
	}
	limit := min(p.MaxTTL, r.ScenarioMaxTTL, AbsoluteMaxTTL)
	if r.TTL < MinTTL || r.TTL > limit {
		errs = append(errs, fmt.Errorf("%w: lifetime %s must be between %s and %s", ErrPolicy, r.TTL, MinTTL, limit))
	}
	if len(errs) == 0 && r.Expensive && !p.AllowExpensiveProfiles {
		return ErrExpensive // the only objection, so an estimate may still be shown
	}
	return errors.Join(errs...)
}

func containsFold(list []string, v string) bool {
	return slices.ContainsFunc(list, func(s string) bool { return strings.EqualFold(s, v) })
}
