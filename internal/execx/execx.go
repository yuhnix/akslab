// Package execx runs external tools with explicit argument vectors, a filtered
// environment, bounded run time and redacted diagnostics. It never uses a shell.
package execx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/yuhnix/akslab/internal/safety"
)

// Cmd describes one invocation.
type Cmd struct {
	Name    string
	Args    []string
	Dir     string
	Env     map[string]string // added to the filtered parent environment
	Timeout time.Duration
}

// Runner executes commands. Tests replace it.
type Runner interface {
	Run(ctx context.Context, c Cmd) (stdout []byte, err error)
}

// ExitError reports a tool that ran and failed.
type ExitError struct {
	Tool   string
	Code   int
	Stderr string
}

func (e *ExitError) Error() string {
	return fmt.Sprintf("%s exited with code %d: %s", e.Tool, e.Code, e.Stderr)
}

// OS runs real processes.
type OS struct{}

// gracePeriod is how long a tool may clean up after an interrupt. Terraform needs
// it to write its state.
const gracePeriod = 60 * time.Second

// Run implements Runner.
func (OS) Run(ctx context.Context, c Cmd) ([]byte, error) {
	if c.Timeout <= 0 {
		c.Timeout = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, c.Name, c.Args...)
	cmd.Dir = c.Dir
	cmd.Env = environment(os.Environ(), c.Env)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	isolate(cmd)
	cmd.WaitDelay = gracePeriod

	err := cmd.Run()
	if err == nil {
		return stdout.Bytes(), nil
	}
	if ctx.Err() != nil {
		return nil, fmt.Errorf("%s stopped: %w", c.Name, ctx.Err())
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return stdout.Bytes(), &ExitError{Tool: c.Name, Code: exit.ExitCode(), Stderr: tail(safety.Redact(stderr.String()), 4000)}
	}
	return nil, fmt.Errorf("run %s: %w", c.Name, err)
}

// environment drops variables that could silently redirect Terraform or the Azure
// provider to another subscription, identity or configuration.
func environment(parent []string, extra map[string]string) []string {
	out := make([]string, 0, len(parent)+len(extra))
	for _, kv := range parent {
		key, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(key, "TF_") && key != "TF_PLUGIN_CACHE_DIR" || strings.HasPrefix(key, "ARM_") {
			continue
		}
		if _, override := extra[key]; override {
			continue
		}
		out = append(out, kv)
	}
	for k, v := range extra {
		out = append(out, k+"="+v)
	}
	return out
}

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return "..." + s[len(s)-n:]
	}
	return s
}
