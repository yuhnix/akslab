// Package safety holds the guardrails shared by every component: identifiers,
// ownership proof, session policy and redaction.
package safety

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

// Tags placed on every session resource group and propagated to its resources.
const (
	TagManaged         = "akslab-managed"
	TagSession         = "akslab-session"
	TagNonce           = "akslab-nonce"
	TagScenario        = "akslab-scenario"
	TagScenarioVersion = "akslab-scenario-version"
	TagBackend         = "akslab-backend"
	TagExpiresAt       = "akslab-expires-at"
)

// ControlResourceGroup holds the expiry service and is never a lab target.
const ControlResourceGroup = "rg-akslab-control"

const idAlphabet = "abcdefghijkmnpqrstuvwxyz23456789"

var (
	sessionIDPattern = regexp.MustCompile(`^[a-z0-9]{10}$`)
	guidPattern      = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)
	akslabNamespace  = uuid.MustParse("5b0f3c52-6a1d-4e0e-9a55-6f0a4a8c7d10")
)

// NewSessionID returns a random identifier that is valid in every Azure name
// derived from it.
func NewSessionID() string {
	b := make([]byte, 10)
	_, _ = rand.Read(b) // never fails, see crypto/rand
	for i := range b {
		b[i] = idAlphabet[int(b[i])%len(idAlphabet)]
	}
	return string(b)
}

// NewNonce returns the ownership secret shared by the registry record and the
// resource group. It proves association, it does not grant access.
func NewNonce() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ValidSessionID reports whether id has the exact generated shape.
func ValidSessionID(id string) bool { return sessionIDPattern.MatchString(id) }

// ValidGUID reports whether s is a GUID.
func ValidGUID(s string) bool { return guidPattern.MatchString(s) }

// ResourceGroupName is the only resource group a session may own directly.
func ResourceGroupName(sessionID string) string { return "rg-akslab-" + sessionID }

// NodeResourceGroupName is the AKS-managed group belonging to a session.
func NodeResourceGroupName(sessionID string) string { return ResourceGroupName(sessionID) + "-nodes" }

// NamePrefix is the sanitized prefix for globally unique resource names.
func NamePrefix(sessionID string) string { return "akslab" + sessionID }

// VaultName is the globally unique name of a session's key vault.
func VaultName(sessionID string) string { return "kv-" + NamePrefix(sessionID) }

// DeterministicGUID derives a stable GUID, so retried role assignments do not
// create duplicates.
func DeterministicGUID(parts ...string) string {
	return uuid.NewSHA1(akslabNamespace, []byte(strings.ToLower(strings.Join(parts, "|")))).String()
}

// ResourceGroupID builds the ARM ID of a resource group.
func ResourceGroupID(subscriptionID, name string) string {
	return fmt.Sprintf("/subscriptions/%s/resourceGroups/%s", subscriptionID, name)
}

// InScope reports whether an ARM ID is the scope itself or below it. ARM IDs are
// case-insensitive; the separator check prevents matching "rg-a" with "rg-ab".
func InScope(id, scope string) bool {
	id, scope = strings.ToLower(strings.TrimRight(id, "/")), strings.ToLower(strings.TrimRight(scope, "/"))
	return scope != "" && (id == scope || strings.HasPrefix(id, scope+"/"))
}
