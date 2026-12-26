package pricing

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	akslab "github.com/yuhnix/akslab"
	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/config"
	"github.com/yuhnix/akslab/internal/safety"
)

// fixture answers from recorded West Europe retail rows (2026-12-25).
type fixture struct {
	t    *testing.T
	rows []Price
}

func newFixture(t *testing.T) *fixture {
	raw, err := os.ReadFile("../../test/fixtures/retail-westeurope.json")
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t}
	if err := json.Unmarshal(raw, &f.rows); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) Prices(_ context.Context, _, filter string) ([]Price, time.Time, error) {
	var out []Price
	for _, p := range f.rows {
		fields := map[string]string{"priceType": p.Type, "armRegionName": p.ArmRegionName, "serviceName": p.ServiceName, "productName": p.ProductName, "skuName": p.SkuName, "armSkuName": p.ArmSkuName, "meterName": p.MeterName}
		match := true
		for part := range strings.SplitSeq(filter, "' and ") {
			k, v, ok := strings.Cut(part, " eq ")
			if !ok {
				f.t.Fatalf("filter %q", filter)
			}
			match = match && fields[k] == strings.Trim(v, "'")
		}
		if match {
			out = append(out, p)
		}
	}
	return out, time.Now(), nil
}

func request(t *testing.T) Request {
	p, err := LoadProfile(akslab.Assets, "aks-acr-basic")
	if err != nil {
		t.Fatal(err)
	}
	return Request{Profile: p, Region: "westeurope", Duration: 2 * time.Hour, Currency: "EUR", TaxRate: 0.21, Values: map[string]string{
		"nodeVmSize": "Standard_D4as_v5", "nodeCount": "2", "internetEgressGiB": "1", "registryStorageGiB": "1", "loadBalancerDataGiB": "1"}}
}

func TestBasicProfile(t *testing.T) {
	est, err := Calculate(context.Background(), newFixture(t), request(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(est.Unpriced) != 0 || len(est.Lines) != 8 {
		t.Fatalf("%d lines, unpriced %v", len(est.Lines), est.Unpriced)
	}
	// 3 h (2 h + 1 h margin): nodes 2*3*0.1896, disks 2*3/730*10.234, LB 3*0.0228+0.0046,
	// IP 3*0.0046, registry 2*0.1519, storage 3/730*0.0912, egress 0.0793.
	want := 1.1376 + 0.084115 + 0.0730 + 0.0138 + 0.3038 + 0.000375 + 0.0793
	if math.Abs(est.Subtotal-want) > 0.001 {
		t.Errorf("subtotal %.4f, want %.4f", est.Subtotal, want)
	}
	if math.Abs(est.Total-want*1.21) > 0.002 {
		t.Errorf("total %.4f", est.Total)
	}
}

func TestExpiryServiceProfile(t *testing.T) {
	p, err := LoadProfile(akslab.Assets, "expiry-service")
	if err != nil {
		t.Fatal(err)
	}
	est, err := Calculate(context.Background(), newFixture(t), Request{Profile: p, Region: "westeurope", Duration: HoursPerMonth * time.Hour, Currency: "EUR"})
	if err != nil || math.Abs(est.Subtotal-730*0.0018) > 1e-6 {
		t.Fatalf("%+v %v", est, err)
	}
}

func TestMandatoryMetersFailClosed(t *testing.T) {
	f := newFixture(t)
	for name, change := range map[string]func([]Price) []Price{
		"missing": func(in []Price) []Price { return filterOut(in, "Standard IPv4 Static Public IP") },
		"ambiguous": func(in []Price) []Price {
			extra := in[0]
			for _, p := range in {
				if p.MeterName == "Basic Registry Unit" {
					extra = p
				}
			}
			extra.MeterID = "another"
			return append(append([]Price{}, in...), extra)
		},
		"zero": func(in []Price) []Price {
			out := append([]Price{}, in...)
			for i := range out {
				if out[i].MeterName == "P6 LRS Disk" {
					out[i].RetailPrice = 0
				}
			}
			return out
		},
	} {
		if _, err := Calculate(context.Background(), &fixture{t: t, rows: change(f.rows)}, request(t)); !errors.Is(err, ErrUnpriced) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestOptionalMetersAreReported(t *testing.T) {
	f := newFixture(t)
	est, err := Calculate(context.Background(), &fixture{t: t, rows: filterOut(f.rows, "Data Stored")}, request(t))
	if err != nil || len(est.Unpriced) != 1 {
		t.Fatalf("%+v %v", est, err)
	}
}

func filterOut(in []Price, meter string) (out []Price) {
	for _, p := range in {
		if p.MeterName != meter {
			out = append(out, p)
		}
	}
	return out
}

func TestRetailPaginationRetryAndCache(t *testing.T) {
	calls := 0
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch {
		case calls == 1:
			w.WriteHeader(http.StatusTooManyRequests)
		case r.URL.Query().Get("$skip") == "":
			_ = json.NewEncoder(w).Encode(map[string]any{"Items": []Price{{MeterID: "a"}}, "NextPageLink": srv.URL + "/?$skip=1"})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"Items": []Price{{MeterID: "b"}}})
		}
	}))
	defer srv.Close()
	r := &Retail{Endpoint: srv.URL, CacheDir: t.TempDir(), HTTP: srv.Client(), Backoff: time.Millisecond}
	for range 2 {
		rows, _, err := r.Prices(context.Background(), "EUR", "x eq 'y'")
		if err != nil || len(rows) != 2 {
			t.Fatalf("%v %v", rows, err)
		}
	}
	if calls != 3 {
		t.Fatalf("%d calls, want 3 (retry, two pages, then cache)", calls)
	}
}

// Every scenario must be priced in full for both supported VM series, and the
// firewall profiles must need explicit permission.
func TestEveryScenarioIsPriced(t *testing.T) {
	cat, err := catalog.Load(akslab.Assets)
	if err != nil {
		t.Fatal(err)
	}
	for _, sc := range cat.List() {
		p, err := LoadProfile(akslab.Assets, sc.Spec.Pricing.Profile)
		if err != nil {
			t.Fatal(err)
		}
		if p.Expensive != (sc.Spec.Limits.CostClass == "enterprise") {
			t.Errorf("%s: cost class %s, expensive %v", sc.Metadata.ID, sc.Spec.Limits.CostClass, p.Expensive)
		}
		pre := sc.Spec.Prerequisites
		for _, size := range pre.ApprovedNodeSkus {
			values := map[string]string{"nodeVmSize": size, "nodeCount": strconv.Itoa(pre.MinimumSystemNodes), "smallVmSize": safety.SmallSize(size), "smallNodeCount": strconv.Itoa(pre.AdditionalNodes)}
			for k, v := range sc.Spec.Pricing.Assumptions {
				values[k] = strconv.FormatFloat(v, 'f', -1, 64)
			}
			ttl := time.Duration(sc.Spec.Limits.DefaultTTLMinutes) * time.Minute
			est, err := Calculate(context.Background(), newFixture(t), Request{Profile: p, Region: "westeurope", Duration: ttl, Currency: "EUR", TaxRate: 0.21, Values: values})
			if err != nil || len(est.Unpriced) != 0 {
				t.Errorf("%s with %s: %v, unpriced %+v", sc.Metadata.ID, size, err, est)
				continue
			}
			t.Logf("%s %s: %.2f EUR for %s, %d lines", sc.Metadata.ID, size, est.Total, ttl, len(est.Lines))
			if limit := config.Default("", "", "").Safety.MaxEstimatedSessionCost; est.Total > limit && p.ID != "aks-observability" { // a Grafana user costs a whole month
				t.Errorf("%s: %.2f EUR exceeds the default session limit of %.2f", sc.Metadata.ID, est.Total, limit)
			}
		}
	}
}
