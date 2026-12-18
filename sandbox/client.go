package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client is the panel-side HTTP client for suncrow-runner.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

// NewClient constructs a runner client. Ambient HTTP_PROXY is explicitly disabled
// (Proxy: nil) so panel->runner calls on runner-net are never proxied.
func NewClient(baseURL, token string) *Client {
	tr := &http.Transport{
		Proxy:                 nil,
		MaxIdleConns:          16,
		IdleConnTimeout:       60 * time.Second,
		ResponseHeaderTimeout: 0, // exec calls can run up to MaxTimeoutMS
	}
	return &Client{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		token:   strings.TrimSpace(token),
		http:    &http.Client{Transport: tr},
	}
}

// NewClientWithTransport builds a runner client over a caller-provided
// transport. The panel uses this for workers whose runner HTTP API is carried
// inside the authenticated link instead of a reachable TCP address.
func NewClientWithTransport(baseURL, token string, tr *http.Transport) *Client {
	if tr == nil {
		return NewClient(baseURL, token)
	}
	tr.Proxy = nil
	return &Client{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		token:   strings.TrimSpace(token),
		http:    &http.Client{Transport: tr},
	}
}

func (c *Client) doJSON(ctx context.Context, method, path string, reqBody, out any) error {
	return c.doJSONWithHTTP(ctx, c.http, method, path, reqBody, out)
}

func (c *Client) doJSONWithHTTP(ctx context.Context, hc *http.Client, method, path string, reqBody, out any) error {
	if c == nil || c.baseURL == "" {
		return fmt.Errorf("%w: runner URL is empty", ErrRunnerUnavailable)
	}
	var body io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return err
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if hc == nil {
		hc = c.http
	}
	resp, err := hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("runner request canceled: %w", ctx.Err())
		}
		return fmt.Errorf("%w: %v", ErrRunnerUnavailable, err)
	}
	defer resp.Body.Close()

	// Cap error/JSON reads to 4 MiB (ExecResponse carries <= 2 MiB of stdout+stderr + JSON overhead).
	respRaw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("runner response canceled: %w", ctx.Err())
		}
		return fmt.Errorf("%w: read response: %v", ErrRunnerUnavailable, err)
	}
	if resp.StatusCode >= 400 {
		return runnerHTTPError(resp.StatusCode, respRaw)
	}
	if out != nil && len(respRaw) > 0 {
		if err := json.Unmarshal(respRaw, out); err != nil {
			return fmt.Errorf("decode runner response: %w", err)
		}
	}
	return nil
}

func runnerHTTPError(status int, raw []byte) error {
	msg := strings.TrimSpace(string(raw))
	switch status {
	case http.StatusBadRequest:
		return fmt.Errorf("%w: %s", ErrBadRequest, msg)
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("%w: %s", ErrUnauthorized, msg)
	case http.StatusNotFound:
		return fmt.Errorf("%w: %s", ErrNotFound, msg)
	case http.StatusConflict:
		return fmt.Errorf("%w: %s", ErrDockerUnavailable, msg)
	case http.StatusNotImplemented:
		return fmt.Errorf("%w: %s", ErrUnsupported, msg)
	case http.StatusServiceUnavailable:
		var envelope struct {
			Error string `json:"error"`
			Code  string `json:"code"`
		}
		if json.Unmarshal(raw, &envelope) == nil && envelope.Code == runnerCodeTaskNetworkPoolExhausted {
			if strings.TrimSpace(envelope.Error) != "" {
				msg = strings.TrimSpace(envelope.Error)
			}
			return fmt.Errorf("%w: %s", ErrTaskNetworkPoolExhausted, msg)
		}
		return fmt.Errorf("%w: %s", ErrRunnerUnavailable, msg)
	default:
		return fmt.Errorf("%w: HTTP %d: %s", ErrRunnerUnavailable, status, msg)
	}
}

// doBytes performs a request whose successful response is raw bytes rather than
// JSON (TaskFS read). Errors still use the runner's JSON error envelope.
func (c *Client) doBytes(ctx context.Context, method, path string, maxBytes int64) ([]byte, error) {
	if c == nil || c.baseURL == "" {
		return nil, fmt.Errorf("%w: runner URL is empty", ErrRunnerUnavailable)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, nil)
	if err != nil {
		return nil, err
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("runner request canceled: %w", ctx.Err())
		}
		return nil, fmt.Errorf("%w: %v", ErrRunnerUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return nil, runnerHTTPError(resp.StatusCode, raw)
	}
	if maxBytes <= 0 {
		maxBytes = TaskFSMaxFileBytes
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("runner response canceled: %w", ctx.Err())
		}
		return nil, fmt.Errorf("%w: read response: %v", ErrRunnerUnavailable, err)
	}
	if int64(len(raw)) > maxBytes {
		return nil, fmt.Errorf("%w: response exceeds %d bytes", ErrBadRequest, maxBytes)
	}
	return raw, nil
}

// Health calls GET /v1/health.
func (c *Client) Health(ctx context.Context) (HealthResponse, error) {
	var out HealthResponse
	err := c.doJSON(ctx, http.MethodGet, "/v1/health", nil, &out)
	return out, err
}

// Exec calls POST /v1/tasks/{id}/exec.
func (c *Client) Exec(ctx context.Context, taskID string, req ExecRequest) (ExecResponse, error) {
	if err := ValidateTaskID(taskID); err != nil {
		return ExecResponse{}, err
	}
	var out ExecResponse
	hc, cleanup := c.execHTTPClient()
	if cleanup != nil {
		defer cleanup()
	}
	err := c.doJSONWithHTTP(ctx, hc, http.MethodPost, "/v1/tasks/"+url.PathEscape(taskID)+"/exec", req, &out)
	return out, err
}

// execHTTPClient returns a non-pooled client for the exec endpoint: an exec
// response can be large and slow, and a dedicated connection keeps its framing
// and lifecycle independent of concurrent health/kill/delete JSON calls.
func (c *Client) execHTTPClient() (*http.Client, func()) {
	if c == nil || c.http == nil {
		return nil, nil
	}
	if base, ok := c.http.Transport.(*http.Transport); ok && base != nil {
		tr := base.Clone()
		tr.DisableKeepAlives = true
		tr.MaxIdleConns = 0
		tr.MaxIdleConnsPerHost = -1
		hc := *c.http
		hc.Transport = tr
		return &hc, tr.CloseIdleConnections
	}
	hc := *c.http
	if hc.Transport == nil {
		tr := &http.Transport{Proxy: nil, DisableKeepAlives: true}
		hc.Transport = tr
		return &hc, tr.CloseIdleConnections
	}
	return &hc, nil
}

// Kill calls POST /v1/tasks/{id}/kill.
func (c *Client) Kill(ctx context.Context, taskID string) (KillResponse, error) {
	if err := ValidateTaskID(taskID); err != nil {
		return KillResponse{}, err
	}
	var out KillResponse
	err := c.doJSON(ctx, http.MethodPost, "/v1/tasks/"+url.PathEscape(taskID)+"/kill", nil, &out)
	return out, err
}

// Delete calls DELETE /v1/tasks/{id}.
func (c *Client) Delete(ctx context.Context, taskID string) (DeleteResponse, error) {
	if err := ValidateTaskID(taskID); err != nil {
		return DeleteResponse{}, err
	}
	var out DeleteResponse
	err := c.doJSON(ctx, http.MethodDelete, "/v1/tasks/"+url.PathEscape(taskID), nil, &out)
	return out, err
}
