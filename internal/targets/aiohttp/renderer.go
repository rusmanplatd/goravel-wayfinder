package aiohttp

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/pythonshared"
)

type pyEndpointSpec struct {
	FuncName string
	Route    *ir.Route
}

func appendUniqueEndpoint(list []pyEndpointSpec, ep pyEndpointSpec) []pyEndpointSpec {
	used := make(map[string]bool, len(list))
	for _, existing := range list {
		used[existing.FuncName] = true
	}
	if !used[ep.FuncName] {
		return append(list, ep)
	}
	for i := 2; ; i++ {
		cand := fmt.Sprintf("%s_%d", ep.FuncName, i)
		if !used[cand] {
			ep.FuncName = cand
			return append(list, ep)
		}
	}
}

func generateAiohttpActions(
	srcRoot string,
	basePkg string,
	routes []*ir.Route,
	typeModMap pythonshared.TypeModuleMap,
) ([]string, int, error) {
	type groupKey struct {
		pkgPath    string
		controller string
	}
	groups := make(map[groupKey][]pyEndpointSpec)
	var keys []groupKey
	count := 0

	for _, r := range routes {
		if r.Handler == nil {
			continue
		}
		ctrl := r.Handler.Controller
		if ctrl == "" {
			ctrl = pythonshared.ToPascalCase(filepath.Base(r.Handler.PackagePath)) + "Actions"
		} else {
			ctrl = pythonshared.ToPascalCase(ctrl)
		}
		gk := groupKey{pkgPath: r.Handler.PackagePath, controller: ctrl}
		if _, exists := groups[gk]; !exists {
			keys = append(keys, gk)
		}
		ep := pyEndpointSpec{
			FuncName: pythonshared.ToSnakeCase(r.Handler.OriginalMethod),
			Route:    r,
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
		pkgMod := pythonshared.ModulePathForRelDir(basePkg, "actions", gk.pkgPath)
		modName := pythonshared.SanitizeModuleSegment(gk.controller)
		fullMod := pkgMod + "." + modName
		filePath := filepath.Join(srcRoot, pythonshared.ModuleToDir(pkgMod), modName+".py")
		content := renderAiohttpModule(fullMod, basePkg, gk.controller, groups[gk], typeModMap)
		if err := target.WriteFileWithDirs(filePath, content); err != nil {
			return nil, 0, err
		}
		files = append(files, filePath)
	}

	sort.Strings(files)
	return files, count, nil
}

func generateAiohttpNamedRoutes(
	srcRoot string,
	basePkg string,
	routes []*ir.Route,
	typeModMap pythonshared.TypeModuleMap,
) ([]string, int, error) {
	groups := make(map[string][]pyEndpointSpec)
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
		ep := pyEndpointSpec{
			FuncName: pythonshared.ToSnakeCase(clean[len(clean)-1]),
			Route:    r,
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
		routeMod := pythonshared.ModulePathForRelDir(basePkg, "routes", gp)
		className := "Routes"
		if gp != "" {
			className = pythonshared.ToPascalCase(filepath.Base(gp)) + "Routes"
		}
		filePath := filepath.Join(srcRoot, pythonshared.ModuleToDir(routeMod), "__init__.py")
		content := renderAiohttpModule(routeMod, basePkg, className, groups[gp], typeModMap)
		if err := target.WriteFileWithDirs(filePath, content); err != nil {
			return nil, 0, err
		}
		files = append(files, filePath)
	}

	sort.Strings(files)
	return files, count, nil
}

func renderAiohttpModule(
	currentMod string,
	basePkg string,
	className string,
	endpoints []pyEndpointSpec,
	typeModMap pythonshared.TypeModuleMap,
) string {
	reg := pythonshared.NewImportRegistry(currentMod, typeModMap)
	reg.ReserveLocal(className)

	wfMod := basePkg + ".wayfinder"
	reg.AddImport("typing", "Any")
	reg.AddImport("typing", "Mapping")
	reg.AddImport(wfMod, "HttpMethod")
	reg.AddImport(wfMod, "RouteDefinition")
	reg.AddImport(wfMod, "RouteQueryOptions")
	reg.AddImport(wfMod, "WayfinderClient")
	reg.AddImport(wfMod, "build_route_url")
	reg.AddImport(wfMod, "wayfinder_http")

	var fnBlocks []string
	var classMethods []string
	var exports []string

	for _, ep := range endpoints {
		r := ep.Route
		urlFn := ep.FuncName + "_url"
		routeFn := ep.FuncName + "_route"
		execFn := ep.FuncName
		httpEnum := "HttpMethod." + strings.ToUpper(r.DefaultMethod())

		exports = append(exports, urlFn, routeFn, execFn)

		var posParams []string
		var posArgs []string
		var dictEntries []string
		usedParam := make(map[string]bool)
		for _, p := range r.Parameters {
			pName := pythonshared.ToSnakeCase(p.Name)
			for i := 2; usedParam[pName]; i++ {
				pName = fmt.Sprintf("%s_%d", pName, i)
			}
			usedParam[pName] = true
			if p.Optional {
				posParams = append(posParams, fmt.Sprintf("%s: Any = None", pName))
			} else {
				posParams = append(posParams, fmt.Sprintf("%s: Any", pName))
			}
			posArgs = append(posArgs, pName)
			dictEntries = append(dictEntries, fmt.Sprintf("%q: %s", p.OriginalName, pName))
		}

		// Sync URL helper
		urlSig := joinParams(posParams, []string{"options: RouteQueryOptions | None = None"})
		var fb strings.Builder
		fb.WriteString(fmt.Sprintf("def %s(%s) -> str:\n", urlFn, urlSig))
		if len(dictEntries) > 0 {
			fb.WriteString(fmt.Sprintf("    return build_route_url(%q, {%s}, options)\n", r.TemplateURL, strings.Join(dictEntries, ", ")))
		} else {
			fb.WriteString(fmt.Sprintf("    return build_route_url(%q, None, options)\n", r.TemplateURL))
		}
		fnBlocks = append(fnBlocks, fb.String())

		// Sync Route helper
		var rb strings.Builder
		rb.WriteString(fmt.Sprintf("def %s(%s) -> RouteDefinition:\n", routeFn, urlSig))
		rb.WriteString(fmt.Sprintf("    return RouteDefinition(url=%s(%s), method=%s)\n", urlFn, joinCallArgs(posArgs, []string{"options=options"}), httpEnum))
		fnBlocks = append(fnBlocks, rb.String())

		// Async execution helper
		var bodyKwParam string
		var bodyCallArg string
		if r.HasMutatingMethod() {
			bodyType := "Any"
			if r.RequestTypeIR != nil {
				bodyType = pythonshared.FormatPythonType(r.RequestTypeIR, reg) + " | Mapping[str, Any]"
			}
			bodyKwParam = fmt.Sprintf("body: %s | None = None", bodyType)
			bodyCallArg = "body=body"
		}

		respType := "Any"
		respTypeArg := "None"
		if r.ResponseTypeIR != nil {
			respType = pythonshared.FormatPythonType(r.ResponseTypeIR, reg)
			respTypeArg = respType
		}

		execKwParams := make([]string, 0, 4)
		classKwParams := make([]string, 0, 3)
		if bodyKwParam != "" {
			execKwParams = append(execKwParams, bodyKwParam)
			classKwParams = append(classKwParams, bodyKwParam)
		}
		execKwParams = append(execKwParams,
			"options: RouteQueryOptions | None = None",
			"headers: Mapping[str, str] | None = None",
			"client: WayfinderClient | None = None",
		)
		classKwParams = append(classKwParams,
			"options: RouteQueryOptions | None = None",
			"headers: Mapping[str, str] | None = None",
		)

		execSig := joinParams(posParams, execKwParams)
		var eb strings.Builder
		eb.WriteString(fmt.Sprintf("async def %s(%s) -> %s:\n", execFn, execSig, respType))
		eb.WriteString("    active_client = client if client is not None else wayfinder_http\n")
		eb.WriteString(fmt.Sprintf("    route = %s(%s)\n", routeFn, joinCallArgs(posArgs, []string{"options=options"})))
		if bodyCallArg != "" {
			eb.WriteString(fmt.Sprintf("    return await active_client.request(route, %s, headers=headers, response_type=%s)\n", bodyCallArg, respTypeArg))
		} else {
			eb.WriteString(fmt.Sprintf("    return await active_client.request(route, headers=headers, response_type=%s)\n", respTypeArg))
		}
		fnBlocks = append(fnBlocks, eb.String())

		// Bound class methods
		var cm strings.Builder
		cm.WriteString("    @staticmethod\n")
		cm.WriteString(fmt.Sprintf("    def %s(%s) -> str:\n", urlFn, urlSig))
		cm.WriteString(fmt.Sprintf("        return %s(%s)\n\n", urlFn, joinCallArgs(posArgs, []string{"options=options"})))

		cm.WriteString("    @staticmethod\n")
		cm.WriteString(fmt.Sprintf("    def %s(%s) -> RouteDefinition:\n", routeFn, urlSig))
		cm.WriteString(fmt.Sprintf("        return %s(%s)\n\n", routeFn, joinCallArgs(posArgs, []string{"options=options"})))

		classSig := joinMethodParams(posParams, classKwParams)
		classForwardKw := make([]string, 0, 4)
		if bodyCallArg != "" {
			classForwardKw = append(classForwardKw, bodyCallArg)
		}
		classForwardKw = append(classForwardKw, "options=options", "headers=headers", "client=self._client")
		cm.WriteString(fmt.Sprintf("    async def %s(%s) -> %s:\n", execFn, classSig, respType))
		cm.WriteString(fmt.Sprintf("        return await %s(%s)\n", execFn, joinCallArgs(posArgs, classForwardKw)))
		classMethods = append(classMethods, cm.String())
	}

	exports = append(exports, className)

	var out strings.Builder
	out.WriteString(pythonshared.GeneratedFileHeader)
	out.WriteString("from __future__ import annotations\n\n")
	if imps := reg.RenderImports(); imps != "" {
		out.WriteString(imps)
		out.WriteString("\n")
	}

	out.WriteString(strings.Join(fnBlocks, "\n\n"))
	out.WriteString("\n\n")

	out.WriteString(fmt.Sprintf("class %s:\n", className))
	out.WriteString("    def __init__(self, client: WayfinderClient | None = None) -> None:\n")
	out.WriteString("        self._client = client if client is not None else wayfinder_http\n\n")
	out.WriteString(strings.Join(classMethods, "\n"))

	out.WriteString("\n__all__ = [\n")
	for _, ex := range exports {
		out.WriteString(fmt.Sprintf("    %q,\n", ex))
	}
	out.WriteString("]\n")

	return out.String()
}

func joinParams(posParams, kwOnlyParams []string) string {
	var parts []string
	parts = append(parts, posParams...)
	if len(kwOnlyParams) > 0 {
		parts = append(parts, "*")
		parts = append(parts, kwOnlyParams...)
	}
	return strings.Join(parts, ", ")
}

func joinMethodParams(posParams, kwOnlyParams []string) string {
	parts := []string{"self"}
	parts = append(parts, posParams...)
	if len(kwOnlyParams) > 0 {
		parts = append(parts, "*")
		parts = append(parts, kwOnlyParams...)
	}
	return strings.Join(parts, ", ")
}

func joinCallArgs(posArgs, kwArgs []string) string {
	var parts []string
	parts = append(parts, posArgs...)
	parts = append(parts, kwArgs...)
	return strings.Join(parts, ", ")
}
