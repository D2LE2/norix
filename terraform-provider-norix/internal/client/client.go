package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client talks to the Norix control plane over Connect JSON (same as CLI/MCP).
type Client struct {
	endpoint   string
	token      string
	httpClient *http.Client
}

func New(endpoint, token string) (*Client, error) {
	endpoint = strings.TrimRight(strings.TrimSpace(endpoint), "/")
	token = strings.TrimSpace(token)
	if endpoint == "" {
		return nil, fmt.Errorf("endpoint is required")
	}
	if token == "" {
		return nil, fmt.Errorf("token is required")
	}
	return &Client{
		endpoint: endpoint,
		token:    token,
		httpClient: &http.Client{
			Timeout: 60 * time.Second,
		},
	}, nil
}

func (c *Client) Endpoint() string { return c.endpoint }

// Call posts Connect JSON to /api/v1.{Service}/{Method}.
func (c *Client) Call(ctx context.Context, procedure string, body any, out any) error {
	procedure = strings.TrimPrefix(procedure, "/")
	payload, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("encode %s: %w", procedure, err)
	}
	url := c.endpoint + "/api/" + procedure
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("User-Agent", "terraform-provider-norix")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %w", procedure, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("%s read: %w", procedure, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s: HTTP %d: %s", procedure, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("%s decode: %w", procedure, err)
	}
	return nil
}
