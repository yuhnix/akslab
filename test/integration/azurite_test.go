package integration

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/data/aztables"

	"github.com/yuhnix/akslab/internal/registry"
	"github.com/yuhnix/akslab/internal/safety"
)

// storageToken is an unsigned token that Azurite accepts with `--oauth basic`.
func storageToken() string {
	now := time.Now()
	claims := fmt.Sprintf(`{"aud":"https://storage.azure.com","iss":"https://sts.windows.net/%s/","iat":%d,"nbf":%d,"exp":%d}`, tenant, now.Unix()-60, now.Unix()-60, now.Unix()+3600)
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"none","typ":"JWT"}`)) + "." + enc([]byte(claims)) + "." + enc([]byte("x"))
}

type storageCred struct{}

func (storageCred) GetToken(context.Context, policy.TokenRequestOptions) (azcore.AccessToken, error) {
	return azcore.AccessToken{Token: storageToken(), ExpiresOn: time.Now().Add(time.Hour)}, nil
}

// TestRegistryProtocol checks that the Go registry and the PowerShell janitor
// understand each other through a real Table Storage implementation. Run it with
// `make test-azurite`.
func TestRegistryProtocol(t *testing.T) {
	endpoint := os.Getenv("AKSLAB_TEST_AZURITE") // https://127.0.0.1:10002/devstoreaccount1
	if endpoint == "" {
		t.Skip("AKSLAB_TEST_AZURITE is not set")
	}
	ctx := context.Background()
	insecure := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}} // local emulator with a throwaway certificate
	opts := &aztables.ClientOptions{ClientOptions: azcore.ClientOptions{Transport: insecure}}
	table := fmt.Sprintf("akslab%d", time.Now().UnixNano())
	raw, err := aztables.NewClient(endpoint+"/"+table, storageCred{}, opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.CreateTable(ctx, nil); err != nil {
		t.Fatal(err)
	}
	reg, err := registry.NewTable(endpoint, table, storageCred{}, opts)
	if err != nil {
		t.Fatal(err)
	}

	id := safety.NewSessionID()
	rec := &registry.Record{Identity: safety.Identity{SessionID: id, SubscriptionID: sub, TenantID: tenant, Nonce: nonce, ResourceGroupName: safety.ResourceGroupName(id), NodeResourceGroupName: safety.NodeResourceGroupName(id)},
		Phase: registry.Registered, CreatedAt: time.Now().Add(-3 * time.Hour), ExpiresAt: time.Now().Add(-time.Hour)}
	if err := reg.Insert(ctx, rec); err != nil {
		t.Fatal(err)
	}
	if err := reg.Insert(ctx, rec); !errors.Is(err, registry.ErrChanged) {
		t.Fatalf("duplicate insert: %v", err)
	}
	stale := *rec
	rec.Phase = registry.Active
	if err := reg.Update(ctx, rec); err != nil {
		t.Fatal(err)
	}
	if err := reg.Update(ctx, &stale); !errors.Is(err, registry.ErrChanged) {
		t.Fatalf("lost update accepted: %v", err)
	}
	if _, err := reg.Heartbeat(ctx); !errors.Is(err, registry.ErrNotFound) {
		t.Fatalf("heartbeat before the first sweep: %v", err)
	}

	pwsh, err := exec.LookPath("pwsh")
	if err != nil {
		t.Skip("pwsh is not installed")
	}
	deletes := 0
	arm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			_, _ = fmt.Fprintf(w, `{"access_token":%q}`, storageToken())
		case strings.HasSuffix(r.URL.Path, "-nodes") || deletes > 0:
			w.WriteHeader(http.StatusNotFound)
		case strings.HasSuffix(r.URL.Path, "/deployments"):
			_, _ = w.Write([]byte(`{"value":[]}`))
		case r.Method == http.MethodDelete:
			deletes++
			w.WriteHeader(http.StatusAccepted)
		default:
			_, _ = fmt.Fprintf(w, `{"tags":{"akslab-managed":"true","akslab-session":%q,"akslab-nonce":%q},"properties":{"provisioningState":"Succeeded"}}`, id, nonce)
		}
	}))
	defer arm.Close()
	sweep := func() {
		t.Helper()
		script := fmt.Sprintf(`$PSDefaultParameterValues['Invoke-WebRequest:SkipCertificateCheck']=$true; & ../../janitor/runbook/Invoke-AksLabJanitor.ps1 -SubscriptionId %s -TenantId %s -TableEndpoint %s -TableName %s -RunbookVersion v1 -Mode Sweep -ArmEndpoint %s -RetryDelaySeconds 0`, sub, tenant, endpoint, table, arm.URL)
		cmd := exec.Command(pwsh, "-NoProfile", "-NonInteractive", "-Command", script)
		cmd.Env = append(os.Environ(), "IDENTITY_ENDPOINT="+arm.URL+"/token", "IDENTITY_HEADER=x")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}

	sweep()
	got, err := reg.Get(ctx, id)
	if err != nil || deletes != 1 || got.Phase != registry.CleanupPending || got.Nonce != nonce || !got.ExpiresAt.Equal(rec.ExpiresAt.Truncate(time.Second)) {
		t.Fatalf("after the first sweep: %+v %v, %d deletes", got, err, deletes)
	}
	sweep()
	if open, err := reg.ListOpen(ctx); err != nil || len(open) != 0 {
		t.Fatalf("still open after the second sweep: %v %v", open, err)
	}
	beat, err := reg.Heartbeat(ctx)
	if err != nil || beat.RunbookVersion != "v1" || time.Since(beat.LastSweepAt) > time.Minute || beat.Failures != 0 || beat.SessionsSeen != 1 {
		t.Fatalf("%+v %v", beat, err)
	}
}
