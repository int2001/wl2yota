package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// requestTimeout bounds every single request: building and uploading a page of
// QSOs can be slow, but a hung run must not sit on top of the next one.
const requestTimeout = 2 * time.Minute

// api is one endpoint that authenticates every request with a bearer token.
type api struct {
	base, token string
	client      *http.Client
}

func newClient() *http.Client { return &http.Client{Timeout: requestTimeout} }

// getJSON calls base+path?query and decodes the response body into out.
func (a api) getJSON(ctx context.Context, path string, query url.Values, out any) error {
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	_, body, err := a.call(ctx, http.MethodGet, path, nil, "")
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("GET %s%s: the answer is not the JSON I expected: %v; body starts: %s", a.base, path, err, snippet(body))
	}
	return nil
}

// call sends a request to base+path with the bearer token and returns the status
// and body. A non-2xx status comes back as an error that quotes the body.
func (a api) call(ctx context.Context, method, path string, body io.Reader, contentType string) (int, []byte, error) {
	target := a.base + path
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, fmt.Errorf("%s %s: cannot build the request: %w", method, target, err)
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return 0, nil, err // *url.Error already names method, URL and cause
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("%s %s: cannot read the response: %w", method, target, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.StatusCode, nil, fmt.Errorf("%s %s: HTTP %s: %s", method, target, resp.Status, snippet(data))
	}
	return resp.StatusCode, data, nil
}

// snippet is a response body, trimmed and cut short, for error messages.
func snippet(body []byte) string {
	const max = 512
	s := strings.TrimSpace(string(body))
	switch {
	case s == "":
		return "(empty body)"
	case len(s) > max:
		return s[:max] + "..."
	}
	return s
}
