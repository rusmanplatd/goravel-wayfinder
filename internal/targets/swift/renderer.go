package swift

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

type swiftEndpointSpec struct {
	MemberName string
	TypeName   string
	Route      *ir.Route
}

func appendUniqueSwiftEndpoint(list []swiftEndpointSpec, ep swiftEndpointSpec) []swiftEndpointSpec {
	used := make(map[string]bool, len(list))
	for _, existing := range list {
		used[existing.MemberName] = true
	}
	if !used[ep.MemberName] {
		return append(list, ep)
	}
	for i := 2; ; i++ {
		cand := fmt.Sprintf("%s%d", ep.MemberName, i)
		if !used[cand] {
			ep.MemberName = cand
			ep.TypeName = fmt.Sprintf("%s%d", ep.TypeName, i)
			return append(list, ep)
		}
	}
}

func generateSwiftActions(
	actionsDir string,
	routes []*ir.Route,
	syms *swiftSymbolTable,
) ([]string, int, error) {
	type groupKey struct {
		pkgPath    string
		controller string
	}
	groups := make(map[groupKey][]swiftEndpointSpec)
	var keys []groupKey
	count := 0

	for _, r := range routes {
		if r.Handler == nil {
			continue
		}
		ctrl := r.Handler.Controller
		if ctrl == "" {
			ctrl = toSwiftPascalCase(filepath.Base(r.Handler.PackagePath)) + "Actions"
		} else {
			ctrl = toSwiftPascalCase(ctrl)
		}
		gk := groupKey{pkgPath: r.Handler.PackagePath, controller: ctrl}
		if _, exists := groups[gk]; !exists {
			keys = append(keys, gk)
		}
		ep := swiftEndpointSpec{
			MemberName: toSwiftCamelCase(r.Handler.OriginalMethod),
			TypeName:   toSwiftPascalCase(r.Handler.OriginalMethod) + "Endpoint",
			Route:      r,
		}
		groups[gk] = appendUniqueSwiftEndpoint(groups[gk], ep)
		count++
	}

	if count == 0 {
		return nil, 0, nil
	}

	sort.Slice(keys, func(i, j int) bool {
		if keys[i].pkgPath != keys[j].pkgPath {
			return keys[i].pkgPath < keys[j].pkgPath
		}
		return keys[i].controller < keys[j].controller
	})

	// Disambiguate controller enum names across packages in the single Swift module.
	ctrlCounts := make(map[string]int)
	for _, gk := range keys {
		ctrlCounts[gk.controller]++
	}
	usedCtrlNames := make(map[string]bool)

	var files []string
	for _, gk := range keys {
		enumName := gk.controller
		if ctrlCounts[enumName] > 1 {
			enumName = swiftPrefixFromRelDir(gk.pkgPath) + enumName
		}
		for i := 2; usedCtrlNames[enumName]; i++ {
			enumName = fmt.Sprintf("%s%d", enumName, i)
		}
		usedCtrlNames[enumName] = true

		subDir := swiftFolderForRelDir(gk.pkgPath)
		filePath := filepath.Join(actionsDir, subDir, enumName+".swift")
		content := renderSwiftNamespaceFile(enumName, groups[gk], syms)
		if err := target.WriteFileWithDirs(filePath, content); err != nil {
			return nil, 0, err
		}
		files = append(files, filePath)
	}

	sort.Strings(files)
	return files, count, nil
}

func generateSwiftNamedRoutes(
	routesDir string,
	routes []*ir.Route,
	syms *swiftSymbolTable,
) ([]string, int, error) {
	groups := make(map[string][]swiftEndpointSpec)
	var groupKeys []string
	count := 0

	for _, r := range routes {
		if r.Name == "" {
			continue
		}
		parts := strings.Split(r.Name, ".")
		var clean []string
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p != "" {
				clean = append(clean, p)
			}
		}
		if len(clean) == 0 {
			continue
		}
		groupPath := ""
		if len(clean) > 1 {
			groupPath = strings.Join(clean[:len(clean)-1], "/")
		}
		if _, exists := groups[groupPath]; !exists {
			groupKeys = append(groupKeys, groupPath)
		}
		leaf := clean[len(clean)-1]
		ep := swiftEndpointSpec{
			MemberName: toSwiftCamelCase(leaf),
			TypeName:   toSwiftPascalCase(leaf) + "RouteEndpoint",
			Route:      r,
		}
		groups[groupPath] = appendUniqueSwiftEndpoint(groups[groupPath], ep)
		count++
	}

	if count == 0 {
		return nil, 0, nil
	}

	sort.Strings(groupKeys)
	usedRouteEnums := make(map[string]bool)
	var files []string
	for _, gp := range groupKeys {
		enumName := "RootRoutes"
		if gp != "" {
			enumName = swiftPrefixFromRelDir(gp) + "Routes"
		}
		for i := 2; usedRouteEnums[enumName]; i++ {
			enumName = fmt.Sprintf("%s%d", enumName, i)
		}
		usedRouteEnums[enumName] = true

		subDir := swiftFolderForRelDir(gp)
		filePath := filepath.Join(routesDir, subDir, enumName+".swift")
		content := renderSwiftNamespaceFile(enumName, groups[gp], syms)
		if err := target.WriteFileWithDirs(filePath, content); err != nil {
			return nil, 0, err
		}
		files = append(files, filePath)
	}

	sort.Strings(files)
	return files, count, nil
}

func renderSwiftNamespaceFile(
	namespaceName string,
	endpoints []swiftEndpointSpec,
	syms *swiftSymbolTable,
) string {
	var b strings.Builder
	b.WriteString(generatedFileHeader)
	b.WriteString("import Foundation\n\n")
	b.WriteString(fmt.Sprintf("public enum %s {\n", namespaceName))

	for i, ep := range endpoints {
		if i > 0 {
			b.WriteString("\n")
		}
		r := ep.Route
		httpCase := "." + strings.ToLower(r.DefaultMethod())

		var urlParams []string
		var paramDictEntries []string
		var forwardArgs []string

		for _, p := range r.Parameters {
			pName := toSwiftCamelCase(p.Name)
			cleanPName := strings.Trim(pName, "`")
			if p.Optional {
				urlParams = append(urlParams, fmt.Sprintf("%s: (any CustomStringConvertible)? = nil", pName))
				paramDictEntries = append(paramDictEntries, fmt.Sprintf("%q: %s.map { String(describing: $0) }", p.OriginalName, pName))
			} else {
				urlParams = append(urlParams, fmt.Sprintf("%s: any CustomStringConvertible", pName))
				paramDictEntries = append(paramDictEntries, fmt.Sprintf("%q: String(describing: %s)", p.OriginalName, pName))
			}
			forwardArgs = append(forwardArgs, fmt.Sprintf("%s: %s", cleanPName, pName))
		}

		urlParamsWithQuery := append(append([]string(nil), urlParams...), "query: RouteQueryOptions? = nil")
		forwardWithQuery := append(append([]string(nil), forwardArgs...), "query: query")
		dictExpr := "[:]"
		if len(paramDictEntries) > 0 {
			dictExpr = "[" + strings.Join(paramDictEntries, ", ") + "]"
		}

		var reqParams []string
		reqParams = append(reqParams, urlParams...)
		hasBody := r.HasMutatingMethod()
		if hasBody {
			bodyType := "AnyCodable"
			if r.RequestTypeIR != nil {
				bodyType = formatSwiftType(r.RequestTypeIR, syms)
			}
			if strings.HasSuffix(bodyType, "?") {
				reqParams = append(reqParams, fmt.Sprintf("body: %s = nil", bodyType))
			} else {
				reqParams = append(reqParams, fmt.Sprintf("body: %s", bodyType))
			}
		}
		reqParams = append(reqParams, "query: RouteQueryOptions? = nil")
		reqParams = append(reqParams, "headers: [String: String] = [:]")
		reqParams = append(reqParams, "client: WayfinderClient = WayfinderHTTP.default")

		respType := "AnyCodable"
		if r.ResponseTypeIR != nil {
			respType = formatSwiftType(r.ResponseTypeIR, syms)
		}

		b.WriteString(fmt.Sprintf("    public static let %s = %s()\n\n", ep.MemberName, ep.TypeName))
		b.WriteString(fmt.Sprintf("    public struct %s: Sendable {\n", ep.TypeName))
		b.WriteString("        public init() {}\n\n")
		b.WriteString(fmt.Sprintf("        public func url(%s) -> String {\n", strings.Join(urlParamsWithQuery, ", ")))
		b.WriteString(fmt.Sprintf("            buildRouteURL(template: %q, params: %s, options: query)\n", r.TemplateURL, dictExpr))
		b.WriteString("        }\n\n")
		b.WriteString(fmt.Sprintf("        public func route(%s) -> RouteDefinition {\n", strings.Join(urlParamsWithQuery, ", ")))
		b.WriteString(fmt.Sprintf("            RouteDefinition(url: url(%s), method: %s)\n", strings.Join(forwardWithQuery, ", "), httpCase))
		b.WriteString("        }\n\n")
		b.WriteString(fmt.Sprintf("        public func request(\n            %s\n        ) async throws -> %s {\n", strings.Join(reqParams, ",\n            "), respType))
		if hasBody {
			b.WriteString(fmt.Sprintf("            try await client.request(route(%s), body: body, headers: headers)\n", strings.Join(forwardWithQuery, ", ")))
		} else {
			b.WriteString(fmt.Sprintf("            try await client.request(route(%s), headers: headers)\n", strings.Join(forwardWithQuery, ", ")))
		}
		b.WriteString("        }\n")
		b.WriteString("    }\n")
	}

	b.WriteString("}\n")
	return b.String()
}
