package golang

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

type goEndpointSpec struct {
	MethodName string
	Route      *ir.Route
}

func appendUniqueGoEndpoint(list []goEndpointSpec, ep goEndpointSpec) []goEndpointSpec {
	used := make(map[string]bool, len(list))
	for _, existing := range list {
		used[existing.MethodName] = true
	}
	if !used[ep.MethodName] {
		return append(list, ep)
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s%d", ep.MethodName, i)
		if !used[candidate] {
			ep.MethodName = candidate
			return append(list, ep)
		}
	}
}

func generateGoActions(
	outputPath string,
	modulePath string,
	routes []*ir.Route,
	typePkgMap goTypePkgMap,
) ([]string, int, error) {
	type groupKey struct {
		pkgPath    string
		controller string
	}
	groups := make(map[groupKey][]goEndpointSpec)
	var keys []groupKey
	count := 0

	for _, r := range routes {
		if r.Handler == nil {
			continue
		}
		ctrl := r.Handler.Controller
		if ctrl == "" {
			ctrl = toGoExportedName(filepath.Base(r.Handler.PackagePath)) + "Actions"
		} else {
			ctrl = toGoExportedName(ctrl)
		}
		gk := groupKey{pkgPath: r.Handler.PackagePath, controller: ctrl}
		if _, exists := groups[gk]; !exists {
			keys = append(keys, gk)
		}
		ep := goEndpointSpec{
			MethodName: toGoExportedName(r.Handler.OriginalMethod),
			Route:      r,
		}
		groups[gk] = appendUniqueGoEndpoint(groups[gk], ep)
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

	var files []string
	for _, gk := range keys {
		cleanRel := sanitizeGoRelDir(gk.pkgPath)
		relDir := "actions"
		if cleanRel != "" {
			relDir = "actions/" + cleanRel
		}
		pkgName := sanitizeGoPkgName(filepath.Base(relDir))
		importPath := modulePath + "/" + relDir
		filePath := filepath.Join(outputPath, filepath.FromSlash(relDir), toGoSnakeCase(gk.controller)+".go")

		content := renderGoEndpointFile(pkgName, importPath, modulePath, gk.controller, groups[gk], typePkgMap)
		if err := target.WriteFileWithDirs(filePath, content); err != nil {
			return nil, 0, err
		}
		files = append(files, filePath)
	}

	sort.Strings(files)
	return files, count, nil
}

func generateGoNamedRoutes(
	outputPath string,
	modulePath string,
	routes []*ir.Route,
	typePkgMap goTypePkgMap,
) ([]string, int, error) {
	groups := make(map[string][]goEndpointSpec)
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
		ep := goEndpointSpec{
			MethodName: toGoExportedName(clean[len(clean)-1]),
			Route:      r,
		}
		groups[groupPath] = appendUniqueGoEndpoint(groups[groupPath], ep)
		count++
	}

	if count == 0 {
		return nil, 0, nil
	}

	sort.Strings(groupKeys)
	var files []string
	for _, gp := range groupKeys {
		cleanRel := sanitizeGoRelDir(gp)
		relDir := "routes"
		if cleanRel != "" {
			relDir = "routes/" + cleanRel
		}
		pkgName := sanitizeGoPkgName(filepath.Base(relDir))
		importPath := modulePath + "/" + relDir
		filePath := filepath.Join(outputPath, filepath.FromSlash(relDir), "routes.go")

		// Named route package has its own directory, so functions don't need a controller prefix.
		content := renderGoEndpointFile(pkgName, importPath, modulePath, "", groups[gp], typePkgMap)
		if err := target.WriteFileWithDirs(filePath, content); err != nil {
			return nil, 0, err
		}
		files = append(files, filePath)
	}

	sort.Strings(files)
	return files, count, nil
}

func renderGoEndpointFile(
	pkgName string,
	currentImportPath string,
	modulePath string,
	prefix string,
	endpoints []goEndpointSpec,
	typePkgMap goTypePkgMap,
) string {
	reg := newGoImportRegistry(currentImportPath, typePkgMap)
	reg.addStd("context")
	wfAlias := reg.addExternal(modulePath+"/wayfinder", "wayfinder")

	var blocks []string
	for _, ep := range endpoints {
		r := ep.Route
		fnBase := ep.MethodName
		if prefix != "" {
			fnBase = prefix + ep.MethodName
		}

		var urlParams []string
		var paramArgs []string
		var paramMapLines []string
		for _, p := range r.Parameters {
			pName := toGoParamName(p.Name)
			urlParams = append(urlParams, fmt.Sprintf("%s any", pName))
			paramArgs = append(paramArgs, pName)
			paramMapLines = append(paramMapLines, fmt.Sprintf("%q: %s", p.OriginalName, pName))
		}
		urlSig := append(append([]string(nil), urlParams...), fmt.Sprintf("query *%s.QueryOptions", wfAlias))
		mapExpr := "nil"
		if len(paramMapLines) > 0 {
			mapExpr = "map[string]any{" + strings.Join(paramMapLines, ", ") + "}"
		}

		// URL helper
		var b strings.Builder
		b.WriteString(fmt.Sprintf("// %sURL builds the URL for %s %s.\n", fnBase, strings.ToUpper(r.DefaultMethod()), r.TemplateURL))
		b.WriteString(fmt.Sprintf("func %sURL(%s) string {\n", fnBase, strings.Join(urlSig, ", ")))
		b.WriteString(fmt.Sprintf("\treturn %s.BuildRouteURL(%q, %s, query)\n", wfAlias, r.TemplateURL, mapExpr))
		b.WriteString("}\n\n")

		// Route helper
		b.WriteString(fmt.Sprintf("// %sRoute builds the RouteDefinition for %s %s.\n", fnBase, strings.ToUpper(r.DefaultMethod()), r.TemplateURL))
		b.WriteString(fmt.Sprintf("func %sRoute(%s) %s.RouteDefinition {\n", fnBase, strings.Join(urlSig, ", "), wfAlias))
		forwardArgs := append(append([]string(nil), paramArgs...), "query")
		b.WriteString(fmt.Sprintf("\treturn %s.RouteDefinition{URL: %sURL(%s), Method: %q}\n", wfAlias, fnBase, strings.Join(forwardArgs, ", "), strings.ToUpper(r.DefaultMethod())))
		b.WriteString("}\n\n")

		// Request helper
		var reqSig []string
		reqSig = append(reqSig, "ctx context.Context")
		reqSig = append(reqSig, urlParams...)
		bodyArg := "nil"
		if r.HasMutatingMethod() {
			bodyType := "any"
			if r.RequestTypeIR != nil {
				bodyType = formatGoType(r.RequestTypeIR, reg)
			}
			reqSig = append(reqSig, fmt.Sprintf("body %s", bodyType))
			bodyArg = "body"
		}
		reqSig = append(reqSig, fmt.Sprintf("opts ...%s.RequestOption", wfAlias))

		respType := "any"
		if r.ResponseTypeIR != nil {
			respType = formatGoType(r.ResponseTypeIR, reg)
		}

		routeCallArgs := append(append([]string(nil), paramArgs...), "nil")
		b.WriteString(fmt.Sprintf("// %s executes %s %s using the configured Wayfinder net/http client.\n", fnBase, strings.ToUpper(r.DefaultMethod()), r.TemplateURL))
		b.WriteString(fmt.Sprintf("func %s(%s) (%s, error) {\n", fnBase, strings.Join(reqSig, ", "), respType))
		b.WriteString(fmt.Sprintf("\treturn %s.Do[%s](ctx, %sRoute(%s), %s, opts...)\n", wfAlias, respType, fnBase, strings.Join(routeCallArgs, ", "), bodyArg))
		b.WriteString("}\n")

		blocks = append(blocks, b.String())
	}

	var out strings.Builder
	out.WriteString(generatedFileHeader)
	out.WriteString(fmt.Sprintf("package %s\n\n", pkgName))
	out.WriteString(reg.renderImports())
	out.WriteString(strings.Join(blocks, "\n"))
	return out.String()
}
