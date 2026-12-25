// Package azure is a small, typed client for the Azure Resource Manager calls
// AKSLab needs. It uses the Azure SDK pipeline for authentication, retries and
// long-running operations, and refuses to write outside the enrolled subscription.
package azure

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/arm"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/cloud"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/runtime"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"

	"github.com/yuhnix/akslab/internal/safety"
	"github.com/yuhnix/akslab/internal/version"
)

// Token scopes.
const (
	armScope = "https://management.azure.com/.default"
	acrScope = "https://containerregistry.azure.net/.default"
	// aksServerScope is the well-known Entra application of AKS API servers.
	aksServerScope = AKSServerAppID + "/.default"
	AKSServerAppID = "6dae42f8-4368-4678-94ff-3960e28e3630"
)

// ErrNotFound means the resource does not exist.
var ErrNotFound = errors.New("not found")

// Client talks to ARM for exactly one tenant and subscription.
type Client struct {
	SubscriptionID string
	TenantID       string

	cred     azcore.TokenCredential
	endpoint string
	pipeline runtime.Pipeline
	http     *http.Client
	pollFreq time.Duration
}

// Options overrides endpoints for tests.
type Options struct {
	Endpoint      string
	Transport     *http.Client
	PollFrequency time.Duration
	RetryDelay    time.Duration
}

// CLICredential authenticates with the Azure CLI account that owns the enrolled
// subscription, regardless of the CLI's current default. The CLI does not accept a
// tenant as well; Whoami verifies the tenant of the resulting token.
func CLICredential(subscriptionID string) (azcore.TokenCredential, error) {
	return azidentity.NewAzureCLICredential(&azidentity.AzureCLICredentialOptions{Subscription: subscriptionID})
}

// New creates a client.
func New(cred azcore.TokenCredential, subscriptionID, tenantID string, opts Options) (*Client, error) {
	if !safety.ValidGUID(subscriptionID) || !safety.ValidGUID(tenantID) {
		return nil, errors.New("subscription and tenant must be explicit GUIDs")
	}
	co := &arm.ClientOptions{DisableRPRegistration: true}
	co.Telemetry.ApplicationID = "akslab"
	if opts.RetryDelay > 0 {
		co.Retry = policy.RetryOptions{RetryDelay: opts.RetryDelay, MaxRetryDelay: opts.RetryDelay}
	}
	c := &Client{SubscriptionID: subscriptionID, TenantID: tenantID, cred: cred, endpoint: "https://management.azure.com", http: &http.Client{Timeout: 30 * time.Second}, pollFreq: 10 * time.Second}
	if opts.Transport != nil {
		co.Transport, c.http = opts.Transport, opts.Transport
	}
	if opts.PollFrequency > 0 {
		c.pollFreq = opts.PollFrequency
	}
	if opts.Endpoint != "" {
		c.endpoint = opts.Endpoint
		co.Cloud = cloud.Configuration{ActiveDirectoryAuthorityHost: "https://login.microsoftonline.com/", Services: map[cloud.ServiceName]cloud.ServiceConfiguration{
			cloud.ResourceManager: {Endpoint: opts.Endpoint, Audience: "https://management.azure.com"}}}
	}
	ac, err := arm.NewClient("akslab", "v"+strings.TrimSuffix(version.Version, "-dev"), cred, co)
	if err != nil {
		return nil, err
	}
	c.pipeline = ac.Pipeline()
	return c, nil
}

// SubscriptionScope is the ARM ID of the enrolled subscription.
func (c *Client) SubscriptionScope() string { return "/subscriptions/" + c.SubscriptionID }

// request sends one ARM call. path is an ARM ID, possibly with a query.
func (c *Client) request(ctx context.Context, method, path, apiVersion string, query url.Values, body any) (*http.Response, error) {
	if !safety.InScope(strings.SplitN(path, "?", 2)[0], c.SubscriptionScope()) {
		return nil, fmt.Errorf("refusing %s outside the enrolled subscription: %s", method, path)
	}
	req, err := runtime.NewRequest(ctx, method, c.endpoint+path)
	if err != nil {
		return nil, err
	}
	q := req.Raw().URL.Query()
	q.Set("api-version", apiVersion)
	for k, v := range query {
		q[k] = v
	}
	req.Raw().URL.RawQuery = q.Encode()
	req.Raw().Header.Set("Accept", "application/json, */*;q=0.5")
	switch b := body.(type) {
	case nil:
	case rawBody:
		if err := req.SetBody(streaming(b.data), b.contentType); err != nil {
			return nil, err
		}
	default:
		if err := runtime.MarshalAsJSON(req, b); err != nil {
			return nil, err
		}
	}
	return c.pipeline.Do(req)
}

type rawBody struct {
	data        []byte
	contentType string
}

type readSeekNopCloser struct{ *bytes.Reader }

func (readSeekNopCloser) Close() error { return nil }

func streaming(b []byte) readSeekNopCloser { return readSeekNopCloser{bytes.NewReader(b)} }

// Do performs a synchronous call and decodes the JSON answer into out.
func (c *Client) Do(ctx context.Context, method, path, apiVersion string, query url.Values, body, out any) error {
	resp, err := c.request(ctx, method, path, apiVersion, query, body)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return armError(resp)
	}
	raw, err := runtime.Payload(resp)
	if err != nil || out == nil || len(raw) == 0 {
		return err
	}
	return json.Unmarshal(raw, out)
}

// LRO performs a long-running operation and waits for its final result.
func (c *Client) LRO(ctx context.Context, method, path, apiVersion string, body, out any) error {
	resp, err := c.request(ctx, method, path, apiVersion, nil, body)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return armError(resp)
	}
	poller, err := runtime.NewPoller[json.RawMessage](resp, c.pipeline, &runtime.NewPollerOptions[json.RawMessage]{FinalStateVia: finalState(method)})
	if err != nil {
		return err
	}
	raw, err := poller.PollUntilDone(ctx, &runtime.PollUntilDoneOptions{Frequency: c.pollFreq})
	if err != nil {
		var re *azcore.ResponseError
		if errors.As(err, &re) {
			return armError(re.RawResponse)
		}
		return err
	}
	if out == nil || len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func finalState(method string) runtime.FinalStateVia {
	if method == http.MethodPost {
		return runtime.FinalStateViaLocation
	}
	return runtime.FinalStateViaAzureAsyncOp
}

// list follows nextLink and collects every item.
func list[T any](ctx context.Context, c *Client, path, apiVersion string, query url.Values) ([]T, error) {
	var out []T
	for range 100 {
		var page struct {
			Value    []T    `json:"value"`
			NextLink string `json:"nextLink"`
		}
		if err := c.Do(ctx, http.MethodGet, path, apiVersion, query, nil, &page); err != nil {
			return nil, err
		}
		out = append(out, page.Value...)
		if page.NextLink == "" {
			return out, nil
		}
		next, err := url.Parse(page.NextLink)
		if err != nil {
			return nil, err
		}
		path, query = next.Path, next.Query() // same host only
	}
	return nil, errors.New("too many result pages")
}

// Error is an ARM failure with its service error code.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string {
	return fmt.Sprintf("azure: HTTP %d %s: %s", e.Status, e.Code, e.Message)
}

// Is maps 404 to ErrNotFound.
func (e *Error) Is(target error) bool {
	return target == ErrNotFound && e.Status == http.StatusNotFound
}

type errorBody struct {
	Code    string      `json:"code"`
	Message string      `json:"message"`
	Details []errorBody `json:"details"`
}

func (b errorBody) String() string {
	parts := []string{b.Message}
	for _, d := range b.Details {
		parts = append(parts, d.Code+": "+d.String())
	}
	return strings.Join(parts, "; ")
}

func armError(resp *http.Response) error {
	raw, _ := runtime.Payload(resp)
	var body struct {
		Error errorBody `json:"error"`
		errorBody
	}
	_ = json.Unmarshal(raw, &body)
	if body.Error.Code == "" {
		body.Error = body.errorBody
	}
	return &Error{Status: resp.StatusCode, Code: body.Error.Code, Message: safety.Redact(body.Error.String())}
}

// IsStatus reports whether err is an ARM error with one of the given statuses.
func IsStatus(err error, statuses ...int) bool {
	var e *Error
	if !errors.As(err, &e) {
		return false
	}
	for _, s := range statuses {
		if e.Status == s {
			return true
		}
	}
	return false
}

// Principal is the signed-in operator.
type Principal struct {
	ObjectID string
	Type     string // User or ServicePrincipal
	TenantID string
	Name     string
}

// Whoami reads the operator's identity from their own ARM token. The token is
// decoded, not verified: ARM verifies it on every call.
func (c *Client) Whoami(ctx context.Context) (Principal, error) {
	tok, err := c.cred.GetToken(ctx, policy.TokenRequestOptions{Scopes: []string{armScope}})
	if err != nil {
		return Principal{}, fmt.Errorf("not signed in to tenant %s, run `az login --tenant %s`: %w", c.TenantID, c.TenantID, err)
	}
	parts := strings.Split(tok.Token, ".")
	if len(parts) != 3 {
		return Principal{}, errors.New("unexpected access token format")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Principal{}, errors.New("unexpected access token format")
	}
	var claims struct {
		OID   string `json:"oid"`
		TID   string `json:"tid"`
		IDTyp string `json:"idtyp"`
		Name  string `json:"unique_name"`
	}
	if err := json.Unmarshal(raw, &claims); err != nil {
		return Principal{}, errors.New("unexpected access token format")
	}
	if !strings.EqualFold(claims.TID, c.TenantID) {
		return Principal{}, fmt.Errorf("signed in to tenant %s, but AKSLab is enrolled in %s", claims.TID, c.TenantID)
	}
	p := Principal{ObjectID: claims.OID, Type: "User", TenantID: claims.TID, Name: claims.Name}
	if claims.IDTyp == "app" {
		p.Type = "ServicePrincipal"
	}
	return p, nil
}

// KubernetesToken returns a token for AKS API servers.
func (c *Client) KubernetesToken(ctx context.Context) (string, error) {
	tok, err := c.cred.GetToken(ctx, policy.TokenRequestOptions{Scopes: []string{aksServerScope}})
	return tok.Token, err
}

func readAll(resp *http.Response) (string, error) {
	raw, err := runtime.Payload(resp)
	return string(raw), err
}
