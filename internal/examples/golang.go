package examples

import (
	"fmt"
	"strings"
)

func deriveGoModulePath(in Input) string {
	if explicit := in.Options.OptionString("module_path", ""); explicit != "" {
		return strings.Trim(explicit, "/")
	}
	if in.Options.PackageName != "" {
		return strings.Trim(in.Options.PackageName, "/")
	}
	if prefix := strings.Trim(strings.TrimSpace(in.ModulePrefix), "/"); prefix != "" {
		return prefix + "/resources/wayfinder/go"
	}
	return "wayfinderclient"
}

func goBuildRouteURLExpr(sr SampleRoute, queryExpr string) string {
	paramExpr := "nil"
	if len(sr.Params) > 0 {
		parts := make([]string, 0, len(sr.Params))
		for _, p := range sr.Params {
			if p.IsNumeric {
				parts = append(parts, fmt.Sprintf("%q: %s", p.Name, p.SampleValue))
			} else {
				parts = append(parts, fmt.Sprintf("%q: %q", p.Name, p.SampleValue))
			}
		}
		paramExpr = "map[string]any{" + strings.Join(parts, ", ") + "}"
	}
	if queryExpr == "" {
		queryExpr = "nil"
	}
	return fmt.Sprintf("wayfinder.BuildRouteURL(%q, %s, %s)", sr.TemplateURL, paramExpr, queryExpr)
}

func buildGoExamples(in Input, sample SampleContext) []Example {
	modPath := deriveGoModulePath(in)

	listURLExpr := goBuildRouteURLExpr(sample.List, `&wayfinder.QueryOptions{Query: map[string]any{"page": 1}}`)
	listPagedURLExpr := goBuildRouteURLExpr(sample.List, `&wayfinder.QueryOptions{Query: map[string]any{"page": 2, "limit": 20}}`)
	listSimpleURLExpr := goBuildRouteURLExpr(sample.List, "nil")
	detailURLExpr := goBuildRouteURLExpr(sample.Detail, "nil")
	createURLExpr := goBuildRouteURLExpr(sample.Create, "nil")
	updateURLExpr := goBuildRouteURLExpr(sample.Update, "nil")
	deleteURLExpr := goBuildRouteURLExpr(sample.Delete, "nil")
	namedURLExpr := goBuildRouteURLExpr(sample.Named, "nil")

	// 01_quickstart.go (offline-runnable in Go WASM / yaegi)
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
		&http.Client{Timeout: 15 * time.Second},
	)
	client.DefaultHeaders.Set("Authorization", "Bearer <your-token>")
	client.DefaultHeaders.Set("Accept", "application/json")
	wayfinder.Configure(client)

	fmt.Println("Wayfinder Go client ready for:", client.BaseURL)
}
`, modPath)

	// 02_routes_and_urls.go (offline-runnable in Go WASM / yaegi)
	routesCode := fmt.Sprintf(`// 02 - Route & URL Helpers (runs offline in Go WASM playground)
package main

import (
	"fmt"

	"%s/wayfinder"
)

func main() {
	wayfinder.SetURLDefaults(map[string]any{"locale": "en"})

	// List endpoint: %s %s
	listURL := %s
	fmt.Println("List URL:", listURL)

	// Detail endpoint: %s %s
	detailRoute := wayfinder.RouteDefinition{URL: %s, Method: "GET"}
	fmt.Println("Detail route:", detailRoute.Method, detailRoute.URL)

	// Named route: %s
	fmt.Println("Named route URL:", %s)
}
`, modPath,
		sample.List.Method, sample.List.TemplateURL, listPagedURLExpr,
		sample.Detail.Method, sample.Detail.TemplateURL, detailURLExpr,
		sample.Named.Name, namedURLExpr)

	// 03_http_requests.go
	httpCode := fmt.Sprintf(`// 03 - Reading & Mutating Data (GET, POST, PUT/PATCH, DELETE)
// Set Base URL in the Console toolbar (or WAYFINDER_BASE_URL env var) to your running Goravel server.
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"%s/wayfinder"
)

func main() {
	ctx := context.Background()
	baseURL := os.Getenv("WAYFINDER_BASE_URL")
	if baseURL == "" {
		baseURL = "http://localhost:3000"
	}
	client := wayfinder.NewClient(baseURL, nil)

	// 1. GET list: %s %s
	listURL := %s
	list, err := wayfinder.Do[any](ctx, wayfinder.RouteDefinition{URL: listURL, Method: "GET"}, nil, wayfinder.WithClient(client))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("List:", list)

	// 2. GET detail: %s %s
	detailURL := %s
	detail, err := wayfinder.Do[any](ctx, wayfinder.RouteDefinition{URL: detailURL, Method: "GET"}, nil, wayfinder.WithClient(client))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("Detail:", detail)

	// 3. %s create: %s
	createURL := %s
	payload := map[string]any{"title": "Hello Wayfinder"}
	created, err := wayfinder.Do[any](ctx, wayfinder.RouteDefinition{URL: createURL, Method: "%s"}, payload, wayfinder.WithClient(client))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("Created:", created)

	// 4. %s update: %s
	updateURL := %s
	updated, err := wayfinder.Do[any](ctx, wayfinder.RouteDefinition{URL: updateURL, Method: "%s"}, map[string]any{"title": "Updated"}, wayfinder.WithClient(client))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("Updated:", updated)

	// 5. %s delete: %s
	deleteURL := %s
	if _, err := wayfinder.Do[any](ctx, wayfinder.RouteDefinition{URL: deleteURL, Method: "%s"}, nil, wayfinder.WithClient(client)); err != nil {
		log.Fatal(err)
	}
	fmt.Println("Deleted successfully")
}
`, modPath,
		sample.List.Method, sample.List.TemplateURL, listURLExpr,
		sample.Detail.Method, sample.Detail.TemplateURL, detailURLExpr,
		sample.Create.Method, sample.Create.TemplateURL, createURLExpr, sample.Create.Method,
		sample.Update.Method, sample.Update.TemplateURL, updateURLExpr, sample.Update.Method,
		sample.Delete.Method, sample.Delete.TemplateURL, deleteURLExpr, sample.Delete.Method)

	// 04_error_handling.go
	errCode := fmt.Sprintf(`// 04 - Error Handling: inspecting *wayfinder.HTTPError & 422 validation errors
// Set Base URL in the Console toolbar (or WAYFINDER_BASE_URL env var) to your running Goravel server.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"%s/wayfinder"
)

func main() {
	ctx := context.Background()
	baseURL := os.Getenv("WAYFINDER_BASE_URL")
	if baseURL == "" {
		baseURL = "http://localhost:3000"
	}
	client := wayfinder.NewClient(baseURL, nil)

	createURL := %s
	_, err := wayfinder.Do[any](ctx, wayfinder.RouteDefinition{URL: createURL, Method: "%s"}, map[string]any{}, wayfinder.WithClient(client))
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
`, modPath, createURLExpr, sample.Create.Method)

	// 05_context_and_middleware.go
	extraCode := fmt.Sprintf(`// 05 - Context Timeouts & Custom http.RoundTripper
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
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
	baseURL := os.Getenv("WAYFINDER_BASE_URL")
	if baseURL == "" {
		baseURL = "http://localhost:3000"
	}
	httpClient := &http.Client{
		Transport: &authTransport{base: http.DefaultTransport, token: "<dynamic-token>"},
	}
	client := wayfinder.NewClient(baseURL, httpClient)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	listURL := %s
	_, err := wayfinder.Do[any](ctx, wayfinder.RouteDefinition{URL: listURL, Method: "GET"}, nil, wayfinder.WithClient(client))
	fmt.Println("Completed with context timeout, err:", err)
}
`, modPath, listSimpleURLExpr)

	return []Example{
		makeExample("quickstart", "01_quickstart.go", "Quickstart & Client Setup", "Create a `wayfinder.Client` with a base URL, custom `http.Client` timeout, and default headers.", "go", quickstart, true),
		makeExample("routes-urls", "02_routes_and_urls.go", "Route & URL Helpers", "Construct endpoint URLs with query parameters using `wayfinder.BuildRouteURL` (runs offline in Go WASM).", "go", routesCode, true),
		makeExample("http-requests", "03_http_requests.go", "Reading & Mutating Data (GET / POST / PUT / DELETE)", "Execute `GET`, `POST`, `PUT`/`PATCH`, and `DELETE` requests using `wayfinder.Do`.", "go", httpCode, false),
		makeExample("error-handling", "04_error_handling.go", "Error Handling & 422 Validation", "Use `errors.As` to inspect `*wayfinder.HTTPError` status codes and validation errors.", "go", errCode, false),
		makeExample("context-middleware", "05_context_and_middleware.go", "Context Timeouts & Custom RoundTripper", "Propagate `context.WithTimeout` and inject dynamic auth headers via `http.RoundTripper`.", "go", extraCode, false),
	}
}
