//go:build unix

package execx

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRunCapturesAndRedacts(t *testing.T) {
	out, err := OS{}.Run(context.Background(), Cmd{Name: "sh", Args: []string{"-c", "echo ok"}})
	if err != nil || string(out) != "ok\n" {
		t.Fatalf("%q %v", out, err)
	}
	_, err = OS{}.Run(context.Background(), Cmd{Name: "sh", Args: []string{"-c", "echo password=supersecretvalue >&2; exit 3"}})
	var exit *ExitError
	if !errors.As(err, &exit) || exit.Code != 3 {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(err.Error(), "supersecretvalue") {
		t.Fatalf("secret leaked: %v", err)
	}
}

func TestRunInterruptsOnTimeout(t *testing.T) {
	start := time.Now()
	_, err := OS{}.Run(context.Background(), Cmd{Name: "sleep", Args: []string{"30"}, Timeout: 100 * time.Millisecond})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("process was not interrupted")
	}
}

func TestEnvironmentDropsRedirects(t *testing.T) {
	env := environment([]string{"PATH=/bin", "ARM_SUBSCRIPTION_ID=prod", "TF_VAR_location=x", "TF_CLI_ARGS=-destroy", "HOME=/root"}, map[string]string{"HOME": "/h", "TF_INPUT": "0"})
	slices.Sort(env)
	if got := strings.Join(env, " "); got != "HOME=/h PATH=/bin TF_INPUT=0" {
		t.Fatal(got)
	}
}
