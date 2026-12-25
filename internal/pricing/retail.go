package pricing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// RetailEndpoint is the public, unauthenticated price list.
const RetailEndpoint = "https://prices.azure.com/api/retail/prices"

const (
	cacheTTL = 12 * time.Hour
	maxPages = 20
)

// Retail queries the Azure Retail Prices API through a short-lived file cache.
type Retail struct {
	Endpoint string
	CacheDir string
	HTTP     *http.Client
	Backoff  time.Duration
}

// NewRetail returns a client for the public API.
func NewRetail(cacheDir string) *Retail {
	return &Retail{Endpoint: RetailEndpoint, CacheDir: cacheDir, HTTP: &http.Client{Timeout: 30 * time.Second}, Backoff: time.Second}
}

type cached struct {
	FetchedAt time.Time `json:"fetchedAt"`
	Query     string    `json:"query"`
	Rows      []Price   `json:"rows"`
}

// Prices implements Source.
func (r *Retail) Prices(ctx context.Context, currency, filter string) ([]Price, time.Time, error) {
	query := url.Values{"currencyCode": {"'" + currency + "'"}, "$filter": {filter}}.Encode()
	sum := sha256.Sum256([]byte(query))
	file := filepath.Join(r.CacheDir, "prices-"+hex.EncodeToString(sum[:8])+".json")
	var c cached
	if raw, err := os.ReadFile(file); err == nil && json.Unmarshal(raw, &c) == nil && c.Query == query {
		if age := time.Since(c.FetchedAt); age >= 0 && age < cacheTTL {
			return c.Rows, c.FetchedAt, nil
		}
	}

	c = cached{FetchedAt: time.Now().UTC(), Query: query}
	next := r.Endpoint + "?" + query
	for page := 0; next != ""; page++ {
		if page == maxPages {
			return nil, time.Time{}, fmt.Errorf("retail price query returned more than %d pages", maxPages)
		}
		if !strings.HasPrefix(next, r.Endpoint) {
			return nil, time.Time{}, fmt.Errorf("retail price API returned an unexpected next page")
		}
		var body struct {
			Items        []Price `json:"Items"`
			NextPageLink string  `json:"NextPageLink"`
		}
		if err := r.get(ctx, next, &body); err != nil {
			return nil, time.Time{}, err
		}
		c.Rows = append(c.Rows, body.Items...)
		next = body.NextPageLink
	}
	// An empty answer may be a temporary API problem; never cache it.
	if len(c.Rows) > 0 {
		if raw, err := json.Marshal(c); err == nil && os.MkdirAll(r.CacheDir, 0o700) == nil {
			_ = os.WriteFile(file, raw, 0o600)
		}
	}
	return c.Rows, c.FetchedAt, nil
}

func (r *Retail) get(ctx context.Context, u string, out any) error {
	var last error
	for attempt := range 4 {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(r.Backoff << (attempt - 1)):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return err
		}
		resp, err := r.HTTP.Do(req)
		if err != nil {
			last = err
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		_ = resp.Body.Close()
		switch {
		case err != nil:
			last = err
		case resp.StatusCode == http.StatusOK:
			return json.Unmarshal(raw, out)
		case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
			last = fmt.Errorf("retail price API: HTTP %d", resp.StatusCode)
		default:
			return fmt.Errorf("retail price API: HTTP %d", resp.StatusCode)
		}
	}
	return last
}
