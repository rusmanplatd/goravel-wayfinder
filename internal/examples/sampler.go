package examples

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
)

// BuildSampleContext deterministically selects representative routes, types, and generated files
// from Input, synthesizing clean fallbacks when matching routes or types are absent.
func BuildSampleContext(in Input) SampleContext {
	sortedRoutes := sortRoutesDeterministically(in.Routes)
	ctx := SampleContext{
		HasRealRoutes: len(sortedRoutes) > 0,
	}

	// Index relative generated files by category for accurate import paths.
	for _, absOrRel := range in.GeneratedFiles {
		rel := absOrRel
		if in.OutputPath != "" {
			if r, err := filepath.Rel(in.OutputPath, absOrRel); err == nil && !strings.HasPrefix(r, "..") {
				rel = r
			}
		}
		rel = filepath.ToSlash(rel)
		lower := strings.ToLower(rel)
		switch {
		case strings.HasPrefix(lower, "schemas/") || strings.Contains(lower, "/schemas/"):
			ctx.SchemaFiles = append(ctx.SchemaFiles, rel)
		case strings.HasPrefix(lower, "actions/") || strings.Contains(lower, "/actions/"):
			ctx.ActionFiles = append(ctx.ActionFiles, rel)
		case strings.HasPrefix(lower, "routes/") || strings.Contains(lower, "/routes/"):
			ctx.RouteFiles = append(ctx.RouteFiles, rel)
		case strings.HasPrefix(lower, "types/") || strings.Contains(lower, "/types/") ||
			strings.HasPrefix(lower, "models/") || strings.Contains(lower, "/models/"):
			ctx.TypeFiles = append(ctx.TypeFiles, rel)
		}
	}
	sort.Strings(ctx.ActionFiles)
	sort.Strings(ctx.RouteFiles)
	sort.Strings(ctx.TypeFiles)
	sort.Strings(ctx.SchemaFiles)

	// Select representative scanned model / FormRequest names.
	for _, pkg := range in.ScannedPkgs {
		if pkg == nil {
			continue
		}
		names := make([]string, 0, len(pkg.Types))
		for name := range pkg.Types {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			st := pkg.Types[name]
			if st == nil || !st.IsStruct {
				continue
			}
			if st.IsFormRequest && ctx.SampleRequest == "" {
				ctx.SampleRequest = st.Name
			} else if !st.IsFormRequest && ctx.SampleModel == "" {
				ctx.SampleModel = st.Name
			}
		}
	}

	// Pick representative routes for each role.
	if r := pickListRoute(sortedRoutes); r != nil {
		ctx.List = toSampleRoute(r, "GET")
	} else {
		ctx.List = fallbackListRoute()
	}

	if r := pickDetailRoute(sortedRoutes); r != nil {
		ctx.Detail = toSampleRoute(r, "GET")
	} else {
		ctx.Detail = fallbackDetailRoute()
	}

	if r := pickMethodRoute(sortedRoutes, []string{"post"}); r != nil {
		ctx.Create = toSampleRoute(r, "POST")
	} else {
		ctx.Create = fallbackCreateRoute()
	}

	if r := pickMethodRoute(sortedRoutes, []string{"put", "patch"}); r != nil {
		method := "PUT"
		if hasMethod(r, "patch") && !hasMethod(r, "put") {
			method = "PATCH"
		}
		ctx.Update = toSampleRoute(r, method)
	} else {
		ctx.Update = fallbackUpdateRoute()
	}

	if r := pickMethodRoute(sortedRoutes, []string{"delete"}); r != nil {
		ctx.Delete = toSampleRoute(r, "DELETE")
	} else {
		ctx.Delete = fallbackDeleteRoute()
	}

	if r := pickNamedRoute(sortedRoutes); r != nil {
		ctx.Named = toSampleRoute(r, strings.ToUpper(r.DefaultMethod()))
	} else {
		ctx.Named = fallbackNamedRoute()
	}

	return ctx
}

func sortRoutesDeterministically(routes []*ir.Route) []*ir.Route {
	out := make([]*ir.Route, 0, len(routes))
	for _, r := range routes {
		if r != nil {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].TemplateURL != out[j].TemplateURL {
			return out[i].TemplateURL < out[j].TemplateURL
		}
		if out[i].DefaultMethod() != out[j].DefaultMethod() {
			return out[i].DefaultMethod() < out[j].DefaultMethod()
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func hasMethod(r *ir.Route, target string) bool {
	for _, m := range r.Methods {
		if strings.EqualFold(m, target) {
			return true
		}
	}
	return false
}

func hasRequiredParams(r *ir.Route) bool {
	for _, p := range r.Parameters {
		if !p.Optional {
			return true
		}
	}
	return false
}

func pickListRoute(routes []*ir.Route) *ir.Route {
	var best *ir.Route
	bestScore := -1
	for _, r := range routes {
		if !hasMethod(r, "get") || hasRequiredParams(r) {
			continue
		}
		score := 0
		if r.Handler != nil && r.Handler.Controller != "" {
			score += 4
		}
		if r.ResponseType != nil || r.ResponseTypeIR != nil {
			score += 3
		}
		if r.Name != "" {
			score += 2
		}
		if strings.Contains(strings.ToLower(r.TemplateURL), "/api/") {
			score += 1
		}
		if score > bestScore {
			bestScore = score
			best = r
		}
	}
	return best
}

func pickDetailRoute(routes []*ir.Route) *ir.Route {
	var best *ir.Route
	bestScore := -1
	for _, r := range routes {
		if !hasMethod(r, "get") || len(r.Parameters) == 0 {
			continue
		}
		score := 0
		if len(r.Parameters) == 1 {
			score += 4
		}
		if r.Handler != nil && r.Handler.Controller != "" {
			score += 3
		}
		if r.ResponseType != nil || r.ResponseTypeIR != nil {
			score += 2
		}
		if r.Name != "" {
			score += 1
		}
		if score > bestScore {
			bestScore = score
			best = r
		}
	}
	return best
}

func pickMethodRoute(routes []*ir.Route, methods []string) *ir.Route {
	var best *ir.Route
	bestScore := -1
	for _, r := range routes {
		matched := false
		for _, m := range methods {
			if hasMethod(r, m) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		score := 0
		if r.Handler != nil && r.Handler.Controller != "" {
			score += 4
		}
		if r.RequestType != nil || r.RequestTypeIR != nil {
			score += 3
		}
		if r.ResponseType != nil || r.ResponseTypeIR != nil {
			score += 2
		}
		if len(r.Parameters) <= 1 {
			score += 1
		}
		if score > bestScore {
			bestScore = score
			best = r
		}
	}
	return best
}

func pickNamedRoute(routes []*ir.Route) *ir.Route {
	var best *ir.Route
	bestScore := -1
	for _, r := range routes {
		if strings.TrimSpace(r.Name) == "" {
			continue
		}
		score := 0
		if hasMethod(r, "get") {
			score += 3
		}
		if len(r.Parameters) <= 1 {
			score += 2
		}
		if strings.Contains(r.Name, ".") {
			score += 2
		}
		if score > bestScore {
			bestScore = score
			best = r
		}
	}
	return best
}

func toSampleRoute(r *ir.Route, method string) SampleRoute {
	sr := SampleRoute{
		Route:        r,
		Method:       strings.ToUpper(method),
		TemplateURL:  r.TemplateURL,
		Name:         r.Name,
		RequestType:  formatTypeRef(r.RequestType),
		ResponseType: formatTypeRef(r.ResponseType),
	}
	if r.Handler != nil {
		sr.Controller = r.Handler.Controller
		sr.ActionMethod = r.Handler.Method
		sr.PackagePath = r.Handler.PackagePath
	}

	sampleURL := r.TemplateURL
	for _, p := range r.Parameters {
		sp := sampleParamFor(p)
		sr.Params = append(sr.Params, sp)
		sampleURL = strings.ReplaceAll(sampleURL, "{"+p.Name+"}", sp.SampleValue)
		sampleURL = strings.ReplaceAll(sampleURL, "{"+p.Name+"?}", sp.SampleValue)
		sampleURL = strings.ReplaceAll(sampleURL, ":"+p.Name, sp.SampleValue)
		sampleURL = strings.ReplaceAll(sampleURL, "*"+p.Name, sp.SampleValue)
	}
	sr.SampleURL = sampleURL
	return sr
}

func sampleParamFor(p ir.Parameter) SampleParam {
	lower := strings.ToLower(p.Name)
	switch {
	case lower == "id" || strings.HasSuffix(lower, "_id") || strings.HasSuffix(lower, "id"):
		return SampleParam{Name: p.Name, SampleValue: "1", IsNumeric: true, Optional: p.Optional}
	case strings.Contains(lower, "slug"):
		return SampleParam{Name: p.Name, SampleValue: "hello-world", IsNumeric: false, Optional: p.Optional}
	case strings.Contains(lower, "uuid"):
		return SampleParam{Name: p.Name, SampleValue: "550e8400-e29b-41d4-a716-446655440000", IsNumeric: false, Optional: p.Optional}
	default:
		return SampleParam{Name: p.Name, SampleValue: "example", IsNumeric: false, Optional: p.Optional}
	}
}

func formatTypeRef(ref *ir.EndpointTypeRef) string {
	if ref == nil || len(ref.Parts) == 0 {
		return ""
	}
	var b strings.Builder
	for _, p := range ref.Parts {
		if p.TypeName != "" {
			b.WriteString(p.TypeName)
		} else {
			b.WriteString(p.Literal)
		}
	}
	return b.String()
}

func fallbackListRoute() SampleRoute {
	return SampleRoute{
		IsFallback:   true,
		Method:       "GET",
		TemplateURL:  "/api/posts",
		SampleURL:    "/api/posts",
		Name:         "posts.index",
		Controller:   "PostController",
		ActionMethod: "Index",
		PackagePath:  "app/http/controllers",
	}
}

func fallbackDetailRoute() SampleRoute {
	return SampleRoute{
		IsFallback:   true,
		Method:       "GET",
		TemplateURL:  "/api/posts/{id}",
		SampleURL:    "/api/posts/1",
		Name:         "posts.show",
		Controller:   "PostController",
		ActionMethod: "Show",
		PackagePath:  "app/http/controllers",
		Params:       []SampleParam{{Name: "id", SampleValue: "1", IsNumeric: true}},
	}
}

func fallbackCreateRoute() SampleRoute {
	return SampleRoute{
		IsFallback:   true,
		Method:       "POST",
		TemplateURL:  "/api/posts",
		SampleURL:    "/api/posts",
		Name:         "posts.store",
		Controller:   "PostController",
		ActionMethod: "Store",
		PackagePath:  "app/http/controllers",
	}
}

func fallbackUpdateRoute() SampleRoute {
	return SampleRoute{
		IsFallback:   true,
		Method:       "PUT",
		TemplateURL:  "/api/posts/{id}",
		SampleURL:    "/api/posts/1",
		Name:         "posts.update",
		Controller:   "PostController",
		ActionMethod: "Update",
		PackagePath:  "app/http/controllers",
		Params:       []SampleParam{{Name: "id", SampleValue: "1", IsNumeric: true}},
	}
}

func fallbackDeleteRoute() SampleRoute {
	return SampleRoute{
		IsFallback:   true,
		Method:       "DELETE",
		TemplateURL:  "/api/posts/{id}",
		SampleURL:    "/api/posts/1",
		Name:         "posts.destroy",
		Controller:   "PostController",
		ActionMethod: "Destroy",
		PackagePath:  "app/http/controllers",
		Params:       []SampleParam{{Name: "id", SampleValue: "1", IsNumeric: true}},
	}
}

func fallbackNamedRoute() SampleRoute {
	return fallbackDetailRoute()
}
