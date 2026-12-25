package azure

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
)

// Registry is the inspected state of a container registry.
type Registry struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Properties struct {
		LoginServer        string `json:"loginServer"`
		AdminUserEnabled   bool   `json:"adminUserEnabled"`
		AnonymousPull      bool   `json:"anonymousPullEnabled"`
		RoleAssignmentMode string `json:"roleAssignmentMode"`
		ProvisioningState  string `json:"provisioningState"`
	} `json:"properties"`
}

// ClassicRBAC reports whether the registry uses registry-level role assignments.
func (r *Registry) ClassicRBAC() bool {
	return r.Properties.RoleAssignmentMode == "" || strings.EqualFold(r.Properties.RoleAssignmentMode, "LegacyRegistryPermissions")
}

// GetRegistry reads a container registry.
func (c *Client) GetRegistry(ctx context.Context, id string) (*Registry, error) {
	var r Registry
	if err := c.Do(ctx, http.MethodGet, id, apiACR, nil, nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// ListRegistryTokens returns the names of non-Entra repository tokens.
func (c *Client) ListRegistryTokens(ctx context.Context, id string) ([]string, error) {
	items, err := list[GenericResource](ctx, c, id+"/tokens", apiACR, nil)
	names := make([]string, len(items))
	for i, t := range items {
		names[i] = t.Name
	}
	return names, err
}

// ImportImage copies a digest-pinned public image into the registry server-side.
func (c *Client) ImportImage(ctx context.Context, registryID, source, repository, tag string) error {
	host, image, ok := strings.Cut(source, "/")
	if !ok || !strings.Contains(image, "@sha256:") {
		return fmt.Errorf("image source %q is not pinned by digest", source)
	}
	body := map[string]any{
		"source":     map[string]any{"registryUri": host, "sourceImage": image},
		"targetTags": []string{repository + ":" + tag},
		"mode":       "Force",
	}
	return c.LRO(ctx, http.MethodPost, registryID+"/importImage", apiACR, body, nil)
}

// VerifyImage confirms that a manifest digest exists in the registry, using the
// operator's own identity. The kubelet identity is never involved.
func (c *Client) VerifyImage(ctx context.Context, loginServer, repository, digest string) error {
	if !strings.HasSuffix(loginServer, ".azurecr.io") {
		return fmt.Errorf("unexpected registry host %q", loginServer)
	}
	tok, err := c.cred.GetToken(ctx, policy.TokenRequestOptions{Scopes: []string{acrScope}})
	if err != nil {
		return err
	}
	var refresh struct {
		Token string `json:"refresh_token"`
	}
	form := url.Values{"grant_type": {"access_token"}, "service": {loginServer}, "tenant": {c.TenantID}, "access_token": {tok.Token}}
	if err := c.postForm(ctx, "https://"+loginServer+"/oauth2/exchange", form, &refresh); err != nil {
		return err
	}
	var access struct {
		Token string `json:"access_token"`
	}
	form = url.Values{"grant_type": {"refresh_token"}, "service": {loginServer}, "scope": {"repository:" + repository + ":pull"}, "refresh_token": {refresh.Token}}
	if err := c.postForm(ctx, "https://"+loginServer+"/oauth2/token", form, &access); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, "https://"+loginServer+"/v2/"+repository+"/manifests/"+digest, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+access.Token)
	req.Header.Set("Accept", "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return &Error{Status: resp.StatusCode, Code: "ManifestCheck", Message: repository + "@" + digest + " cannot be read from the registry"}
	}
	return nil
}

func (c *Client) postForm(ctx context.Context, u string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return &Error{Status: resp.StatusCode, Code: "RegistryAuth", Message: "the registry refused the operator's sign-in"}
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return errors.New("registry sign-in answer was truncated")
	}
	return json.Unmarshal(raw, out)
}
