package dart

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

type dartEndpointSpec struct {
	MemberName string
	Route      *ir.Route
	DocComment string
}

type dartClassFileSpec struct {
	FilePath  string
	ClassName string
	Endpoints []dartEndpointSpec
}

func generateDartActions(
	actionsDir string,
	wayfinderRuntimePath string,
	httpRuntimePath string,
	routes []*ir.Route,
	pkgsByImport map[string]*ir.ScannedPackage,
	typeFileMap dartTypeFileMap,
) ([]string, int, error) {
	byFile := make(map[string]*dartClassFileSpec)
	count := 0

	for _, r := range routes {
		if r.Handler == nil {
			continue
		}

		var dirParts []string
		if r.Handler.PackagePath != "" {
			for _, seg := range strings.Split(r.Handler.PackagePath, "/") {
				seg = strings.TrimSpace(seg)
				if seg == "" {
					continue
				}
				dirParts = append(dirParts, toDartSnakeCase(seg))
			}
		}

		var fileName string
		var className string
		if r.Handler.Controller != "" {
			fileName = toDartSnakeCase(r.Handler.Controller) + ".dart"
			className = toDartPascalCase(r.Handler.Controller)
		} else {
			pkgBase := "actions"
			if len(dirParts) > 0 {
				pkgBase = dirParts[len(dirParts)-1]
			}
			fileName = pkgBase + "_actions.dart"
			className = toDartPascalCase(pkgBase) + "Actions"
		}

		filePath := filepath.Join(append([]string{actionsDir}, append(dirParts, fileName)...)...)
		spec, ok := byFile[filePath]
		if !ok {
			spec = &dartClassFileSpec{
				FilePath:  filePath,
				ClassName: className,
			}
			byFile[filePath] = spec
		}

		rawMethod := r.Handler.OriginalMethod
		if rawMethod == "" {
			rawMethod = r.Handler.Method
		}
		ep := dartEndpointSpec{
			MemberName: toDartCamelCase(rawMethod),
			Route:      r,
			DocComment: fmt.Sprintf("Handler: %s\nRoute: %s", r.Handler.Raw, r.TemplateURL),
		}
		spec.Endpoints = appendUniqueDartEndpoint(spec.Endpoints, ep)
		count++
	}

	if count == 0 {
		return nil, 0, nil
	}

	files, err := writeDartEndpointFiles(actionsDir, "actions.dart", wayfinderRuntimePath, httpRuntimePath, byFile, pkgsByImport, typeFileMap)
	if err != nil {
		return nil, 0, err
	}
	return files, count, nil
}

func generateDartNamedRoutes(
	routesDir string,
	wayfinderRuntimePath string,
	httpRuntimePath string,
	routes []*ir.Route,
	pkgsByImport map[string]*ir.ScannedPackage,
	typeFileMap dartTypeFileMap,
) ([]string, int, error) {
	byFile := make(map[string]*dartClassFileSpec)
	count := 0

	for _, r := range routes {
		if r.Name == "" {
			continue
		}

		rawParts := strings.Split(r.Name, ".")
		var cleanParts []string
		for _, p := range rawParts {
			p = strings.TrimSpace(p)
			if p != "" {
				cleanParts = append(cleanParts, p)
			}
		}
		if len(cleanParts) == 0 {
			continue
		}

		leafName := toDartCamelCase(cleanParts[len(cleanParts)-1])
		groupParts := cleanParts[:len(cleanParts)-1]

		var filePath string
		var className string
		if len(groupParts) == 0 {
			filePath = filepath.Join(routesDir, "root_routes.dart")
			className = "RootRoutes"
		} else {
			snakeGroups := make([]string, len(groupParts))
			pascalParts := make([]string, len(groupParts))
			for i, gp := range groupParts {
				snakeGroups[i] = toDartSnakeCase(gp)
				pascalParts[i] = toDartPascalCase(gp)
			}
			fileName := snakeGroups[len(snakeGroups)-1] + "_routes.dart"
			if len(snakeGroups) == 1 {
				filePath = filepath.Join(routesDir, fileName)
			} else {
				filePath = filepath.Join(append([]string{routesDir}, append(snakeGroups[:len(snakeGroups)-1], fileName)...)...)
			}
			className = strings.Join(pascalParts, "") + "Routes"
		}

		spec, ok := byFile[filePath]
		if !ok {
			spec = &dartClassFileSpec{
				FilePath:  filePath,
				ClassName: className,
			}
			byFile[filePath] = spec
		}

		doc := fmt.Sprintf("Route: %s", r.TemplateURL)
		if r.Handler != nil {
			doc = fmt.Sprintf("Handler: %s\nRoute: %s", r.Handler.Raw, r.TemplateURL)
		}
		ep := dartEndpointSpec{
			MemberName: leafName,
			Route:      r,
			DocComment: doc,
		}
		spec.Endpoints = appendUniqueDartEndpoint(spec.Endpoints, ep)
		count++
	}

	if count == 0 {
		return nil, 0, nil
	}

	files, err := writeDartEndpointFiles(routesDir, "routes.dart", wayfinderRuntimePath, httpRuntimePath, byFile, pkgsByImport, typeFileMap)
	if err != nil {
		return nil, 0, err
	}
	return files, count, nil
}

func writeDartEndpointFiles(
	baseDir string,
	barrelFileName string,
	wayfinderRuntimePath string,
	httpRuntimePath string,
	byFile map[string]*dartClassFileSpec,
	pkgsByImport map[string]*ir.ScannedPackage,
	typeFileMap dartTypeFileMap,
) ([]string, error) {
	filePaths := make([]string, 0, len(byFile))
	for fp := range byFile {
		filePaths = append(filePaths, fp)
	}
	sort.Strings(filePaths)

	var generatedFiles []string
	var barrel strings.Builder
	barrel.WriteString(generatedFileHeader)
	seenClasses := make(map[string]bool)

	for _, fp := range filePaths {
		spec := byFile[fp]
		content := renderDartClassFile(spec, wayfinderRuntimePath, httpRuntimePath, pkgsByImport, typeFileMap)
		if err := target.WriteFileWithDirs(fp, content); err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, fp)

		rel, err := filepath.Rel(baseDir, fp)
		if err != nil {
			rel = filepath.Base(fp)
		}
		rel = filepath.ToSlash(rel)
		if seenClasses[spec.ClassName] {
			barrel.WriteString(fmt.Sprintf("export '%s' hide %s;\n", rel, spec.ClassName))
		} else {
			seenClasses[spec.ClassName] = true
			barrel.WriteString(fmt.Sprintf("export '%s';\n", rel))
		}
	}

	barrelPath := filepath.Join(baseDir, barrelFileName)
	if err := target.WriteFileWithDirs(barrelPath, barrel.String()); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, barrelPath)

	sort.Strings(generatedFiles)
	return generatedFiles, nil
}

func renderDartClassFile(
	spec *dartClassFileSpec,
	wayfinderRuntimePath string,
	httpRuntimePath string,
	pkgsByImport map[string]*ir.ScannedPackage,
	typeFileMap dartTypeFileMap,
) string {
	reg := newDartImportRegistry(spec.FilePath, pkgsByImport, typeFileMap)
	reg.needDio = true

	sortedEndpoints := append([]dartEndpointSpec(nil), spec.Endpoints...)
	sort.Slice(sortedEndpoints, func(i, j int) bool {
		return sortedEndpoints[i].MemberName < sortedEndpoints[j].MemberName
	})

	var body strings.Builder

	// Container class exposing static endpoint instances.
	body.WriteString(fmt.Sprintf("abstract final class %s {\n", spec.ClassName))
	for _, ep := range sortedEndpoints {
		epClass := fmt.Sprintf("_%s%sEndpoint", spec.ClassName, toDartPascalCase(ep.MemberName))
		if ep.DocComment != "" {
			for _, line := range strings.Split(ep.DocComment, "\n") {
				body.WriteString("  /// " + line + "\n")
			}
		}
		body.WriteString(fmt.Sprintf("  static const %s %s = %s();\n", epClass, ep.MemberName, epClass))
	}
	body.WriteString("}\n")

	for _, ep := range sortedEndpoints {
		epClass := fmt.Sprintf("_%s%sEndpoint", spec.ClassName, toDartPascalCase(ep.MemberName))
		body.WriteString("\n")
		body.WriteString(renderDartEndpointClass(epClass, ep.Route, reg))
	}

	var out strings.Builder
	out.WriteString(generatedFileHeader)
	out.WriteString("\n")
	out.WriteString(reg.renderImports())
	out.WriteString(fmt.Sprintf("import '%s';\n", relativeDartImport(spec.FilePath, wayfinderRuntimePath)))
	out.WriteString(fmt.Sprintf("import '%s';\n", relativeDartImport(spec.FilePath, httpRuntimePath)))
	out.WriteString("\n")
	out.WriteString(body.String())

	return out.String()
}

func renderDartEndpointClass(className string, r *ir.Route, reg *dartImportRegistry) string {
	var b strings.Builder
	defaultMethod := r.DefaultMethod()

	b.WriteString(fmt.Sprintf("final class %s {\n", className))
	b.WriteString(fmt.Sprintf("  const %s();\n\n", className))
	b.WriteString(fmt.Sprintf("  static const String templateUrl = '%s';\n", escapeDartString(r.TemplateURL)))

	methodEnums := make([]string, len(r.Methods))
	for i, m := range r.Methods {
		methodEnums[i] = "HttpMethod." + m
	}
	b.WriteString(fmt.Sprintf("  static const List<HttpMethod> methods = <HttpMethod>[%s];\n", strings.Join(methodEnums, ", ")))

	if len(r.Parameters) > 0 {
		b.WriteString("  static const List<RouteParamSpec> params = <RouteParamSpec>[\n")
		for _, p := range r.Parameters {
			if p.Optional {
				b.WriteString(fmt.Sprintf("    RouteParamSpec(name: '%s', placeholder: '%s', optional: true),\n", escapeDartString(p.Name), escapeDartString(p.Placeholder)))
			} else {
				b.WriteString(fmt.Sprintf("    RouteParamSpec(name: '%s', placeholder: '%s'),\n", escapeDartString(p.Name), escapeDartString(p.Placeholder)))
			}
		}
		b.WriteString("  ];\n")
	}

	// Build parameter declarations & forwarding helpers.
	type dartParam struct {
		goName   string
		dartName string
		optional bool
	}
	dParams := make([]dartParam, len(r.Parameters))
	usedParamNames := map[string]bool{
		"query": true, "mergeQuery": true, "body": true,
		"client": true, "options": true, "cancelToken": true,
		"onSendProgress": true, "onReceiveProgress": true, "fromJson": true,
	}
	for i, p := range r.Parameters {
		dn := toDartCamelCase(p.Name)
		if usedParamNames[dn] {
			dn += "Param"
		}
		usedParamNames[dn] = true
		dParams[i] = dartParam{
			goName:   p.Name,
			dartName: dn,
			optional: p.Optional,
		}
	}

	buildUrlNamedSig := func() string {
		var parts []string
		for _, p := range dParams {
			if p.optional {
				parts = append(parts, fmt.Sprintf("Object? %s", p.dartName))
			} else {
				parts = append(parts, fmt.Sprintf("required Object %s", p.dartName))
			}
		}
		parts = append(parts, "Map<String, dynamic>? query", "Map<String, dynamic>? mergeQuery")
		return "{" + strings.Join(parts, ", ") + "}"
	}

	buildUrlForwardArgs := func() string {
		var parts []string
		for _, p := range dParams {
			parts = append(parts, fmt.Sprintf("%s: %s", p.dartName, p.dartName))
		}
		parts = append(parts, "query: query", "mergeQuery: mergeQuery")
		return strings.Join(parts, ", ")
	}

	// url(...)
	b.WriteString(fmt.Sprintf("\n  String url(%s) {\n", buildUrlNamedSig()))
	if len(dParams) == 0 {
		b.WriteString("    return buildRouteUrl(\n")
		b.WriteString("      templateUrl,\n")
		if r.Domain != "" {
			b.WriteString("      hasDomain: true,\n")
		}
		b.WriteString("      queryOptions: RouteQueryOptions(query: query, mergeQuery: mergeQuery),\n")
		b.WriteString("    );\n")
	} else {
		b.WriteString("    return buildRouteUrl(\n")
		b.WriteString("      templateUrl,\n")
		b.WriteString("      params: params,\n")
		b.WriteString("      args: <String, Object?>{\n")
		for _, p := range dParams {
			b.WriteString(fmt.Sprintf("        '%s': %s,\n", escapeDartString(p.goName), p.dartName))
		}
		b.WriteString("      },\n")
		if r.Domain != "" {
			b.WriteString("      hasDomain: true,\n")
		}
		b.WriteString("      queryOptions: RouteQueryOptions(query: query, mergeQuery: mergeQuery),\n")
		b.WriteString("    );\n")
	}
	b.WriteString("  }\n")

	// call(...) and route(...)
	b.WriteString(fmt.Sprintf("\n  RouteDefinition call(%s) {\n", buildUrlNamedSig()))
	b.WriteString(fmt.Sprintf("    return RouteDefinition(url: url(%s), method: HttpMethod.%s);\n", buildUrlForwardArgs(), defaultMethod))
	b.WriteString("  }\n")

	b.WriteString(fmt.Sprintf("\n  RouteDefinition route(%s) => call(%s);\n", buildUrlNamedSig(), buildUrlForwardArgs()))

	// Per-method RouteDefinition builders (e.g. putRoute / patchRoute / getRoute).
	for _, m := range r.Methods {
		methodHelperName := dartRouteMethodName(m)
		b.WriteString(fmt.Sprintf("\n  RouteDefinition %s(%s) {\n", methodHelperName, buildUrlNamedSig()))
		b.WriteString(fmt.Sprintf("    return RouteDefinition(url: url(%s), method: HttpMethod.%s);\n", buildUrlForwardArgs(), m))
		b.WriteString("  }\n")
	}

	// Dio request helper emitter.
	emitRequestMethod := func(fnName string, httpMethod string) {
		isMutating := httpMethod == "post" || httpMethod == "put" || httpMethod == "patch" || httpMethod == "delete"
		respTypeExpr := r.ResponseTypeIR
		if httpMethod == "head" {
			respTypeExpr = nil
		}
		respDartType := formatDartType(respTypeExpr, reg)

		var sigParts []string
		for _, p := range dParams {
			if p.optional {
				sigParts = append(sigParts, fmt.Sprintf("Object? %s", p.dartName))
			} else {
				sigParts = append(sigParts, fmt.Sprintf("required Object %s", p.dartName))
			}
		}
		if isMutating {
			sigParts = append(sigParts, "Object? body")
		}
		sigParts = append(sigParts,
			"Map<String, dynamic>? query",
			"Map<String, dynamic>? mergeQuery",
			"WayfinderHttpClient? client",
			"Options? options",
			"CancelToken? cancelToken",
		)
		if isMutating {
			sigParts = append(sigParts, "ProgressCallback? onSendProgress")
		}
		sigParts = append(sigParts,
			"ProgressCallback? onReceiveProgress",
			fmt.Sprintf("JsonDecoder<%s>? fromJson", respDartType),
		)

		b.WriteString(fmt.Sprintf("\n  Future<%s> %s({%s}) {\n", respDartType, fnName, strings.Join(sigParts, ", ")))
		if isMutating {
			b.WriteString(fmt.Sprintf("    final Object? payload = %s;\n", dartRequestBodyExpr(r.RequestTypeIR, reg)))
		}
		routeCall := fmt.Sprintf("%s(%s)", dartRouteMethodName(httpMethod), buildUrlForwardArgs())
		b.WriteString(fmt.Sprintf("    return (client ?? WayfinderHttp.instance).request<%s>(\n", respDartType))
		b.WriteString(fmt.Sprintf("      %s,\n", routeCall))
		if isMutating {
			b.WriteString("      body: payload,\n")
		}
		if respTypeExpr != nil && respTypeExpr.Kind != ir.TypeKindAny {
			b.WriteString(fmt.Sprintf("      fromJson: fromJson ?? (json) => %s,\n", dartFromJsonExpr(respTypeExpr, "json", reg)))
		} else {
			b.WriteString("      fromJson: fromJson,\n")
		}
		b.WriteString("      options: options,\n")
		b.WriteString("      cancelToken: cancelToken,\n")
		if isMutating {
			b.WriteString("      onSendProgress: onSendProgress,\n")
		}
		b.WriteString("      onReceiveProgress: onReceiveProgress,\n")
		b.WriteString("    );\n")
		b.WriteString("  }\n")
	}

	// Default .request(...)
	emitRequestMethod("request", defaultMethod)

	// Per-method .request<Method>(...) when route has multiple methods (e.g. PUT|PATCH).
	if len(r.Methods) > 1 {
		for _, m := range r.Methods {
			emitRequestMethod("request"+toDartPascalCase(m), m)
		}
	}

	// Raw Dio response helper .raw(...)
	{
		isMutating := r.HasMutatingMethod()
		var sigParts []string
		for _, p := range dParams {
			if p.optional {
				sigParts = append(sigParts, fmt.Sprintf("Object? %s", p.dartName))
			} else {
				sigParts = append(sigParts, fmt.Sprintf("required Object %s", p.dartName))
			}
		}
		if isMutating {
			sigParts = append(sigParts, "Object? body")
		}
		sigParts = append(sigParts,
			"Map<String, dynamic>? query",
			"Map<String, dynamic>? mergeQuery",
			"WayfinderHttpClient? client",
			"Options? options",
			"CancelToken? cancelToken",
		)
		if isMutating {
			sigParts = append(sigParts, "ProgressCallback? onSendProgress")
		}
		sigParts = append(sigParts, "ProgressCallback? onReceiveProgress")

		b.WriteString(fmt.Sprintf("\n  Future<Response<dynamic>> raw({%s}) {\n", strings.Join(sigParts, ", ")))
		if isMutating {
			b.WriteString(fmt.Sprintf("    final Object? payload = %s;\n", dartRequestBodyExpr(r.RequestTypeIR, reg)))
		}
		b.WriteString("    return (client ?? WayfinderHttp.instance).raw(\n")
		b.WriteString(fmt.Sprintf("      call(%s),\n", buildUrlForwardArgs()))
		if isMutating {
			b.WriteString("      body: payload,\n")
		}
		b.WriteString("      options: options,\n")
		b.WriteString("      cancelToken: cancelToken,\n")
		if isMutating {
			b.WriteString("      onSendProgress: onSendProgress,\n")
		}
		b.WriteString("      onReceiveProgress: onReceiveProgress,\n")
		b.WriteString("    );\n")
		b.WriteString("  }\n")
	}

	b.WriteString("}\n")
	return b.String()
}

func dartRouteMethodName(httpMethod string) string {
	switch httpMethod {
	case "get":
		return "getRoute"
	default:
		return httpMethod
	}
}

func dartRequestBodyExpr(reqType *ir.TypeExpr, reg *dartImportRegistry) string {
	if reqType == nil {
		return "body"
	}
	if reqType.Kind == ir.TypeKindNamed && !reqType.IsEnum && len(reqType.TypeArgs) == 0 {
		typeName := reg.resolveNamedRef(reqType.PkgImportPath, reqType.TypeName)
		return fmt.Sprintf("body is %s ? body.toJson() : body", typeName)
	}
	if reqType.Kind == ir.TypeKindList && reqType.Elem != nil && reqType.Elem.Kind == ir.TypeKindNamed && !reqType.Elem.IsEnum && len(reqType.Elem.TypeArgs) == 0 {
		elemName := reg.resolveNamedRef(reqType.Elem.PkgImportPath, reqType.Elem.TypeName)
		return fmt.Sprintf("body is List<%s> ? body.map((e) => e.toJson()).toList() : body", elemName)
	}
	return "body"
}

func appendUniqueDartEndpoint(list []dartEndpointSpec, ep dartEndpointSpec) []dartEndpointSpec {
	used := make(map[string]bool, len(list))
	for _, existing := range list {
		used[existing.MemberName] = true
	}
	if !used[ep.MemberName] {
		return append(list, ep)
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s%d", ep.MemberName, i)
		if !used[candidate] {
			ep.MemberName = candidate
			return append(list, ep)
		}
	}
}
