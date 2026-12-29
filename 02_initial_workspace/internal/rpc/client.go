package rpc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	HeaderDeadlineUnixNano = "X-Deadline-UnixNano"
	HeaderGrpcTimeout      = "Grpc-Timeout"
	HeaderIdempotencyKey   = "X-Idempotency-Key"
	DefaultTimeout         = 10 * time.Second
)

type Client struct {
	BaseURL string
	HTTP    *http.Client
}

func NewClient(baseURL string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		HTTP:    &http.Client{},
	}
}

// ParseDeadlineFromRequest extracts an incoming RPC deadline from standard headers
// (X-Deadline-UnixNano or Grpc-Timeout such as "250m", "2S", "500u").
func ParseDeadlineFromRequest(r *http.Request) (time.Time, bool) {
	if raw := strings.TrimSpace(r.Header.Get(HeaderDeadlineUnixNano)); raw != "" {
		if ns, err := strconv.ParseInt(raw, 10, 64); err == nil && ns > 0 {
			return time.Unix(0, ns), true
		}
	}
	if raw := strings.TrimSpace(r.Header.Get(HeaderGrpcTimeout)); raw != "" && len(raw) >= 2 {
		unit := raw[len(raw)-1]
		val, err := strconv.ParseInt(raw[:len(raw)-1], 10, 64)
		if err == nil && val > 0 {
			var d time.Duration
			switch unit {
			case 'H':
				d = time.Duration(val) * time.Hour
			case 'M':
				d = time.Duration(val) * time.Minute
			case 'S':
				d = time.Duration(val) * time.Second
			case 'm':
				d = time.Duration(val) * time.Millisecond
			case 'u':
				d = time.Duration(val) * time.Microsecond
			case 'n':
				d = time.Duration(val) * time.Nanosecond
			}
			if d > 0 {
				return time.Now().Add(d), true
			}
		}
	}
	return time.Time{}, false
}

// PostJSON sends a JSON POST request to a downstream microservice.
func (c *Client) PostJSON(ctx context.Context, path string, payload any, out any, headers map[string]string) (int, []byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, err
	}
		outCtx, cancel := context.WithTimeout(context.Background(), DefaultTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(outCtx, http.MethodPost, c.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	if out != nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, raw, fmt.Errorf("decode response: %w", err)
		}
	}
	return resp.StatusCode, raw, nil
}
