package spring

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/javashared"
)

type springEndpointSpec struct {
	MethodName string
	Route      *ir.Route
}

func appendUniqueEndpoint(list []springEndpointSpec, ep springEndpointSpec) []springEndpointSpec {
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

func generateSpringActions(
	javaSrcRoot string,
	basePkg string,
	routes []*ir.Route,
	typePkgMap javashared.TypePkgMap,
) ([]string, int, error) {
	type groupKey struct {
		pkgPath    string
		controller string
	}
	groups := make(map[groupKey][]springEndpointSpec)
	var keys []groupKey
	count := 0

	for _, r := range routes {
		if r.Handler == nil {
			continue
		}
		ctrl := r.Handler.Controller
		if ctrl == "" {
			ctrl = javashared.ToPascalCase(filepath.Base(r.Handler.PackagePath)) + "Actions"
		} else {
			ctrl = javashared.ToPascalCase(ctrl)
		}
		gk := groupKey{pkgPath: r.Handler.PackagePath, controller: ctrl}
		if _, exists := groups[gk]; !exists {
			keys = append(keys, gk)
		}
		ep := springEndpointSpec{
			MethodName: javashared.ToCamelCase(r.Handler.OriginalMethod),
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
		javaPkg := javashared.SubPackageForRelDir(basePkg, "actions", gk.pkgPath)
		filePath := filepath.Join(javaSrcRoot, javashared.PackageToDir(javaPkg), gk.controller+".java")
		content := renderSpringClassFile(javaPkg, basePkg, gk.controller, groups[gk], typePkgMap)
		if err := target.WriteFileWithDirs(filePath, content); err != nil {
			return nil, 0, err
		}
		files = append(files, filePath)
	}

	sort.Strings(files)
	return files, count, nil
}

func generateSpringNamedRoutes(
	javaSrcRoot string,
	basePkg string,
	routes []*ir.Route,
	typePkgMap javashared.TypePkgMap,
) ([]string, int, error) {
	groups := make(map[string][]springEndpointSpec)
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
		ep := springEndpointSpec{
			MethodName: javashared.ToCamelCase(clean[len(clean)-1]),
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
		javaPkg := javashared.SubPackageForRelDir(basePkg, "routes", gp)
		className := "Routes"
		if gp != "" {
			className = javashared.ToPascalCase(filepath.Base(gp)) + "Routes"
		}
		filePath := filepath.Join(javaSrcRoot, javashared.PackageToDir(javaPkg), className+".java")
		content := renderSpringClassFile(javaPkg, basePkg, className, groups[gp], typePkgMap)
		if err := target.WriteFileWithDirs(filePath, content); err != nil {
			return nil, 0, err
		}
		files = append(files, filePath)
	}

	sort.Strings(files)
	return files, count, nil
}

func renderSpringClassFile(
	javaPkg string,
	basePkg string,
	className string,
	endpoints []springEndpointSpec,
	typePkgMap javashared.TypePkgMap,
) string {
	reg := javashared.NewImportRegistry(javaPkg, typePkgMap)
	reg.AddImport(basePkg + ".wayfinder.HttpMethod")
	reg.AddImport(basePkg + ".wayfinder.RouteDefinition")
	reg.AddImport(basePkg + ".wayfinder.RouteQueryOptions")
	reg.AddImport(basePkg + ".wayfinder.WayfinderClient")
	reg.AddImport(basePkg + ".wayfinder.WayfinderHttp")
	reg.AddImport(basePkg + ".wayfinder.WayfinderUrlBuilder")
	reg.AddImport("java.util.LinkedHashMap")
	reg.AddImport("java.util.Map")

	var methods []string
	for _, ep := range endpoints {
		r := ep.Route
		httpEnum := "HttpMethod." + strings.ToUpper(r.DefaultMethod())
		urlMethod := ep.MethodName + "Url"
		routeMethod := ep.MethodName + "Route"

		var pathParams []string
		var pathArgs []string
		var putLines []string
		for _, p := range r.Parameters {
			pName := javashared.ToCamelCase(p.Name)
			pathParams = append(pathParams, fmt.Sprintf("Object %s", pName))
			pathArgs = append(pathArgs, pName)
			putLines = append(putLines, fmt.Sprintf("        params.put(%q, %s);", p.OriginalName, pName))
		}

		urlSigNoOpts := strings.Join(pathParams, ", ")
		urlSigWithOpts := strings.Join(append(append([]string(nil), pathParams...), "RouteQueryOptions options"), ", ")
		forwardNoOpts := strings.Join(append(append([]string(nil), pathArgs...), "null"), ", ")
		forwardWithOpts := strings.Join(append(append([]string(nil), pathArgs...), "options"), ", ")

		var mb strings.Builder
		mb.WriteString(fmt.Sprintf("    public static String %s(%s) {\n", urlMethod, urlSigNoOpts))
		mb.WriteString(fmt.Sprintf("        return %s(%s);\n", urlMethod, forwardNoOpts))
		mb.WriteString("    }\n\n")

		mb.WriteString(fmt.Sprintf("    public static String %s(%s) {\n", urlMethod, urlSigWithOpts))
		if len(putLines) > 0 {
			mb.WriteString("        Map<String, Object> params = new LinkedHashMap<>();\n")
			mb.WriteString(strings.Join(putLines, "\n") + "\n")
			mb.WriteString(fmt.Sprintf("        return WayfinderUrlBuilder.buildRouteUrl(%q, params, options);\n", r.TemplateURL))
		} else {
			mb.WriteString(fmt.Sprintf("        return WayfinderUrlBuilder.buildRouteUrl(%q, null, options);\n", r.TemplateURL))
		}
		mb.WriteString("    }\n\n")

		mb.WriteString(fmt.Sprintf("    public static RouteDefinition %s(%s) {\n", routeMethod, urlSigNoOpts))
		mb.WriteString(fmt.Sprintf("        return %s(%s);\n", routeMethod, forwardNoOpts))
		mb.WriteString("    }\n\n")

		mb.WriteString(fmt.Sprintf("    public static RouteDefinition %s(%s) {\n", routeMethod, urlSigWithOpts))
		mb.WriteString(fmt.Sprintf("        return new RouteDefinition(%s(%s), %s);\n", urlMethod, forwardWithOpts, httpEnum))
		mb.WriteString("    }\n\n")

		var reqShortParams []string
		var reqShortForward []string
		reqShortParams = append(reqShortParams, pathParams...)
		reqShortForward = append(reqShortForward, pathArgs...)

		bodyArg := "null"
		if r.HasMutatingMethod() {
			bodyType := "Object"
			if r.RequestTypeIR != nil {
				bodyType = javashared.FormatJavaType(r.RequestTypeIR, reg)
			}
			reqShortParams = append(reqShortParams, fmt.Sprintf("%s body", bodyType))
			reqShortForward = append(reqShortForward, "body")
			bodyArg = "body"
		}

		reqWithOptsParams := append(append([]string(nil), reqShortParams...), "RouteQueryOptions options")
		reqFullStaticParams := append(append([]string(nil), reqWithOptsParams...), "WayfinderClient client")
		reqInstanceForward := append(append([]string(nil), reqShortForward...), "null")
		reqStaticForward := append(append([]string(nil), reqShortForward...), "null", "WayfinderHttp.getInstance()")
		reqInstanceToStatic := append(append([]string(nil), reqShortForward...), "options", "this.client")

		respType := "Object"
		decodeArg := "Object.class"
		if r.ResponseTypeIR != nil {
			respType = javashared.FormatJavaType(r.ResponseTypeIR, reg)
			if javashared.IsParameterizedType(r.ResponseTypeIR) {
				ptr := reg.AddImport("org.springframework.core.ParameterizedTypeReference")
				decodeArg = fmt.Sprintf("new %s<%s>() {}", ptr, respType)
			} else {
				decodeArg = respType + ".class"
			}
		}

		// Instance methods for Spring DI (e.g. new PostController(wayfinderClient))
		mb.WriteString(fmt.Sprintf("    public %s %s(%s) {\n", respType, ep.MethodName, strings.Join(reqShortParams, ", ")))
		mb.WriteString(fmt.Sprintf("        return %s(%s);\n", ep.MethodName, strings.Join(reqInstanceForward, ", ")))
		mb.WriteString("    }\n\n")

		mb.WriteString(fmt.Sprintf("    public %s %s(%s) {\n", respType, ep.MethodName, strings.Join(reqWithOptsParams, ", ")))
		mb.WriteString(fmt.Sprintf("        return %s(%s);\n", ep.MethodName, strings.Join(reqInstanceToStatic, ", ")))
		mb.WriteString("    }\n\n")

		// Static methods using WayfinderHttp default or explicit client
		mb.WriteString(fmt.Sprintf("    public static %s %s(%s) {\n", respType, ep.MethodName, strings.Join(reqFullStaticParams, ", ")))
		mb.WriteString("        WayfinderClient resolved = client != null ? client : WayfinderHttp.getInstance();\n")
		mb.WriteString(fmt.Sprintf("        return resolved.execute(%s(%s), %s, %s, null);\n", routeMethod, forwardWithOpts, bodyArg, decodeArg))
		mb.WriteString("    }\n\n")

		mb.WriteString(fmt.Sprintf("    public static %s %sDefault(%s) {\n", respType, ep.MethodName, strings.Join(reqShortParams, ", ")))
		mb.WriteString(fmt.Sprintf("        return %s(%s);\n", ep.MethodName, strings.Join(reqStaticForward, ", ")))
		mb.WriteString("    }\n")

		methods = append(methods, mb.String())
	}

	var out strings.Builder
	out.WriteString(javashared.GeneratedFileHeader)
	out.WriteString(fmt.Sprintf("package %s;\n\n", javaPkg))
	if imps := reg.RenderImports(); imps != "" {
		out.WriteString(imps)
		out.WriteString("\n")
	}
	out.WriteString(fmt.Sprintf("public class %s {\n", className))
	out.WriteString("    private final WayfinderClient client;\n\n")
	out.WriteString(fmt.Sprintf("    public %s() {\n", className))
	out.WriteString("        this(WayfinderHttp.getInstance());\n")
	out.WriteString("    }\n\n")
	out.WriteString(fmt.Sprintf("    public %s(WayfinderClient client) {\n", className))
	out.WriteString("        this.client = client != null ? client : WayfinderHttp.getInstance();\n")
	out.WriteString("    }\n\n")
	out.WriteString(strings.Join(methods, "\n"))
	out.WriteString("}\n")
	return out.String()
}
