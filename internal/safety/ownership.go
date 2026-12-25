package safety

import (
	"errors"
	"fmt"
	"strings"
)

// ErrOwnership marks a mismatch between the registry and Azure. Callers must not
// delete anything when they see it.
var ErrOwnership = errors.New("ownership conflict")

// Identity is what the registry knows about a session's resource groups.
type Identity struct {
	SessionID             string
	SubscriptionID        string
	TenantID              string
	ResourceGroupName     string
	NodeResourceGroupName string
	Nonce                 string
}

// Validate checks that an identity is internally consistent and can only refer to
// AKSLab session groups. A tampered or corrupted record fails here.
func (i Identity) Validate(subscriptionID, tenantID string) error {
	switch {
	case !ValidSessionID(i.SessionID):
		return fmt.Errorf("%w: invalid session ID %q", ErrOwnership, i.SessionID)
	case i.SubscriptionID == "" || !strings.EqualFold(i.SubscriptionID, subscriptionID):
		return fmt.Errorf("%w: session %s belongs to another subscription", ErrOwnership, i.SessionID)
	case i.TenantID == "" || !strings.EqualFold(i.TenantID, tenantID):
		return fmt.Errorf("%w: session %s belongs to another tenant", ErrOwnership, i.SessionID)
	case i.ResourceGroupName != ResourceGroupName(i.SessionID):
		return fmt.Errorf("%w: unexpected resource group %q for session %s", ErrOwnership, i.ResourceGroupName, i.SessionID)
	case i.NodeResourceGroupName != NodeResourceGroupName(i.SessionID):
		return fmt.Errorf("%w: unexpected node resource group %q for session %s", ErrOwnership, i.NodeResourceGroupName, i.SessionID)
	case len(i.Nonce) != 32:
		return fmt.Errorf("%w: missing nonce for session %s", ErrOwnership, i.SessionID)
	}
	return nil
}

// VerifySessionGroup checks the resource group tags against the registry record.
func (i Identity) VerifySessionGroup(name string, tags map[string]string) error {
	if !strings.EqualFold(name, i.ResourceGroupName) {
		return fmt.Errorf("%w: resource group %q is not %q", ErrOwnership, name, i.ResourceGroupName)
	}
	if tags[TagManaged] != "true" || tags[TagSession] != i.SessionID || i.Nonce == "" || tags[TagNonce] != i.Nonce {
		return fmt.Errorf("%w: tags on %s do not match the session registry", ErrOwnership, name)
	}
	return nil
}

// VerifyNodeGroup checks that the node group is managed by a cluster inside the
// session's own resource group. AKS sets managedBy; users cannot edit it.
func (i Identity) VerifyNodeGroup(name, managedBy string) error {
	if !strings.EqualFold(name, i.NodeResourceGroupName) {
		return fmt.Errorf("%w: node resource group %q is not %q", ErrOwnership, name, i.NodeResourceGroupName)
	}
	clusters := ResourceGroupID(i.SubscriptionID, i.ResourceGroupName) + "/providers/Microsoft.ContainerService/managedClusters"
	if !InScope(managedBy, clusters) {
		return fmt.Errorf("%w: %s is not managed by a cluster of session %s", ErrOwnership, name, i.SessionID)
	}
	return nil
}
