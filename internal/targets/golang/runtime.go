package golang

const wayfinderRuntimeGo = generatedFileHeader + `package wayfinder

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// RouteDefinition describes an HTTP route URL and method.
type RouteDefinition struct {
	URL    string ` + "`json:\"url\"`" + `
	Method string ` + "`json:\"method\"`" + `
}

// QueryOptions configures query string parameters appended to a route URL.
type QueryOptions struct {
	Query      map[string]any
	MergeQuery map[string]any
}

var (
	defaultsMu  sync.RWMutex
	urlDefaults = map[string]any{}
)

// SetURLDefaults replaces all global default route parameter values.
func SetURLDefaults(values map[string]any) {
	defaultsMu.Lock()
	defer defaultsMu.Unlock()
	urlDefaults = make(map[string]any, len(values))
	for k, v := range values {
		urlDefaults[k] = v
	}
}

// AddURLDefault sets a single global default route parameter value.
func AddURLDefault(key string, value any) {
	defaultsMu.Lock()
	defer defaultsMu.Unlock()
	urlDefaults[key] = value
}

func getURLDefault(key string) (any, bool) {
	defaultsMu.RLock()
	defer defaultsMu.RUnlock()
	v, ok := urlDefaults[key]
	return v, ok
}

var optionalPlaceholderRe = regexp.MustCompile(` + "`/?\\{[^}]+\\?\\}`" + `)

// BuildQueryString serializes QueryOptions into a leading-"?" query string (or "").
func BuildQueryString(opts *QueryOptions) string {
	if opts == nil {
		return ""
	}
	merged := make(map[string]any, len(opts.Query)+len(opts.MergeQuery))
	for k, v := range opts.Query {
		merged[k] = v
	}
	for k, v := range opts.MergeQuery {
		merged[k] = v
	}
	if len(merged) == 0 {
		return ""
	}
	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	values := url.Values{}
	for _, k := range keys {
		if merged[k] == nil {
			continue
		}
		values.Set(k, fmt.Sprint(merged[k]))
	}
	encoded := values.Encode()
	if encoded == "" {
		return ""
	}
	return "?" + encoded
}

// BuildRouteURL interpolates route parameters and appends serialized query options.
func BuildRouteURL(template string, params map[string]any, opts *QueryOptions) string {
	result := template
	for name, val := range params {
		if val == nil {
			if def, ok := getURLDefault(name); ok {
				val = def
			}
		}
		reqTok := "{" + name + "}"
		optTok := "{" + name + "?}"
		if val == nil {
			result = strings.ReplaceAll(result, "/"+optTok, "")
			result = strings.ReplaceAll(result, optTok, "")
			continue
		}
		escaped := url.PathEscape(fmt.Sprint(val))
		result = strings.ReplaceAll(result, reqTok, escaped)
		result = strings.ReplaceAll(result, optTok, escaped)
	}
	result = optionalPlaceholderRe.ReplaceAllString(result, "")
	if result == "" {
		result = "/"
	}
	return result + BuildQueryString(opts)
}

// HTTPError represents a non-2xx HTTP response returned by a Goravel API endpoint.
type HTTPError struct {
	StatusCode       int
	Message          string
	Body             []byte
	ValidationErrors map[string][]string
}

func (e *HTTPError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("wayfinder: HTTP %d: %s", e.StatusCode, e.Message)
	}
	return fmt.Sprintf("wayfinder: HTTP %d", e.StatusCode)
}

// ParseValidationErrors extracts Goravel 422 validation errors supporting both
// {"errors":{"field":["msg"]}} and {"errors":{"field":{"rule":"msg"}}} payloads.
func ParseValidationErrors(body []byte) map[string][]string {
	var payload struct {
		Errors map[string]any ` + "`json:\"errors\"`" + `
	}
	if err := json.Unmarshal(body, &payload); err != nil || len(payload.Errors) == 0 {
		return nil
	}
	out := make(map[string][]string, len(payload.Errors))
	for field, raw := range payload.Errors {
		switch v := raw.(type) {
		case []any:
			for _, item := range v {
				if s, ok := item.(string); ok {
					out[field] = append(out[field], s)
				}
			}
		case map[string]any:
			keys := make([]string, 0, len(v))
			for rk := range v {
				keys = append(keys, rk)
			}
			sort.Strings(keys)
			for _, rk := range keys {
				if s, ok := v[rk].(string); ok {
					out[field] = append(out[field], s)
				}
			}
		case string:
			out[field] = []string{v}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// RequestOption customizes a single HTTP request executed via Do.
type RequestOption func(*requestConfig)

type requestConfig struct {
	client  *Client
	query   *QueryOptions
	headers http.Header
}

// WithClient overrides the HTTP client for a single request.
func WithClient(c *Client) RequestOption {
	return func(rc *requestConfig) {
		rc.client = c
	}
}

// WithQuery attaches query parameters to a single request.
func WithQuery(q *QueryOptions) RequestOption {
	return func(rc *requestConfig) {
		rc.query = q
	}
}

// WithHeader adds a custom HTTP header to a single request.
func WithHeader(key, value string) RequestOption {
	return func(rc *requestConfig) {
		if rc.headers == nil {
			rc.headers = make(http.Header)
		}
		rc.headers.Set(key, value)
	}
}

// Client wraps a standard library *http.Client with a BaseURL and default headers.
type Client struct {
	BaseURL        string
	HTTPClient     *http.Client
	DefaultHeaders http.Header
}

// NewClient constructs a Client with the given baseURL and optional *http.Client.
func NewClient(baseURL string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	return &Client{
		BaseURL:        strings.TrimRight(baseURL, "/"),
		HTTPClient:     httpClient,
		DefaultHeaders: make(http.Header),
	}
}

var (
	defaultClientMu sync.RWMutex
	defaultClient   = NewClient("", http.DefaultClient)
)

// Configure sets the package-level default Client used when WithClient is not passed.
func Configure(c *Client) {
	if c == nil {
		return
	}
	defaultClientMu.Lock()
	defer defaultClientMu.Unlock()
	defaultClient = c
}

// DefaultClient returns the currently configured package-level Client.
func DefaultClient() *Client {
	defaultClientMu.RLock()
	defer defaultClientMu.RUnlock()
	return defaultClient
}

// Do executes a Wayfinder RouteDefinition and JSON-decodes the response into T.
func Do[T any](ctx context.Context, def RouteDefinition, body any, opts ...RequestOption) (T, error) {
	var zero T
	rc := &requestConfig{}
	for _, opt := range opts {
		if opt != nil {
			opt(rc)
		}
	}

	c := rc.client
	if c == nil {
		c = DefaultClient()
	}
	hc := c.HTTPClient
	if hc == nil {
		hc = http.DefaultClient
	}

	rawURL := def.URL
	if rc.query != nil {
		qs := BuildQueryString(rc.query)
		if qs != "" {
			if strings.Contains(rawURL, "?") {
				rawURL += "&" + strings.TrimPrefix(qs, "?")
			} else {
				rawURL += qs
			}
		}
	}
	if !strings.HasPrefix(rawURL, "http://") && !strings.HasPrefix(rawURL, "https://") && !strings.HasPrefix(rawURL, "//") {
		if c.BaseURL != "" {
			if !strings.HasPrefix(rawURL, "/") {
				rawURL = "/" + rawURL
			}
			rawURL = strings.TrimRight(c.BaseURL, "/") + rawURL
		}
	}

	var reqBody io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return zero, fmt.Errorf("wayfinder: marshal request body: %w", err)
		}
		reqBody = bytes.NewReader(b)
	}

	method := strings.ToUpper(def.Method)
	if method == "" {
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, reqBody)
	if err != nil {
		return zero, fmt.Errorf("wayfinder: build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, vals := range c.DefaultHeaders {
		for _, v := range vals {
			req.Header.Set(k, v)
		}
	}
	for k, vals := range rc.headers {
		for _, v := range vals {
			req.Header.Set(k, v)
		}
	}

	resp, err := hc.Do(req)
	if err != nil {
		return zero, err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return zero, fmt.Errorf("wayfinder: read response body: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		httpErr := &HTTPError{
			StatusCode: resp.StatusCode,
			Body:       respBytes,
		}
		var msgObj struct {
			Message string ` + "`json:\"message\"`" + `
		}
		if json.Unmarshal(respBytes, &msgObj) == nil && msgObj.Message != "" {
			httpErr.Message = msgObj.Message
		} else {
			httpErr.Message = http.StatusText(resp.StatusCode)
		}
		if resp.StatusCode == http.StatusUnprocessableEntity {
			httpErr.ValidationErrors = ParseValidationErrors(respBytes)
		}
		return zero, httpErr
	}

	if len(bytes.TrimSpace(respBytes)) == 0 {
		return zero, nil
	}

	var out T
	if err := json.Unmarshal(respBytes, &out); err != nil {
		return zero, fmt.Errorf("wayfinder: decode response: %w", err)
	}
	return out, nil
}
`
