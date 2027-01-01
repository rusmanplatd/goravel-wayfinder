package examples

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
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

type goActionRef struct {
	importPath string
	pkgAlias   string
	fnBase     string
}

func resolveGoActionRef(modPath string, sr SampleRoute, actionFiles []string, skipActions bool) *goActionRef {
	if skipActions || sr.IsFallback || sr.Route == nil || sr.Route.Handler == nil {
		return nil
	}
	h := sr.Route.Handler
	ctrl := h.Controller
	if ctrl == "" {
		ctrl = goExportedName(filepath.Base(h.PackagePath)) + "Actions"
	} else {
		ctrl = goExportedName(ctrl)
	}
	origMethod := h.OriginalMethod
	if origMethod == "" {
		origMethod = h.Method
	}
	methodName := goExportedName(origMethod)
	if ctrl == "" || methodName == "" {
		return nil
	}

	relDir := "actions"
	if clean := sanitizeGoRelPath(h.PackagePath); clean != "" {
		relDir = "actions/" + clean
	}
	fileName := goSnakeCase(ctrl) + ".go"
	expectedRel := relDir + "/" + fileName

	found := false
	for _, f := range actionFiles {
		if f == expectedRel {
			found = true
			break
		}
	}
	if !found {
		return nil
	}

	return &goActionRef{
		importPath: modPath + "/" + relDir,
		pkgAlias:   sanitizeGoPkgIdent(filepath.Base(relDir)),
		fnBase:     ctrl + methodName,
	}
}

type goImportSet struct {
	byPath   map[string]string // importPath -> alias
	usedName map[string]bool
}

func newGoImportSet() *goImportSet {
	return &goImportSet{
		byPath:   make(map[string]string),
		usedName: map[string]bool{"wayfinder": true, "fmt": true, "context": true, "log": true, "os": true, "errors": true, "http": true, "time": true},
	}
}

func (g *goImportSet) add(ref *goActionRef) string {
	if ref == nil {
		return ""
	}
	if existing, ok := g.byPath[ref.importPath]; ok {
		return existing
	}
	alias := ref.pkgAlias
	if g.usedName[alias] {
		for i := 2; ; i++ {
			cand := fmt.Sprintf("%s%d", alias, i)
			if !g.usedName[cand] {
				alias = cand
				break
			}
		}
	}
	g.usedName[alias] = true
	g.byPath[ref.importPath] = alias
	return alias
}

func (g *goImportSet) renderLines() string {
	if len(g.byPath) == 0 {
		return ""
	}
	paths := make([]string, 0, len(g.byPath))
	for p := range g.byPath {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var b strings.Builder
	for _, p := range paths {
		alias := g.byPath[p]
		defaultPkg := sanitizeGoPkgIdent(filepath.Base(p))
		if alias == defaultPkg {
			b.WriteString(fmt.Sprintf("\t%q\n", p))
		} else {
			b.WriteString(fmt.Sprintf("\t%s %q\n", alias, p))
		}
	}
	return b.String()
}

func goActionArgs(sr SampleRoute, queryExpr string) string {
	args := make([]string, 0, len(sr.Params)+1)
	for _, p := range sr.Params {
		if p.IsNumeric {
			args = append(args, p.SampleValue)
		} else {
			args = append(args, fmt.Sprintf("%q", p.SampleValue))
		}
	}
	if queryExpr == "" {
		queryExpr = "nil"
	}
	args = append(args, queryExpr)
	return strings.Join(args, ", ")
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

func goRouteDefExpr(ref *goActionRef, alias string, sr SampleRoute, queryExpr string) string {
	if ref != nil && alias != "" {
		return fmt.Sprintf("%s.%sRoute(%s)", alias, ref.fnBase, goActionArgs(sr, queryExpr))
	}
	return fmt.Sprintf("wayfinder.RouteDefinition{URL: %s, Method: %q}", goBuildRouteURLExpr(sr, queryExpr), sr.Method)
}

func goURLExpr(ref *goActionRef, alias string, sr SampleRoute, queryExpr string) string {
	if ref != nil && alias != "" {
		return fmt.Sprintf("%s.%sURL(%s)", alias, ref.fnBase, goActionArgs(sr, queryExpr))
	}
	return goBuildRouteURLExpr(sr, queryExpr)
}

func buildGoExamples(in Input, sample SampleContext) []Example {
	modPath := deriveGoModulePath(in)

	listRef := resolveGoActionRef(modPath, sample.List, sample.ActionFiles, in.Options.SkipActions)
	detailRef := resolveGoActionRef(modPath, sample.Detail, sample.ActionFiles, in.Options.SkipActions)
	createRef := resolveGoActionRef(modPath, sample.Create, sample.ActionFiles, in.Options.SkipActions)
	updateRef := resolveGoActionRef(modPath, sample.Update, sample.ActionFiles, in.Options.SkipActions)
	deleteRef := resolveGoActionRef(modPath, sample.Delete, sample.ActionFiles, in.Options.SkipActions)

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
	routesImps := newGoImportSet()
	rListAlias := routesImps.add(listRef)
	rDetailAlias := routesImps.add(detailRef)

	routesCode := fmt.Sprintf(`// 02 - Route & URL Helpers (runs offline in Go WASM playground)
package main

import (
	"fmt"

	"%s/wayfinder"
%s)

func main() {
	wayfinder.SetURLDefaults(map[string]any{"locale": "en"})

	// List endpoint: %s %s
	listURL := %s
	fmt.Println("List URL:", listURL)

	// Detail endpoint: %s %s
	detailRoute := %s
	fmt.Println("Detail route:", detailRoute.Method, detailRoute.URL)
	fmt.Println("Detail URL:", %s)
}
`, modPath, routesImps.renderLines(),
		sample.List.Method, sample.List.TemplateURL,
		goURLExpr(listRef, rListAlias, sample.List, `&wayfinder.QueryOptions{Query: map[string]any{"page": 2, "limit": 20}}`),
		sample.Detail.Method, sample.Detail.TemplateURL,
		goRouteDefExpr(detailRef, rDetailAlias, sample.Detail, "nil"),
		goURLExpr(detailRef, rDetailAlias, sample.Detail, "nil"))

	// 03_http_requests.go
	httpImps := newGoImportSet()
	hListAlias := httpImps.add(listRef)
	hDetailAlias := httpImps.add(detailRef)
	hCreateAlias := httpImps.add(createRef)
	hUpdateAlias := httpImps.add(updateRef)
	hDeleteAlias := httpImps.add(deleteRef)

	httpCode := fmt.Sprintf(`// 03 - Reading & Mutating Data (GET, POST, PUT/PATCH, DELETE)
// Set Base URL in the Console toolbar (or WAYFINDER_BASE_URL env var) to your running Goravel server.
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"%s/wayfinder"
%s)

func main() {
	ctx := context.Background()
	baseURL := os.Getenv("WAYFINDER_BASE_URL")
	if baseURL == "" {
		baseURL = "http://localhost:3000"
	}
	client := wayfinder.NewClient(baseURL, nil)

	// 1. GET list: %s %s
	list, err := wayfinder.Do[any](ctx, %s, nil, wayfinder.WithClient(client))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("List:", list)

	// 2. GET detail: %s %s
	detail, err := wayfinder.Do[any](ctx, %s, nil, wayfinder.WithClient(client))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("Detail:", detail)

	// 3. %s create: %s
	payload := map[string]any{"title": "Hello Wayfinder"}
	created, err := wayfinder.Do[any](ctx, %s, payload, wayfinder.WithClient(client))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("Created:", created)

	// 4. %s update: %s
	updated, err := wayfinder.Do[any](ctx, %s, map[string]any{"title": "Updated"}, wayfinder.WithClient(client))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("Updated:", updated)

	// 5. %s delete: %s
	if _, err := wayfinder.Do[any](ctx, %s, nil, wayfinder.WithClient(client)); err != nil {
		log.Fatal(err)
	}
	fmt.Println("Deleted successfully")
}
`, modPath, httpImps.renderLines(),
		sample.List.Method, sample.List.TemplateURL,
		goRouteDefExpr(listRef, hListAlias, sample.List, `&wayfinder.QueryOptions{Query: map[string]any{"page": 1}}`),
		sample.Detail.Method, sample.Detail.TemplateURL,
		goRouteDefExpr(detailRef, hDetailAlias, sample.Detail, "nil"),
		sample.Create.Method, sample.Create.TemplateURL,
		goRouteDefExpr(createRef, hCreateAlias, sample.Create, "nil"),
		sample.Update.Method, sample.Update.TemplateURL,
		goRouteDefExpr(updateRef, hUpdateAlias, sample.Update, "nil"),
		sample.Delete.Method, sample.Delete.TemplateURL,
		goRouteDefExpr(deleteRef, hDeleteAlias, sample.Delete, "nil"))

	// 04_error_handling.go
	errImps := newGoImportSet()
	eCreateAlias := errImps.add(createRef)

	errCode := fmt.Sprintf(`// 04 - Error Handling: inspecting *wayfinder.HTTPError & 422 validation errors
// Set Base URL in the Console toolbar (or WAYFINDER_BASE_URL env var) to your running Goravel server.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"%s/wayfinder"
%s)

func main() {
	ctx := context.Background()
	baseURL := os.Getenv("WAYFINDER_BASE_URL")
	if baseURL == "" {
		baseURL = "http://localhost:3000"
	}
	client := wayfinder.NewClient(baseURL, nil)

	_, err := wayfinder.Do[any](ctx, %s, map[string]any{}, wayfinder.WithClient(client))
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
`, modPath, errImps.renderLines(), goRouteDefExpr(createRef, eCreateAlias, sample.Create, "nil"))

	// 05_context_and_middleware.go
	extraImps := newGoImportSet()
	xListAlias := extraImps.add(listRef)

	extraCode := fmt.Sprintf(`// 05 - Context Timeouts & Custom http.RoundTripper
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"time"

	"%s/wayfinder"
%s)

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

	_, err := wayfinder.Do[any](ctx, %s, nil, wayfinder.WithClient(client))
	fmt.Println("Completed with context timeout, err:", err)
}
`, modPath, extraImps.renderLines(), goRouteDefExpr(listRef, xListAlias, sample.List, "nil"))

	return []Example{
		makeExample("quickstart", "01_quickstart.go", "Quickstart & Client Setup", "Create a `wayfinder.Client` with a base URL, custom `http.Client` timeout, and default headers.", "go", quickstart, true),
		makeExample("routes-urls", "02_routes_and_urls.go", "Route & URL Helpers", "Build URLs and `RouteDefinition` values using generated controller action helpers (runs offline in Go WASM).", "go", routesCode, true),
		makeExample("http-requests", "03_http_requests.go", "Reading & Mutating Data (GET / POST / PUT / DELETE)", "Execute `GET`, `POST`, `PUT`/`PATCH`, and `DELETE` requests using generated route helpers and `wayfinder.Do`.", "go", httpCode, false),
		makeExample("error-handling", "04_error_handling.go", "Error Handling & 422 Validation", "Use `errors.As` to inspect `*wayfinder.HTTPError` status codes and validation errors.", "go", errCode, false),
		makeExample("context-middleware", "05_context_and_middleware.go", "Context Timeouts & Custom RoundTripper", "Propagate `context.WithTimeout` and inject dynamic auth headers via `http.RoundTripper`.", "go", extraCode, false),
	}
}

func splitWordsIdent(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	var words []string
	var cur []rune
	runes := []rune(s)
	for i, r := range runes {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			if len(cur) > 0 {
				words = append(words, string(cur))
				cur = nil
			}
			continue
		}
		if len(cur) > 0 && unicode.IsUpper(r) {
			prev := cur[len(cur)-1]
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
				words = append(words, string(cur))
				cur = nil
			}
		}
		cur = append(cur, r)
	}
	if len(cur) > 0 {
		words = append(words, string(cur))
	}
	return words
}

func goExportedName(s string) string {
	words := splitWordsIdent(s)
	if len(words) == 0 {
		return "Item"
	}
	var b strings.Builder
	for _, w := range words {
		runes := []rune(w)
		b.WriteRune(unicode.ToUpper(runes[0]))
		b.WriteString(string(runes[1:]))
	}
	out := b.String()
	if unicode.IsDigit(rune(out[0])) {
		return "N" + out
	}
	return out
}

func goSnakeCase(s string) string {
	words := splitWordsIdent(s)
	if len(words) == 0 {
		return "item"
	}
	for i, w := range words {
		words[i] = strings.ToLower(w)
	}
	return strings.Join(words, "_")
}

func sanitizeGoPkgIdent(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if out == "" {
		return "actions"
	}
	if out[0] >= '0' && out[0] <= '9' {
		return "p" + out
	}
	return out
}

func sanitizeGoRelPath(rel string) string {
	var parts []string
	for _, seg := range strings.Split(filepath.ToSlash(rel), "/") {
		seg = strings.TrimSpace(seg)
		if seg == "" || seg == "." {
			continue
		}
		parts = append(parts, sanitizeGoPkgIdent(seg))
	}
	return strings.Join(parts, "/")
}
