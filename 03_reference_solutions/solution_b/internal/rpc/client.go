package rpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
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

// ParseDeadlineFromRequest extracts the tightest incoming deadline from
// X-Deadline-UnixNano and/or Grpc-Timeout headers.
func ParseDeadlineFromRequest(r *http.Request) (time.Time, bool) {
	var best time.Time
	has := false
	update := func(t time.Time) {
		if !has || t.Before(best) {
			best = t
			has = true
		}
	}
	if raw := strings.TrimSpace(r.Header.Get(HeaderDeadlineUnixNano)); raw != "" {
		if ns, err := strconv.ParseInt(raw, 10, 64); err == nil && ns > 0 {
			update(time.Unix(0, ns))
		}
	}
	if raw := strings.TrimSpace(r.Header.Get(HeaderGrpcTimeout)); raw != "" && len(raw) >= 2 {
		unit := raw[len(raw)-1]
		val, err := strconv.ParseInt(raw[:len(raw)-1], 10, 64)
		if err == nil {
			if val <= 0 {
				update(time.Now().Add(-time.Millisecond))
			} else {
				var mult time.Duration
				switch unit {
				case 'H':
					mult = time.Hour
				case 'M':
					mult = time.Minute
				case 'S':
					mult = time.Second
				case 'm':
					mult = time.Millisecond
				case 'u':
					mult = time.Microsecond
				case 'n':
					mult = time.Nanosecond
				}
				if mult > 0 {
					if val > math.MaxInt64/int64(mult) {
						update(time.Now().Add(24 * time.Hour))
					} else {
						update(time.Now().Add(time.Duration(val) * mult))
					}
				}
			}
		}
	}
	return best, has
}

func IsTimeoutErr(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
}

func (c *Client) PostJSON(ctx context.Context, path string, payload any, out any, headers map[string]string) (int, []byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	outCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		outCtx, cancel = context.WithTimeout(ctx, DefaultTimeout)
		defer cancel()
	}
	if err := outCtx.Err(); err != nil {
		return 0, nil, err
	}

	req, err := http.NewRequestWithContext(outCtx, http.MethodPost, c.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if dl, ok := outCtx.Deadline(); ok {
		req.Header.Set(HeaderDeadlineUnixNano, strconv.FormatInt(dl.UnixNano(), 10))
		rem := time.Until(dl)
		if rem <= 0 {
			return 0, nil, context.DeadlineExceeded
		}
		req.Header.Set(HeaderGrpcTimeout, fmt.Sprintf("%du", rem.Microseconds()))
	}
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
