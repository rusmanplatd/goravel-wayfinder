package kotlin

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/kotlinshared"
)

type kotlinEndpointSpec struct {
	MethodName string
	Route      *ir.Route
}

func appendUniqueKotlinEndpoint(list []kotlinEndpointSpec, ep kotlinEndpointSpec) []kotlinEndpointSpec {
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

func retrofitAnnotationForMethod(httpMethod string) string {
	switch strings.ToLower(httpMethod) {
	case "post":
		return "@POST"
	case "put":
		return "@PUT"
	case "patch":
		return "@PATCH"
	case "delete":
		return "@DELETE"
	case "head":
		return "@HEAD"
	case "options":
		return "@OPTIONS"
	default:
		return "@GET"
	}
}

func retrofitPathTemplate(templateURL string) string {
	// Retrofit @GET/@POST paths use relative paths without leading "/" (or full URL) and no "?" in {param?}.
	p := strings.TrimPrefix(templateURL, "/")
	p = strings.ReplaceAll(p, "?}", "}")
	return p
}

func generateKotlinActions(
	kotlinSrcRoot string,
	basePkg string,
	routes []*ir.Route,
	typePkgMap kotlinshared.TypePkgMap,
) ([]string, int, error) {
	type groupKey struct {
		pkgPath    string
		controller string
	}
	groups := make(map[groupKey][]kotlinEndpointSpec)
	var keys []groupKey
	count := 0

	for _, r := range routes {
		if r.Handler == nil {
			continue
		}
		ctrl := r.Handler.Controller
		if ctrl == "" {
			ctrl = kotlinshared.ToPascalCase(filepath.Base(r.Handler.PackagePath)) + "Actions"
		} else {
			ctrl = kotlinshared.ToPascalCase(ctrl)
		}
		gk := groupKey{pkgPath: r.Handler.PackagePath, controller: ctrl}
		if _, exists := groups[gk]; !exists {
			keys = append(keys, gk)
		}
		ep := kotlinEndpointSpec{
			MethodName: kotlinshared.ToCamelCase(r.Handler.OriginalMethod),
			Route:      r,
		}
		groups[gk] = appendUniqueKotlinEndpoint(groups[gk], ep)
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
		ktPkg := kotlinshared.SubPackageForRelDir(basePkg, "actions", gk.pkgPath)
		dir := filepath.Join(kotlinSrcRoot, kotlinshared.PackageToDir(ktPkg))

		apiFile := filepath.Join(dir, gk.controller+"Api.kt")
		apiContent := renderKotlinRetrofitInterface(ktPkg, basePkg, gk.controller, groups[gk], typePkgMap)
		if err := target.WriteFileWithDirs(apiFile, apiContent); err != nil {
			return nil, 0, err
		}
		files = append(files, apiFile)

		ctrlFile := filepath.Join(dir, gk.controller+".kt")
		ctrlContent := renderKotlinControllerWrapper(ktPkg, basePkg, gk.controller, groups[gk], typePkgMap)
		if err := target.WriteFileWithDirs(ctrlFile, ctrlContent); err != nil {
			return nil, 0, err
		}
		files = append(files, ctrlFile)
	}

	sort.Strings(files)
	return files, count, nil
}

func generateKotlinNamedRoutes(
	kotlinSrcRoot string,
	basePkg string,
	routes []*ir.Route,
	typePkgMap kotlinshared.TypePkgMap,
) ([]string, int, error) {
	groups := make(map[string][]kotlinEndpointSpec)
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
		ep := kotlinEndpointSpec{
			MethodName: kotlinshared.ToCamelCase(clean[len(clean)-1]),
			Route:      r,
		}
		groups[groupPath] = appendUniqueKotlinEndpoint(groups[groupPath], ep)
		count++
	}

	if count == 0 {
		return nil, 0, nil
	}

	sort.Strings(groupKeys)
	var files []string
	for _, gp := range groupKeys {
		ktPkg := kotlinshared.SubPackageForRelDir(basePkg, "routes", gp)
		className := "Routes"
		if gp != "" {
			className = kotlinshared.ToPascalCase(filepath.Base(gp)) + "Routes"
		}
		dir := filepath.Join(kotlinSrcRoot, kotlinshared.PackageToDir(ktPkg))

		apiFile := filepath.Join(dir, className+"Api.kt")
		apiContent := renderKotlinRetrofitInterface(ktPkg, basePkg, className, groups[gp], typePkgMap)
		if err := target.WriteFileWithDirs(apiFile, apiContent); err != nil {
			return nil, 0, err
		}
		files = append(files, apiFile)

		wrapperFile := filepath.Join(dir, className+".kt")
		wrapperContent := renderKotlinControllerWrapper(ktPkg, basePkg, className, groups[gp], typePkgMap)
		if err := target.WriteFileWithDirs(wrapperFile, wrapperContent); err != nil {
			return nil, 0, err
		}
		files = append(files, wrapperFile)
	}

	sort.Strings(files)
	return files, count, nil
}

func renderKotlinRetrofitInterface(
	ktPkg string,
	basePkg string,
	className string,
	endpoints []kotlinEndpointSpec,
	typePkgMap kotlinshared.TypePkgMap,
) string {
	reg := kotlinshared.NewImportRegistry(ktPkg, typePkgMap)
	retrofitImports := make(map[string]bool)
	var methods []string

	for _, ep := range endpoints {
		r := ep.Route
		method := r.DefaultMethod()
		ann := retrofitAnnotationForMethod(method)
		retrofitImports["retrofit2.http."+strings.TrimPrefix(ann, "@")] = true
		retrofitImports["retrofit2.http.QueryMap"] = true

		var params []string
		for _, p := range r.Parameters {
			retrofitImports["retrofit2.http.Path"] = true
			pName := kotlinshared.ToCamelCase(p.Name)
			params = append(params, fmt.Sprintf("@Path(%q) %s: String", p.OriginalName, pName))
		}
		if r.HasMutatingMethod() {
			retrofitImports["retrofit2.http.Body"] = true
			bodyType := "JsonElement?"
			if r.RequestTypeIR != nil {
				bodyType = kotlinshared.FormatKotlinType(r.RequestTypeIR, reg)
			} else {
				reg.NeedJsonElem = true
			}
			params = append(params, fmt.Sprintf("@Body body: %s = null", bodyType))
		}
		params = append(params, "@QueryMap query: Map<String, String> = emptyMap()")

		retType := "JsonElement"
		if r.ResponseTypeIR != nil {
			retType = kotlinshared.FormatKotlinType(r.ResponseTypeIR, reg)
		} else {
			reg.NeedJsonElem = true
		}

		// Strip default value on @Body if it's non-nullable
		if r.HasMutatingMethod() && r.RequestTypeIR != nil && !strings.HasSuffix(kotlinshared.FormatKotlinType(r.RequestTypeIR, reg), "?") {
			for i, pm := range params {
				if strings.HasPrefix(pm, "@Body ") {
					params[i] = strings.TrimSuffix(pm, " = null")
				}
			}
		}

		var mb strings.Builder
		mb.WriteString(fmt.Sprintf("    %s(%q)\n", ann, retrofitPathTemplate(r.TemplateURL)))
		mb.WriteString(fmt.Sprintf("    suspend fun %s(\n", ep.MethodName))
		for _, pm := range params {
			mb.WriteString(fmt.Sprintf("        %s,\n", pm))
		}
		mb.WriteString(fmt.Sprintf("    ): %s\n", retType))
		methods = append(methods, mb.String())
	}

	extra := make([]string, 0, len(retrofitImports))
	for imp := range retrofitImports {
		extra = append(extra, imp)
	}

	var b strings.Builder
	b.WriteString(kotlinshared.GeneratedFileHeader)
	b.WriteString(fmt.Sprintf("package %s\n\n", ktPkg))
	if imps := reg.RenderImports(extra...); imps != "" {
		b.WriteString(imps)
		b.WriteString("\n")
	}
	b.WriteString(fmt.Sprintf("interface %sApi {\n", className))
	b.WriteString(strings.Join(methods, "\n"))
	b.WriteString("}\n")
	return b.String()
}

func renderKotlinControllerWrapper(
	ktPkg string,
	basePkg string,
	className string,
	endpoints []kotlinEndpointSpec,
	typePkgMap kotlinshared.TypePkgMap,
) string {
	reg := kotlinshared.NewImportRegistry(ktPkg, typePkgMap)
	wfImports := []string{
		basePkg + ".wayfinder.HttpMethod",
		basePkg + ".wayfinder.RouteDefinition",
		basePkg + ".wayfinder.RouteQueryOptions",
		basePkg + ".wayfinder.WayfinderClient",
		basePkg + ".wayfinder.WayfinderHttp",
		basePkg + ".wayfinder.buildQueryMap",
		basePkg + ".wayfinder.buildRouteUrl",
	}

	var members []string
	for _, ep := range endpoints {
		r := ep.Route
		cleanMethod := strings.Trim(ep.MethodName, "`")
		urlMethod := cleanMethod + "Url"
		routeMethod := cleanMethod + "Route"
		httpEnum := "HttpMethod." + strings.ToUpper(r.DefaultMethod())

		// Build URL & Route params
		var urlParams []string
		var paramMapEntries []string
		var apiCallArgs []string
		for _, p := range r.Parameters {
			pName := kotlinshared.ToCamelCase(p.Name)
			if p.Optional {
				urlParams = append(urlParams, fmt.Sprintf("%s: Any? = null", pName))
				apiCallArgs = append(apiCallArgs, fmt.Sprintf("%s?.toString() ?: \"\"", pName))
			} else {
				urlParams = append(urlParams, fmt.Sprintf("%s: Any", pName))
				apiCallArgs = append(apiCallArgs, fmt.Sprintf("%s.toString()", pName))
			}
			paramMapEntries = append(paramMapEntries, fmt.Sprintf("%q to %s", p.OriginalName, pName))
		}
		urlParamsWithOpts := append(append([]string(nil), urlParams...), "options: RouteQueryOptions? = null")

		mapExpr := "emptyMap()"
		if len(paramMapEntries) > 0 {
			mapExpr = "mapOf(" + strings.Join(paramMapEntries, ", ") + ")"
		}

		// Build suspend request params
		var reqParams []string
		reqParams = append(reqParams, urlParams...)
		if r.HasMutatingMethod() {
			if r.RequestTypeIR != nil {
				reqType := kotlinshared.FormatKotlinType(r.RequestTypeIR, reg)
				if strings.HasSuffix(reqType, "?") {
					reqParams = append(reqParams, fmt.Sprintf("body: %s = null", reqType))
				} else {
					reqParams = append(reqParams, fmt.Sprintf("body: %s", reqType))
				}
			} else {
				reg.NeedJsonElem = true
				reqParams = append(reqParams, "body: JsonElement? = null")
			}
			apiCallArgs = append(apiCallArgs, "body")
		}
		reqParams = append(reqParams, "options: RouteQueryOptions? = null")
		reqParams = append(reqParams, "client: WayfinderClient = WayfinderHttp.instance")
		apiCallArgs = append(apiCallArgs, "buildQueryMap(options)")

		retType := "JsonElement"
		if r.ResponseTypeIR != nil {
			retType = kotlinshared.FormatKotlinType(r.ResponseTypeIR, reg)
		} else {
			reg.NeedJsonElem = true
		}

		var mb strings.Builder
		mb.WriteString(fmt.Sprintf("    fun %s(%s): String =\n", urlMethod, strings.Join(urlParamsWithOpts, ", ")))
		mb.WriteString(fmt.Sprintf("        buildRouteUrl(%q, %s, options)\n\n", r.TemplateURL, mapExpr))

		var forwardURLArgs []string
		for _, p := range r.Parameters {
			forwardURLArgs = append(forwardURLArgs, kotlinshared.ToCamelCase(p.Name))
		}
		forwardURLArgs = append(forwardURLArgs, "options")
		mb.WriteString(fmt.Sprintf("    fun %s(%s): RouteDefinition =\n", routeMethod, strings.Join(urlParamsWithOpts, ", ")))
		mb.WriteString(fmt.Sprintf("        RouteDefinition(url = %s(%s), method = %s)\n\n", urlMethod, strings.Join(forwardURLArgs, ", "), httpEnum))

		mb.WriteString(fmt.Sprintf("    suspend fun %s(\n", ep.MethodName))
		for _, pm := range reqParams {
			mb.WriteString(fmt.Sprintf("        %s,\n", pm))
		}
		mb.WriteString(fmt.Sprintf("    ): %s = client.execute {\n", retType))
		mb.WriteString(fmt.Sprintf("        client.create(%sApi::class.java).%s(%s)\n", className, ep.MethodName, strings.Join(apiCallArgs, ", ")))
		mb.WriteString("    }\n")

		members = append(members, mb.String())
	}

	var b strings.Builder
	b.WriteString(kotlinshared.GeneratedFileHeader)
	b.WriteString(fmt.Sprintf("package %s\n\n", ktPkg))
	if imps := reg.RenderImports(wfImports...); imps != "" {
		b.WriteString(imps)
		b.WriteString("\n")
	}
	b.WriteString(fmt.Sprintf("object %s {\n", className))
	b.WriteString(strings.Join(members, "\n"))
	b.WriteString("}\n")
	return b.String()
}
