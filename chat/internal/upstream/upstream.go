// Package upstream talks to CLIProxyAPI using the one server-side client key.
package upstream

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
)

type Client struct {
	BaseURL string
	Key     string
	HTTP    *http.Client // no overall timeout: responses are long-lived SSE streams
}

func New(base, key string) *Client {
	return &Client{BaseURL: base, Key: key, HTTP: &http.Client{}}
}

// Post sends a JSON body. The caller closes resp.Body.
func (c *Client) Post(ctx context.Context, path string, body any) (*http.Response, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Key)
	return c.HTTP.Do(req)
}

// Models returns the sorted model IDs known to the proxy (OpenAI-format list).
func (c *Client) Models(ctx context.Context) ([]string, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/v1/models", nil)
	req.Header.Set("Authorization", "Bearer "+c.Key)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("upstream /v1/models: %s", resp.Status)
	}
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(out.Data))
	for _, d := range out.Data {
		ids = append(ids, d.ID)
	}
	sort.Strings(ids)
	return ids, nil
}

// Health reports whether the proxy answers at all (any HTTP status).
func (c *Client) Health(ctx context.Context) error {
	u, _ := url.Parse(c.BaseURL)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u.String()+"/", nil)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}
