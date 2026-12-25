package azure

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

const apiAuthorization = "2022-04-01"

// Built-in role definition IDs.
const (
	RoleContributor = "b24988ac-6180-42a0-ab88-20f7382dd24c"
	RoleAcrPull     = "7f951dda-4ed3-4680-a7ca-43fe172d538d"
)

// Permissions is one permission block of a role.
type Permissions struct {
	Actions        []string `json:"actions"`
	NotActions     []string `json:"notActions"`
	DataActions    []string `json:"dataActions"`
	NotDataActions []string `json:"notDataActions"`
}

// Allows reports whether a control-plane action is granted.
func (p Permissions) Allows(action string) bool {
	match := func(pattern string) bool { return matchAction(pattern, action) }
	return slices.ContainsFunc(p.Actions, match) && !slices.ContainsFunc(p.NotActions, match)
}

// AllowsData reports whether a data-plane action is granted.
func (p Permissions) AllowsData(action string) bool {
	return Permissions{Actions: p.DataActions, NotActions: p.NotDataActions}.Allows(action)
}

// matchAction implements Azure RBAC wildcards: "*" matches any run of characters.
func matchAction(pattern, action string) bool {
	pattern, action = strings.ToLower(pattern), strings.ToLower(action)
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return pattern == action
	}
	if !strings.HasPrefix(action, parts[0]) {
		return false
	}
	rest := action[len(parts[0]):]
	last := parts[len(parts)-1]
	for _, part := range parts[1 : len(parts)-1] {
		i := strings.Index(rest, part)
		if i < 0 {
			return false
		}
		rest = rest[i+len(part):]
	}
	return strings.HasSuffix(rest, last)
}

// Grant is a role assignment with its resolved permissions.
type Grant struct {
	Scope       string
	RoleName    string
	RoleID      string
	PrincipalID string
	Condition   string
	Permissions []Permissions
}

// Allows reports whether the grant includes a control-plane action.
func (g Grant) Allows(action string) bool {
	return slices.ContainsFunc(g.Permissions, func(p Permissions) bool { return p.Allows(action) })
}

// AllowsData reports whether the grant includes a data-plane action.
func (g Grant) AllowsData(action string) bool {
	return slices.ContainsFunc(g.Permissions, func(p Permissions) bool { return p.AllowsData(action) })
}

// HasDataUnder reports whether the grant includes any data action below a prefix.
func (g Grant) HasDataUnder(prefix string) bool {
	prefix = strings.ToLower(prefix)
	return slices.ContainsFunc(g.Permissions, func(p Permissions) bool {
		return slices.ContainsFunc(p.DataActions, func(a string) bool {
			fixed, _, wildcard := strings.Cut(strings.ToLower(a), "*")
			return strings.HasPrefix(fixed, prefix) || wildcard && strings.HasPrefix(prefix, fixed)
		})
	})
}

const actionAcrPull = "Microsoft.ContainerRegistry/registries/pull/read"

// GivesPull reports whether the grant lets its principal pull images.
func (g Grant) GivesPull() bool { return g.Allows(actionAcrPull) }

// PullOnly reports whether the grant gives nothing beyond reading images. It
// accepts AcrPull and equivalent custom roles.
func (g Grant) PullOnly() bool {
	harmless := []string{actionAcrPull, "Microsoft.ContainerRegistry/registries/read", "Microsoft.ContainerRegistry/registries/metadata/read"}
	for _, p := range g.Permissions {
		if len(p.DataActions) > 0 {
			return false
		}
		for _, a := range p.Actions {
			if !slices.ContainsFunc(harmless, func(h string) bool { return strings.EqualFold(h, a) }) {
				return false
			}
		}
	}
	return g.GivesPull()
}

// EffectiveGrants returns role assignments for a principal that apply at a scope,
// including inherited ones and, when Azure can resolve them, group memberships.
// complete is false when group memberships could not be included.
func (c *Client) EffectiveGrants(ctx context.Context, scope, principalID string) (grants []Grant, complete bool, err error) {
	type assignment struct {
		Properties struct {
			Scope            string `json:"scope"`
			RoleDefinitionID string `json:"roleDefinitionId"`
			PrincipalID      string `json:"principalId"`
			Condition        string `json:"condition"`
		} `json:"properties"`
	}
	path := scope + "/providers/Microsoft.Authorization/roleAssignments"
	complete = true
	found, err := list[assignment](ctx, c, path, apiAuthorization, url.Values{"$filter": {"assignedTo('" + principalID + "')"}})
	if IsStatus(err, http.StatusBadRequest, http.StatusForbidden) {
		complete = false
		found, err = list[assignment](ctx, c, path, apiAuthorization, url.Values{"$filter": {"principalId eq '" + principalID + "'"}})
	}
	if err != nil {
		return nil, false, err
	}
	for _, a := range found {
		if !strings.EqualFold(a.Properties.Scope, "/") && !inheritsFrom(scope, a.Properties.Scope) {
			continue // below the scope or unrelated
		}
		var def struct {
			Properties struct {
				RoleName    string        `json:"roleName"`
				Permissions []Permissions `json:"permissions"`
			} `json:"properties"`
		}
		roleID := a.Properties.RoleDefinitionID[strings.LastIndex(a.Properties.RoleDefinitionID, "/")+1:]
		if err := c.Do(ctx, http.MethodGet, c.SubscriptionScope()+"/providers/Microsoft.Authorization/roleDefinitions/"+roleID, apiAuthorization, nil, nil, &def); err != nil {
			return nil, false, fmt.Errorf("read role definition %s: %w", roleID, err)
		}
		grants = append(grants, Grant{Scope: a.Properties.Scope, RoleName: def.Properties.RoleName, RoleID: roleID, PrincipalID: a.Properties.PrincipalID, Condition: a.Properties.Condition, Permissions: def.Properties.Permissions})
	}
	return grants, complete, nil
}

func inheritsFrom(scope, assigned string) bool {
	scope, assigned = strings.ToLower(scope), strings.ToLower(strings.TrimRight(assigned, "/"))
	return scope == assigned || strings.HasPrefix(scope, assigned+"/") || strings.HasPrefix(assigned, "/providers/microsoft.management/managementgroups/")
}

// AssignRole creates a role assignment with a caller-chosen, deterministic name,
// so a retry is a no-op.
func (c *Client) AssignRole(ctx context.Context, scope, roleID, principalID, principalType, name, description string) error {
	body := map[string]any{"properties": map[string]any{
		"roleDefinitionId": c.SubscriptionScope() + "/providers/Microsoft.Authorization/roleDefinitions/" + roleID,
		"principalId":      principalID, "principalType": principalType, "description": description,
	}}
	err := c.Do(ctx, http.MethodPut, scope+"/providers/Microsoft.Authorization/roleAssignments/"+name, apiAuthorization, nil, body, nil)
	if IsStatus(err, http.StatusConflict) {
		return nil // already assigned
	}
	return err
}

// MissingActions returns the actions the operator lacks at subscription scope.
func (c *Client) MissingActions(ctx context.Context, actions []string) ([]string, error) {
	perms, err := list[Permissions](ctx, c, c.SubscriptionScope()+"/providers/Microsoft.Authorization/permissions", apiAuthorization, nil)
	if err != nil {
		return nil, err
	}
	var missing []string
	for _, a := range actions {
		if !slices.ContainsFunc(perms, func(p Permissions) bool { return p.Allows(a) }) {
			missing = append(missing, a)
		}
	}
	return missing, nil
}

// RemoveSubscriptionRole deletes a principal's assignments of one custom role at
// subscription scope and then the role itself.
func (c *Client) RemoveSubscriptionRole(ctx context.Context, roleID, principalID string) error {
	type assignment struct {
		ID         string `json:"id"`
		Properties struct {
			Scope            string `json:"scope"`
			RoleDefinitionID string `json:"roleDefinitionId"`
		} `json:"properties"`
	}
	scope := c.SubscriptionScope()
	found, err := list[assignment](ctx, c, scope+"/providers/Microsoft.Authorization/roleAssignments", apiAuthorization, url.Values{"$filter": {"principalId eq '" + principalID + "'"}})
	if err != nil {
		return err
	}
	for _, a := range found {
		if strings.EqualFold(a.Properties.Scope, scope) && strings.HasSuffix(strings.ToLower(a.Properties.RoleDefinitionID), "/"+strings.ToLower(roleID)) {
			if err := c.DeleteResource(ctx, a.ID, apiAuthorization); err != nil {
				return err
			}
		}
	}
	return c.DeleteResource(ctx, scope+"/providers/Microsoft.Authorization/roleDefinitions/"+roleID, apiAuthorization)
}

// RemoveBudget deletes the AKSLab subscription budget if it exists.
func (c *Client) RemoveBudget(ctx context.Context, name string) error {
	return c.DeleteResource(ctx, c.SubscriptionScope()+"/providers/Microsoft.Consumption/budgets/"+name, "2024-08-01")
}
