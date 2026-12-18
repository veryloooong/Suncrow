package sandbox

import (
	"context"
	"net/http"
	"net/url"
)

// SandboxInventory calls GET /v1/sandbox (taskID empty) or
// GET /v1/tasks/{id}/sandbox. Stats are opt-in so list refreshes stay cheap.
func (c *Client) SandboxInventory(ctx context.Context, taskID string, withStats bool) (SandboxInventoryResponse, error) {
	path := "/v1/sandbox"
	if taskID != "" {
		if err := ValidateTaskID(taskID); err != nil {
			return SandboxInventoryResponse{}, err
		}
		path = "/v1/tasks/" + url.PathEscape(taskID) + "/sandbox"
	}
	if withStats {
		path += "?stats=1"
	}
	var out SandboxInventoryResponse
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// RecreateTaskSandbox calls POST /v1/tasks/{id}/sandbox/recreate.
func (c *Client) RecreateTaskSandbox(ctx context.Context, taskID string, clearWorkspace bool) (SandboxTaskRecreateResponse, error) {
	if err := ValidateTaskID(taskID); err != nil {
		return SandboxTaskRecreateResponse{}, err
	}
	var out SandboxTaskRecreateResponse
	err := c.doJSON(ctx, http.MethodPost,
		"/v1/tasks/"+url.PathEscape(taskID)+"/sandbox/recreate",
		map[string]any{"clear_workspace": clearWorkspace}, &out)
	return out, err
}

// PruneSandboxes calls POST /v1/sandbox/prune.
func (c *Client) PruneSandboxes(ctx context.Context) (SandboxPruneResult, error) {
	var out SandboxPruneResult
	err := c.doJSON(ctx, http.MethodPost, "/v1/sandbox/prune", map[string]any{}, &out)
	return out, err
}
