package llama

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var ErrUnauthorized = errors.New("llama-server: unauthorized (check the API key file)")

const maxBody = 1 << 20

var _ Source = (*Client)(nil)

// Client talks to llama-server. It never logs and never puts the key in errors.
type Client struct {
	base string
	key  string
	hc   *http.Client
}

func NewClient(baseURL, key string, timeout time.Duration) *Client {
	return &Client{
		base: strings.TrimRight(baseURL, "/"),
		key:  key,
		hc:   &http.Client{Timeout: timeout},
	}
}

// IsTimeout reports client timeouts and context deadlines (not refused connections).
func IsTimeout(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// get fetches path and returns the body. Errors carry only the path, never the URL or headers.
func (c *Client) get(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return nil, fmt.Errorf("llama-server %s: invalid request", path)
	}
	if c.key != "" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // drop the URL
		}
		return nil, fmt.Errorf("llama-server %s: %w", path, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, ErrUnauthorized
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("llama-server %s: status %d", path, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, fmt.Errorf("llama-server %s: read body: %w", path, err)
	}
	return b, nil
}

func (c *Client) Slots(ctx context.Context) ([]Slot, error) {
	b, err := c.get(ctx, "/slots")
	if err != nil {
		return nil, err
	}
	var raw []struct {
		ID           int   `json:"id"`
		IsProcessing bool  `json:"is_processing"`
		Prompt       int64 `json:"n_prompt_tokens_processed"`
		NextToken    []struct {
			Decoded int64 `json:"n_decoded"`
		} `json:"next_token"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, errors.New("llama-server /slots: invalid JSON")
	}
	out := make([]Slot, len(raw))
	for i, r := range raw {
		out[i] = Slot{ID: r.ID, IsProcessing: r.IsProcessing, PromptProcessed: r.Prompt}
		if len(r.NextToken) > 0 {
			out[i].Decoded = r.NextToken[0].Decoded
		}
	}
	return out, nil
}

func (c *Client) Model(ctx context.Context) (string, error) {
	b, err := c.get(ctx, "/v1/models")
	if err != nil {
		return "", err
	}
	var raw struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return "", errors.New("llama-server /v1/models: invalid JSON")
	}
	if len(raw.Data) == 0 {
		return "", errors.New("llama-server /v1/models: no models listed")
	}
	return raw.Data[0].ID, nil
}
