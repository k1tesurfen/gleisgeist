// Package fetch performs HTTP requests to external sources, enforces a minimum interval between
// requests and archives every response before returning it.
package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/k1tesurfen/gleisgeist/internal/archive"
)

// maxBody caps the size of a response body.
const maxBody = 32 << 20

// Recorder stores a fetch record. *archive.Archive implements it.
type Recorder interface {
	Write(ctx context.Context, r archive.Record) error
}

// Client fetches from one external source.
type Client struct {
	Source      string // archive source name, e.g. "db-openboards"
	HTTP        *http.Client
	UserAgent   string
	MinInterval time.Duration // minimum time between two requests
	Recorder    Recorder

	mu   sync.Mutex
	last time.Time
}

// Response is the outcome of a successful round trip (any HTTP status).
type Response struct {
	Status int
	Body   []byte
}

// StatusError is returned for responses with a non-2xx status.
type StatusError struct {
	Status int
	Body   []byte
}

func (e *StatusError) Error() string {
	snippet := e.Body
	if len(snippet) > 200 {
		snippet = snippet[:200]
	}
	return fmt.Sprintf("http %d: %s", e.Status, snippet)
}

// Do sends req, archives the outcome under endpoint with the given request parameters and returns the
// body. Non-2xx responses are archived too and returned as *StatusError.
func (c *Client) Do(ctx context.Context, endpoint string, params any, req *http.Request) ([]byte, error) {
	if err := c.wait(ctx); err != nil {
		return nil, err
	}
	req = req.WithContext(ctx)
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}

	start := time.Now()
	status, body, reqErr := c.roundTrip(req)
	rec := archive.Record{
		FetchedAt:  start,
		Source:     c.Source,
		Endpoint:   endpoint,
		Request:    params,
		HTTPStatus: status,
		Duration:   time.Since(start),
		Err:        reqErr,
		Body:       body,
	}
	if c.Recorder != nil {
		// Archive even when the caller's context is already cancelled.
		actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		werr := c.Recorder.Write(actx, rec)
		cancel()
		if werr != nil {
			return nil, errors.Join(werr, reqErr)
		}
	}
	if reqErr != nil {
		return nil, reqErr
	}
	if status < 200 || status > 299 {
		return nil, &StatusError{Status: status, Body: body}
	}
	return body, nil
}

func (c *Client) roundTrip(req *http.Request) (int, []byte, error) {
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("read body: %w", err)
	}
	if len(body) > maxBody {
		return resp.StatusCode, nil, fmt.Errorf("response body exceeds %d bytes", maxBody)
	}
	return resp.StatusCode, body, nil
}

// wait blocks until MinInterval has passed since the previous request.
func (c *Client) wait(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if d := time.Until(c.last.Add(c.MinInterval)); d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	c.last = time.Now()
	return nil
}
