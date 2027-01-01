package examples

import (
	"fmt"
	"strings"
)

func buildGoExamples(in Input, sample SampleContext) []Example {
	modPath := in.Options.OptionString("module_path", "github.com/example/wayfinder-client")

	// 01_quickstart.go
	quickstart := fmt.Sprintf(`// 01 - Quickstart: initialize the Go Wayfinder client
package main

import (
	"fmt"
	"net/http"
	"time"

	"%s/wayfinder"
)

func main() {
	client := wayfinder.NewClient(
		"http://localhost:3000",
		wayfinder.WithHTTPClient(&http.Client{Timeout: 15 * time.Second}),
		wayfinder.WithHeader("Authorization", "Bearer <your-token>"),
		wayfinder.WithHeader("Accept", "application/json"),
	)

	fmt.Println("Wayfinder Go client ready for:", client.BaseURL)
}
`, modPath)

	// 02_routes_and_urls.go (offline-runnable in Go WASM / yaegi)
	routesCode := fmt.Sprintf(`// 02 - Route & URL Helpers (runs offline in Go WASM playground)
package main

import (
	"fmt"
	"net/url"
)

func buildURL(basePath string, query map[string]string) string {
	if len(query) == 0 {
		return basePath
	}
	vals := url.Values{}
	for k, v := range query {
		vals.Set(k, v)
	}
	return basePath + "?" + vals.Encode()
}

func main() {
	// List endpoint: %s %s
	fmt.Println("List URL:", buildURL("%s", map[string]string{"page": "2", "limit": "20"}))

	// Detail endpoint: %s %s
	fmt.Println("Detail URL:", buildURL("%s", nil))

	// Named route: %s
	fmt.Println("Named route URL:", buildURL("%s", nil))
}
`, sample.List.Method, sample.List.TemplateURL, sample.List.SampleURL,
		sample.Detail.Method, sample.Detail.TemplateURL, sample.Detail.SampleURL,
		sample.Named.Name, sample.Named.SampleURL)

	// 03_http_requests.go
	httpCode := fmt.Sprintf(`// 03 - Reading & Mutating Data (GET, POST, PUT/PATCH, DELETE)
package main

import (
	"context"
	"fmt"
	"log"

	"%s/wayfinder"
)

func main() {
	ctx := context.Background()
	client := wayfinder.NewClient("http://localhost:3000")

	// 1. GET list: %s %s
	var list any
	if err := client.Do(ctx, wayfinder.RouteDefinition{URL: "%s", Method: "GET"}, nil, &list); err != nil {
		log.Fatal(err)
	}
	fmt.Println("List:", list)

	// 2. GET detail: %s %s
	var detail any
	if err := client.Do(ctx, wayfinder.RouteDefinition{URL: "%s", Method: "GET"}, nil, &detail); err != nil {
		log.Fatal(err)
	}
	fmt.Println("Detail:", detail)

	// 3. %s create: %s
	payload := map[string]any{"title": "Hello Wayfinder"}
	var created any
	if err := client.Do(ctx, wayfinder.RouteDefinition{URL: "%s", Method: "%s"}, payload, &created); err != nil {
		log.Fatal(err)
	}
	fmt.Println("Created:", created)

	// 4. %s update: %s
	var updated any
	if err := client.Do(ctx, wayfinder.RouteDefinition{URL: "%s", Method: "%s"}, map[string]any{"title": "Updated"}, &updated); err != nil {
		log.Fatal(err)
	}
	fmt.Println("Updated:", updated)

	// 5. %s delete: %s
	if err := client.Do(ctx, wayfinder.RouteDefinition{URL: "%s", Method: "%s"}, nil, nil); err != nil {
		log.Fatal(err)
	}
	fmt.Println("Deleted successfully")
}
`, modPath,
		sample.List.Method, sample.List.TemplateURL, sample.List.SampleURL,
		sample.Detail.Method, sample.Detail.TemplateURL, sample.Detail.SampleURL,
		sample.Create.Method, sample.Create.TemplateURL, sample.Create.SampleURL, sample.Create.Method,
		sample.Update.Method, sample.Update.TemplateURL, sample.Update.SampleURL, sample.Update.Method,
		sample.Delete.Method, sample.Delete.TemplateURL, sample.Delete.SampleURL, sample.Delete.Method)

	// 04_error_handling.go
	errCode := fmt.Sprintf(`// 04 - Error Handling: inspecting *wayfinder.HTTPError & 422 validation errors
package main

import (
	"context"
	"errors"
	"fmt"

	"%s/wayfinder"
)

func main() {
	ctx := context.Background()
	client := wayfinder.NewClient("http://localhost:3000")

	err := client.Do(ctx, wayfinder.RouteDefinition{URL: "%s", Method: "%s"}, map[string]any{}, nil)
	if err != nil {
		var httpErr *wayfinder.HTTPError
		if errors.As(err, &httpErr) {
			fmt.Printf("HTTP %%d: %%s\n", httpErr.StatusCode, httpErr.Message)
			if httpErr.StatusCode == 422 && len(httpErr.ValidationErrors) > 0 {
				fmt.Printf("Validation errors: %%+v\n", httpErr.ValidationErrors)
			}
			return
		}
		fmt.Println("Transport error:", err)
	}
}
`, modPath, sample.Create.SampleURL, sample.Create.Method)

	// 05_context_and_middleware.go
	extraCode := fmt.Sprintf(`// 05 - Context Timeouts & Custom http.RoundTripper
package main

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"%s/wayfinder"
)

type authTransport struct {
	base  http.RoundTripper
	token string
}

func (t *authTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Set("Authorization", "Bearer "+t.token)
	return t.base.RoundTrip(clone)
}

func main() {
	httpClient := &http.Client{
		Transport: &authTransport{base: http.DefaultTransport, token: "<dynamic-token>"},
	}
	client := wayfinder.NewClient("http://localhost:3000", wayfinder.WithHTTPClient(httpClient))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var result any
	err := client.Do(ctx, wayfinder.RouteDefinition{URL: "%s", Method: "GET"}, nil, &result)
	fmt.Println("Completed with context timeout, err:", err)
}
`, modPath, sample.List.SampleURL)

	return []Example{
		makeExample("quickstart", "01_quickstart.go", "Quickstart & Client Setup", "Create a `wayfinder.Client` with a base URL, custom `http.Client` timeout, and default headers.", "go", quickstart, false),
		makeExample("routes-urls", "02_routes_and_urls.go", "Route & URL Helpers", "Construct endpoint URLs with query parameters (runs offline in Go WASM).", "go", routesCode, true),
		makeExample("http-requests", "03_http_requests.go", "Reading & Mutating Data (GET / POST / PUT / DELETE)", "Execute `GET`, `POST`, `PUT`/`PATCH`, and `DELETE` requests using `wayfinder.Client`.", "go", httpCode, false),
		makeExample("error-handling", "04_error_handling.go", "Error Handling & 422 Validation", "Use `errors.As` to inspect `*wayfinder.HTTPError` status codes and validation errors.", "go", errCode, false),
		makeExample("context-middleware", "05_context_and_middleware.go", "Context Timeouts & Custom RoundTripper", "Propagate `context.WithTimeout` and inject dynamic auth headers via `http.RoundTripper`.", "go", extraCode, false),
	}
}

func sanitizeGoIdent(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "Index"
	}
	return s
}
