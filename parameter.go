package wayfinder

import (
	"regexp"
	"strings"
)

// Parameter describes a single domain or path parameter extracted from a route.
type Parameter struct {
	// Name is the sanitized JS/TS identifier for this parameter (e.g. "id", "post").
	Name string
	// OriginalName is the raw parameter name as written in the route (e.g. "id").
	OriginalName string
	// Placeholder is the token used in the normalized URI template (e.g. "{id}", "{id?}").
	Placeholder string
	// Optional indicates whether the parameter may be omitted (e.g. "{id?}").
	Optional bool
	// Wildcard indicates a catch-all wildcard parameter (e.g. "*any").
	Wildcard bool
	// IsDomain indicates the parameter came from the route's Domain rather than Path.
	IsDomain bool
}

var (
	braceParamRegex    = regexp.MustCompile(`\{([^{}?]+)(\?)?\}`)
	colonSegmentRegex  = regexp.MustCompile(`^:([A-Za-z0-9_]+)(\?)?$`)
	wildcardParamRegex = regexp.MustCompile(`^\*([A-Za-z0-9_]+)$`)
)

// ExtractParameters extracts parameters from both domain and path, returning:
//   - normalizedTemplate: the URL template (protocol-relative "//domain/path" if domain != "", else "/path")
//   - params: ordered list of extracted parameters (domain params first, then path params; deduplicated by Name)
func ExtractParameters(domain, rawPath string) (string, []Parameter) {
	var (
		params   []Parameter
		seen     = make(map[string]int)
		addParam = func(p Parameter) {
			if idx, exists := seen[p.Name]; exists {
				// Path parameter wins over domain parameter with the same name.
				if !p.IsDomain && params[idx].IsDomain {
					params[idx] = p
				}
				return
			}
			seen[p.Name] = len(params)
			params = append(params, p)
		}
	)

	normalizedDomain := strings.TrimSpace(domain)
	if normalizedDomain != "" {
		matches := braceParamRegex.FindAllStringSubmatch(normalizedDomain, -1)
		for _, m := range matches {
			orig := m[1]
			optional := m[2] == "?"
			placeholder := "{" + orig + "}"
			if optional {
				placeholder = "{" + orig + "?}"
			}
			addParam(Parameter{
				Name:         SanitizeParamName(orig),
				OriginalName: orig,
				Placeholder:  placeholder,
				Optional:     optional,
				IsDomain:     true,
			})
		}
	}

	normalizedPath := normalizePath(rawPath)
	segments := strings.Split(normalizedPath, "/")
	for i, seg := range segments {
		if seg == "" {
			continue
		}

		// Handle wildcard segment: *any -> {any}
		if wm := wildcardParamRegex.FindStringSubmatch(seg); len(wm) == 2 {
			orig := wm[1]
			placeholder := "{" + orig + "}"
			segments[i] = placeholder
			addParam(Parameter{
				Name:         SanitizeParamName(orig),
				OriginalName: orig,
				Placeholder:  placeholder,
				Wildcard:     true,
			})
			continue
		}

		// Handle Gin-style :param or :param? -> {param} / {param?}
		if cm := colonSegmentRegex.FindStringSubmatch(seg); len(cm) == 3 {
			orig := cm[1]
			optional := cm[2] == "?"
			placeholder := "{" + orig + "}"
			if optional {
				placeholder = "{" + orig + "?}"
			}
			segments[i] = placeholder
			addParam(Parameter{
				Name:         SanitizeParamName(orig),
				OriginalName: orig,
				Placeholder:  placeholder,
				Optional:     optional,
			})
			continue
		}

		// Handle brace parameters inside segment: {id}, {id?}, prefix-{id}-suffix
		matches := braceParamRegex.FindAllStringSubmatch(seg, -1)
		for _, m := range matches {
			orig := m[1]
			optional := m[2] == "?"
			placeholder := "{" + orig + "}"
			if optional {
				placeholder = "{" + orig + "?}"
			}
			addParam(Parameter{
				Name:         SanitizeParamName(orig),
				OriginalName: orig,
				Placeholder:  placeholder,
				Optional:     optional,
			})
		}
	}

	normalizedPath = strings.Join(segments, "/")
	if !strings.HasPrefix(normalizedPath, "/") {
		normalizedPath = "/" + normalizedPath
	}

	template := normalizedPath
	if normalizedDomain != "" {
		template = "//" + normalizedDomain + normalizedPath
	}

	return template, params
}

func normalizePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" || p == "/" {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	// Collapse duplicate slashes.
	for strings.Contains(p, "//") {
		p = strings.ReplaceAll(p, "//", "/")
	}
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
	}
	return p
}
