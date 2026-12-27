package ktor

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/kotlinshared"
)

type ktorEndpointSpec struct {
	MethodName string
	Route      *ir.Route
}

func appendUniqueEndpoint(list []ktorEndpointSpec, ep ktorEndpointSpec) []ktorEndpointSpec {
	used := make(map[string]bool, len(list))
	for _, existing := range list {
		used[existing.MethodName] = true
	}
	if !used[ep.MethodName] {
		return append(list, ep)
	}
	for i := 2; ; i++ {
		cand := fmt.Sprintf("%s%d", ep.MethodName, i)
		if !used[cand] {
			ep.MethodName = cand
			return append(list, ep)
		}
	}
}

func generateKtorActions(
	kotlinSrcRoot string,
	basePkg string,
	routes []*ir.Route,
	typePkgMap kotlinshared.TypePkgMap,
) ([]string, int, error) {
	type groupKey struct {
		pkgPath    string
		controller string
	}
	groups := make(map[groupKey][]ktorEndpointSpec)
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
		ep := ktorEndpointSpec{
			MethodName: kotlinshared.ToCamelCase(r.Handler.OriginalMethod),
			Route:      r,
		}
		groups[gk] = appendUniqueEndpoint(groups[gk], ep)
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
		filePath := filepath.Join(kotlinSrcRoot, kotlinshared.PackageToDir(ktPkg), gk.controller+".kt")
		content := renderKtorObjectFile(ktPkg, basePkg, gk.controller, groups[gk], typePkgMap)
		if err := target.WriteFileWithDirs(filePath, content); err != nil {
			return nil, 0, err
		}
		files = append(files, filePath)
	}

	sort.Strings(files)
	return files, count, nil
}

func generateKtorNamedRoutes(
	kotlinSrcRoot string,
	basePkg string,
	routes []*ir.Route,
	typePkgMap kotlinshared.TypePkgMap,
) ([]string, int, error) {
	groups := make(map[string][]ktorEndpointSpec)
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
		ep := ktorEndpointSpec{
			MethodName: kotlinshared.ToCamelCase(clean[len(clean)-1]),
			Route:      r,
		}
		groups[groupPath] = appendUniqueEndpoint(groups[groupPath], ep)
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
		filePath := filepath.Join(kotlinSrcRoot, kotlinshared.PackageToDir(ktPkg), className+".kt")
		content := renderKtorObjectFile(ktPkg, basePkg, className, groups[gp], typePkgMap)
		if err := target.WriteFileWithDirs(filePath, content); err != nil {
			return nil, 0, err
		}
		files = append(files, filePath)
	}

	sort.Strings(files)
	return files, count, nil
}

func renderKtorObjectFile(
	ktPkg string,
	basePkg string,
	className string,
	endpoints []ktorEndpointSpec,
	typePkgMap kotlinshared.TypePkgMap,
) string {
	reg := kotlinshared.NewImportRegistry(ktPkg, typePkgMap)
	wfImports := []string{
		basePkg + ".wayfinder.HttpMethod",
		basePkg + ".wayfinder.RouteDefinition",
		basePkg + ".wayfinder.RouteQueryOptions",
		basePkg + ".wayfinder.WayfinderClient",
		basePkg + ".wayfinder.WayfinderHttp",
		basePkg + ".wayfinder.buildRouteUrl",
	}

	var members []string
	for _, ep := range endpoints {
		r := ep.Route
		cleanMethod := strings.Trim(ep.MethodName, "`")
		urlMethod := cleanMethod + "Url"
		routeMethod := cleanMethod + "Route"
		httpEnum := "HttpMethod." + strings.ToUpper(r.DefaultMethod())

		var urlParams []string
		var paramMapEntries []string
		var forwardURLArgs []string
		for _, p := range r.Parameters {
			pName := kotlinshared.ToCamelCase(p.Name)
			if p.Optional {
				urlParams = append(urlParams, fmt.Sprintf("%s: Any? = null", pName))
			} else {
				urlParams = append(urlParams, fmt.Sprintf("%s: Any", pName))
			}
			paramMapEntries = append(paramMapEntries, fmt.Sprintf("%q to %s", p.OriginalName, pName))
			forwardURLArgs = append(forwardURLArgs, pName)
		}
		urlParamsWithOpts := append(append([]string(nil), urlParams...), "options: RouteQueryOptions? = null")
		forwardURLArgs = append(forwardURLArgs, "options")

		mapExpr := "emptyMap()"
		if len(paramMapEntries) > 0 {
			mapExpr = "mapOf(" + strings.Join(paramMapEntries, ", ") + ")"
		}

		var reqParams []string
		reqParams = append(reqParams, urlParams...)
		bodyArg := "null"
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
			bodyArg = "body"
		}
		reqParams = append(reqParams, "options: RouteQueryOptions? = null")
		reqParams = append(reqParams, "headers: Map<String, String> = emptyMap()")
		reqParams = append(reqParams, "client: WayfinderClient = WayfinderHttp.instance")

		retType := "JsonElement"
		if r.ResponseTypeIR != nil {
			retType = kotlinshared.FormatKotlinType(r.ResponseTypeIR, reg)
		} else {
			reg.NeedJsonElem = true
		}

		var mb strings.Builder
		mb.WriteString(fmt.Sprintf("    fun %s(%s): String =\n", urlMethod, strings.Join(urlParamsWithOpts, ", ")))
		mb.WriteString(fmt.Sprintf("        buildRouteUrl(%q, %s, options)\n\n", r.TemplateURL, mapExpr))

		mb.WriteString(fmt.Sprintf("    fun %s(%s): RouteDefinition =\n", routeMethod, strings.Join(urlParamsWithOpts, ", ")))
		mb.WriteString(fmt.Sprintf("        RouteDefinition(url = %s(%s), method = %s)\n\n", urlMethod, strings.Join(forwardURLArgs, ", "), httpEnum))

		mb.WriteString(fmt.Sprintf("    suspend fun %s(\n", ep.MethodName))
		for _, pm := range reqParams {
			mb.WriteString(fmt.Sprintf("        %s,\n", pm))
		}
		mb.WriteString(fmt.Sprintf("    ): %s = client.request(%s(%s), body = %s, headers = headers)\n", retType, routeMethod, strings.Join(forwardURLArgs, ", "), bodyArg))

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
