package azure

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/yuhnix/akslab/internal/safety"
)

const apiAutomation = "2024-10-23"

// RunbookName is the janitor runbook.
const RunbookName = "Invoke-AksLabJanitor"

// PublishRunbook uploads and publishes the janitor runbook and links it to its
// schedule with the given parameters. Repeating it replaces the previous version.
func (c *Client) PublishRunbook(ctx context.Context, accountID, location, runtimeEnv, schedule string, content []byte, params map[string]string) error {
	book := accountID + "/runbooks/" + RunbookName
	if err := c.Do(ctx, http.MethodPut, book, apiAutomation, nil, map[string]any{
		"location": location,
		"properties": map[string]any{
			"runbookType": "PowerShell", "runtimeEnvironment": runtimeEnv, "draft": map[string]any{},
			"logVerbose": false, "logProgress": false, "description": "Deletes expired AKSLab sessions recorded in the session registry",
		},
	}, nil); err != nil {
		return fmt.Errorf("create runbook: %w", err)
	}
	if err := c.LRO(ctx, http.MethodPut, book+"/draft/content", apiAutomation, rawBody{content, "text/powershell"}, nil); err != nil {
		return fmt.Errorf("upload runbook: %w", err)
	}
	if err := c.LRO(ctx, http.MethodPost, book+"/publish", apiAutomation, nil, nil); err != nil {
		return fmt.Errorf("publish runbook: %w", err)
	}

	// Job schedules are immutable: replace ours when it already exists.
	link := accountID + "/jobSchedules/" + safety.DeterministicGUID(accountID, RunbookName, schedule)
	if err := c.Do(ctx, http.MethodDelete, link, apiAutomation, nil, nil, nil); err != nil && !IsStatus(err, http.StatusNotFound) {
		return fmt.Errorf("replace runbook schedule: %w", err)
	}
	if err := c.Do(ctx, http.MethodPut, link, apiAutomation, nil, map[string]any{"properties": map[string]any{
		"runbook": map[string]any{"name": RunbookName}, "schedule": map[string]any{"name": schedule}, "parameters": params,
	}}, nil); err != nil {
		return fmt.Errorf("schedule runbook: %w", err)
	}
	return nil
}

// RunRunbook starts a job and waits for it to finish. It returns the job's output.
func (c *Client) RunRunbook(ctx context.Context, accountID, jobName string, params map[string]string) (string, error) {
	job := accountID + "/jobs/" + jobName
	if err := c.Do(ctx, http.MethodPut, job, apiAutomation, nil, map[string]any{"properties": map[string]any{
		"runbook": map[string]any{"name": RunbookName}, "parameters": params,
	}}, nil); err != nil {
		return "", fmt.Errorf("start runbook: %w", err)
	}
	for {
		var j struct {
			Properties struct {
				Status    string `json:"status"`
				Exception string `json:"exception"`
			} `json:"properties"`
		}
		if err := c.Do(ctx, http.MethodGet, job, apiAutomation, nil, nil, &j); err != nil {
			return "", err
		}
		switch strings.ToLower(j.Properties.Status) {
		case "completed":
			return c.jobOutput(ctx, job), nil
		case "failed", "stopped", "suspended", "blocked", "disconnected":
			return "", fmt.Errorf("runbook job %s: %s", j.Properties.Status, safety.Redact(j.Properties.Exception))
		}
		if err := Wait(ctx, min(c.pollFreq, 10*time.Second)); err != nil {
			return "", err
		}
	}
}

func (c *Client) jobOutput(ctx context.Context, job string) string {
	resp, err := c.request(ctx, http.MethodGet, job+"/output", apiAutomation, nil, nil)
	if err != nil || resp.StatusCode != http.StatusOK {
		return ""
	}
	raw, err := readAll(resp)
	if err != nil {
		return ""
	}
	return safety.Redact(raw)
}
