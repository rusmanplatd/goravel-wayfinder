package wayfinder

import (
	"reflect"
	"slices"
	"strings"

	contractshttp "github.com/goravel/framework/contracts/http"
)

// Route is a normalized representation of a Goravel HTTP route ready for code generation.
type Route struct {
	Domain         string
	Path           string
	TemplateURL    string
	Methods        []string
	Name           string
	Handler        *ParsedHandler
	Parameters     []Parameter
	RequestType    *EndpointTypeRef
	ResponseType   *EndpointTypeRef
	RequestTypeIR  *TypeExpr
	ResponseTypeIR *TypeExpr
}

// DefaultMethod returns the primary HTTP method for this route (the first in Methods).
func (r *Route) DefaultMethod() string {
	if len(r.Methods) == 0 {
		return "get"
	}
	return r.Methods[0]
}

// HasOptionalParameters reports whether any route parameter is optional.
func (r *Route) HasOptionalParameters() bool {
	for _, p := range r.Parameters {
		if p.Optional {
			return true
		}
	}
	return false
}

// AllParametersOptional reports whether all route parameters are optional (and at least one exists).
func (r *Route) AllParametersOptional() bool {
	if len(r.Parameters) == 0 {
		return false
	}
	for _, p := range r.Parameters {
		if !p.Optional {
			return false
		}
	}
	return true
}

// HasMutatingMethod reports whether the route handles a method that typically carries a request body.
func (r *Route) HasMutatingMethod() bool {
	for _, m := range r.Methods {
		switch m {
		case "post", "put", "patch", "delete":
			return true
		}
	}
	return false
}

var (
	staticMethods = map[string]bool{
		contractshttp.MethodStatic:     true,
		contractshttp.MethodStaticFile: true,
		contractshttp.MethodStaticFS:   true,
	}
	allHTTPMethods = []string{"get", "head", "post", "put", "patch", "delete", "options"}
)

type resourceActionSpec struct {
	methodSuffix string
	httpMethod   string
	pathSuffix   string
	nameSuffix   string
}

var resourceActions = []resourceActionSpec{
	{methodSuffix: "Index", httpMethod: contractshttp.MethodGet + "|" + contractshttp.MethodHead, pathSuffix: "", nameSuffix: "index"},
	{methodSuffix: "Store", httpMethod: contractshttp.MethodPost, pathSuffix: "", nameSuffix: "store"},
	{methodSuffix: "Show", httpMethod: contractshttp.MethodGet + "|" + contractshttp.MethodHead, pathSuffix: "/{id}", nameSuffix: "show"},
	{methodSuffix: "Update", httpMethod: contractshttp.MethodPut + "|" + contractshttp.MethodPatch, pathSuffix: "/{id}", nameSuffix: "update"},
	{methodSuffix: "Destroy", httpMethod: contractshttp.MethodDelete, pathSuffix: "/{id}", nameSuffix: "destroy"},
}

// NormalizeRoutes converts Goravel router infos into normalized, merged Wayfinder routes.
func NormalizeRoutes(infos []contractshttp.Info, modulePrefix string, ignorePrefixes, ignoreRoutes []string) []*Route {
	expanded := make([]contractshttp.Info, 0, len(infos))
	for _, info := range infos {
		if staticMethods[strings.ToUpper(strings.TrimSpace(info.Method))] {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(info.Method), contractshttp.MethodResource) {
			expanded = append(expanded, expandResource(info)...)
			continue
		}
		expanded = append(expanded, info)
	}

	var result []*Route
	byKey := make(map[string]*Route)

	for _, info := range expanded {
		normPath := normalizePath(info.Path)
		if shouldIgnorePath(normPath, ignorePrefixes) {
			continue
		}
		if shouldIgnoreRouteName(info.Name, ignoreRoutes) {
			continue
		}

		methods := normalizeMethods(info.Method)
		if len(methods) == 0 {
			continue
		}

		domain := extractInfoDomain(info)
		templateURL, params := ExtractParameters(domain, normPath)
		handler := ParseHandler(info.Handler, modulePrefix)

		// Merge key: routes with same domain, template URL, handler, and name merge their methods.
		handlerKey := ""
		if handler != nil {
			handlerKey = handler.Raw
		}
		mergeKey := domain + "|" + templateURL + "|" + handlerKey + "|" + info.Name

		if existing, ok := byKey[mergeKey]; ok {
			existing.Methods = mergeMethods(existing.Methods, methods)
			continue
		}

		r := &Route{
			Domain:      domain,
			Path:        normPath,
			TemplateURL: templateURL,
			Methods:     methods,
			Name:        strings.TrimSpace(info.Name),
			Handler:     handler,
			Parameters:  params,
		}
		byKey[mergeKey] = r
		result = append(result, r)
	}

	return result
}

func expandResource(info contractshttp.Info) []contractshttp.Info {
	basePath := normalizePath(info.Path)
	baseHandler := strings.TrimSpace(info.Handler)
	baseName := strings.TrimSpace(info.Name)

	out := make([]contractshttp.Info, 0, len(resourceActions))
	for _, spec := range resourceActions {
		p := basePath
		if spec.pathSuffix != "" {
			if p == "/" {
				p = spec.pathSuffix
			} else {
				p = p + spec.pathSuffix
			}
		}

		handler := ""
		if baseHandler != "" {
			handler = baseHandler + "." + spec.methodSuffix
		}

		name := ""
		if baseName != "" {
			name = baseName + "." + spec.nameSuffix
		}

		clone := info
		clone.Method = spec.httpMethod
		clone.Path = p
		clone.Handler = handler
		clone.Name = name
		out = append(out, clone)
	}
	return out
}

// extractInfoDomain reads the optional Domain field from contractshttp.Info when present
// in newer Goravel framework versions, while remaining compatible with v1.16.x.
func extractInfoDomain(info contractshttp.Info) string {
	v := reflect.ValueOf(info)
	if f := v.FieldByName("Domain"); f.IsValid() && f.Kind() == reflect.String {
		return strings.TrimSpace(f.String())
	}
	return ""
}

func normalizeMethods(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if strings.EqualFold(raw, contractshttp.MethodAny) {
		return slices.Clone(allHTTPMethods)
	}

	parts := strings.Split(raw, "|")
	var methods []string
	for _, part := range parts {
		m := strings.ToLower(strings.TrimSpace(part))
		if m == "" {
			continue
		}
		if !slices.Contains(methods, m) {
			methods = append(methods, m)
		}
	}
	return methods
}

func mergeMethods(existing, added []string) []string {
	out := slices.Clone(existing)
	for _, m := range added {
		if !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	return out
}

func shouldIgnorePath(path string, prefixes []string) bool {
	for _, prefix := range prefixes {
		p := strings.TrimSpace(prefix)
		if p == "" {
			continue
		}
		if !strings.HasPrefix(p, "/") {
			p = "/" + p
		}
		if path == p || strings.HasPrefix(path, strings.TrimRight(p, "/")+"/") {
			return true
		}
	}
	return false
}

func shouldIgnoreRouteName(name string, patterns []string) bool {
	if name == "" {
		return false
	}
	for _, pat := range patterns {
		pat = strings.TrimSpace(pat)
		if pat == "" {
			continue
		}
		if strings.HasSuffix(pat, "*") {
			if strings.HasPrefix(name, strings.TrimSuffix(pat, "*")) {
				return true
			}
		} else if name == pat {
			return true
		}
	}
	return false
}
