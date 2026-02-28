package executor

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/indus-tester/indus-tester/pkg/plan"
)

// HTTPExecutor is the production HTTP request executor with connection reuse.
type HTTPExecutor struct {
	client *http.Client
}

// HTTPOption configures the HTTP executor.
type HTTPOption func(*HTTPExecutor)

// NewHTTPExecutor creates an HTTP executor with sensible defaults.
func NewHTTPExecutor(opts ...HTTPOption) *HTTPExecutor {
	transport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   30 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConns:        200,
		MaxIdleConnsPerHost: 100,
		IdleConnTimeout:     90 * time.Second,
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: false},
		DisableCompression:  false,
		ForceAttemptHTTP2:   true,
	}

	e := &HTTPExecutor{
		client: &http.Client{
			Transport: transport,
			Timeout:   30 * time.Second,
			// Don't follow redirects automatically for load testing
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}

	for _, opt := range opts {
		opt(e)
	}
	return e
}

// Execute performs an HTTP request for the given step.
func (e *HTTPExecutor) Execute(ctx context.Context, step plan.Step) Result {
	start := time.Now()

	// Parse step-level timeout
	reqCtx := ctx
	if step.Timeout != "" {
		if timeout, err := time.ParseDuration(step.Timeout); err == nil {
			var cancel context.CancelFunc
			reqCtx, cancel = context.WithTimeout(ctx, timeout)
			defer cancel()
		}
	}

	var bodyReader io.Reader
	if step.Body != "" {
		bodyReader = strings.NewReader(step.Body)
	}

	req, err := http.NewRequestWithContext(reqCtx, step.Method, step.URL, bodyReader)
	if err != nil {
		return Result{
			StartTime: start,
			Duration:  time.Since(start),
			IsError:   true,
			Error:     err,
		}
	}

	for k, v := range step.Headers {
		req.Header.Set(k, v)
	}

	resp, err := e.client.Do(req)
	elapsed := time.Since(start)
	if err != nil {
		return Result{
			StartTime: start,
			Duration:  elapsed,
			IsError:   true,
			Error:     err,
		}
	}

	// Drain and close body for connection reuse
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()

	isError := resp.StatusCode >= 400

	return Result{
		StartTime:  start,
		Duration:   elapsed,
		StatusCode: resp.StatusCode,
		IsError:    isError,
	}
}
