package main

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func isRetryableStatus(code int) bool {
	return code == http.StatusTooManyRequests ||
		code == http.StatusBadGateway ||
		code == http.StatusServiceUnavailable ||
		code == http.StatusGatewayTimeout
}

func retryDelayForResponse(resp *http.Response, attempt int) time.Duration {
	if resp != nil {
		if ra := strings.TrimSpace(resp.Header.Get("Retry-After")); ra != "" {
			if secs, err := strconv.Atoi(ra); err == nil && secs > 0 {
				d := time.Duration(secs) * time.Second
				if d > 5*time.Second {
					return 5 * time.Second
				}
				return d
			}
		}
	}
	base := 400 * time.Millisecond
	for i := 0; i < attempt; i++ {
		base *= 3
	}
	if base > 4*time.Second {
		return 4 * time.Second
	}
	return base
}

// doRequestWithRetry executes an HTTP request with bounded exponential backoff for
// transient upstream statuses (429, 502, 503, 504), respecting Retry-After and ctx cancellation.
func doRequestWithRetry(
	ctx context.Context,
	client *http.Client,
	buildReq func() (*http.Request, error),
	maxAttempts int,
) (*http.Response, error) {
	if maxAttempts < 1 {
		maxAttempts = 1
	}
	var lastResp *http.Response
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		req, err := buildReq()
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err == nil && !isRetryableStatus(resp.StatusCode) {
			return resp, nil
		}
		if attempt == maxAttempts-1 {
			return resp, err
		}
		delay := retryDelayForResponse(resp, attempt)
		if resp != nil && resp.Body != nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
		}
		lastResp, lastErr = resp, err
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
	return lastResp, lastErr
}
