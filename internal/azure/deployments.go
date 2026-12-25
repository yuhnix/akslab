package azure

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// Change is one predicted effect of an ARM deployment.
type Change struct {
	ResourceID string `json:"resourceId"`
	Type       string `json:"changeType"`
	Reason     string `json:"unsupportedReason"`
}

func (c *Client) deploymentPath(group, name string) string {
	return c.groupPath(group) + "/providers/Microsoft.Resources/deployments/" + name
}

func deploymentBody(template json.RawMessage, params map[string]any, extra map[string]any) map[string]any {
	wrapped := make(map[string]any, len(params))
	for k, v := range params {
		wrapped[k] = map[string]any{"value": v}
	}
	props := map[string]any{"mode": "Incremental", "template": template, "parameters": wrapped}
	for k, v := range extra {
		props[k] = v
	}
	return map[string]any{"properties": props}
}

// WhatIf previews a resource group deployment.
func (c *Client) WhatIf(ctx context.Context, group, name string, template json.RawMessage, params map[string]any) ([]Change, error) {
	var res struct {
		Status     string    `json:"status"`
		Error      errorBody `json:"error"`
		Properties struct {
			Changes []Change `json:"changes"`
		} `json:"properties"`
	}
	body := deploymentBody(template, params, map[string]any{"whatIfSettings": map[string]any{"resultFormat": "ResourceIdOnly"}})
	if err := c.LRO(ctx, http.MethodPost, c.deploymentPath(group, name)+"/whatIf", apiDeployment, body, &res); err != nil {
		return nil, err
	}
	if res.Error.Code != "" || res.Status != "Succeeded" {
		return nil, fmt.Errorf("deployment preview failed: %s %s", res.Error.Code, res.Error)
	}
	return res.Properties.Changes, nil
}

// Deploy runs a resource group deployment and returns its raw outputs.
func (c *Client) Deploy(ctx context.Context, group, name string, template json.RawMessage, params map[string]any) (map[string]json.RawMessage, error) {
	type output struct {
		Value json.RawMessage `json:"value"`
	}
	var res struct {
		Properties struct {
			ProvisioningState string            `json:"provisioningState"`
			Outputs           map[string]output `json:"outputs"`
		} `json:"properties"`
	}
	if err := c.LRO(ctx, http.MethodPut, c.deploymentPath(group, name), apiDeployment, deploymentBody(template, params, nil), nil); err != nil {
		return nil, err
	}
	if err := c.Do(ctx, http.MethodGet, c.deploymentPath(group, name), apiDeployment, nil, nil, &res); err != nil {
		return nil, err
	}
	if res.Properties.ProvisioningState != "Succeeded" {
		return nil, errors.New("deployment ended in state " + res.Properties.ProvisioningState)
	}
	out := make(map[string]json.RawMessage, len(res.Properties.Outputs))
	for k, v := range res.Properties.Outputs {
		out[k] = v.Value
	}
	return out, nil
}
