package wayfinder

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/goravel/framework/contracts/config"
	"github.com/goravel/framework/contracts/route"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
)

type Wayfinder struct {
	config config.Config
	router route.Route
}

func NewWayfinder(cfg config.Config, router route.Route) *Wayfinder {
	return &Wayfinder{
		config: cfg,
		router: router,
	}
}

type resolvedTargetOptions struct {
	Target             string
	Path               string
	SkipActions        bool
	SkipRoutes         bool
	SkipTypes          bool
	SkipSchemas        bool
	WithForm           bool
	WithHttp           bool
	WithDocs           bool
	PackageName        string
	PackageVersion     string
	PackageDescription string
	DioVersion         string
	SdkConstraint      string
}

type resolvedOptions struct {
	ModulePrefix   string
	IgnorePrefixes []string
	IgnoreRoutes   []string
	TypePaths      []string
	RootDir        string
	Targets        []resolvedTargetOptions
}

// Generate inspects all registered Goravel routes and writes definitions for each
// configured target (TypeScript by default, and/or Dart/Dio).
func (w *Wayfinder) Generate(opts ...contracts.GenerateOptions) (*contracts.GenerateResult, error) {
	if w.router == nil {
		return nil, fmt.Errorf("wayfinder: router is not initialized")
	}

	resolved, err := w.resolveOptions(opts...)
	if err != nil {
		return nil, err
	}

	infos := w.router.GetRoutes()
	routes := NormalizeRoutes(infos, resolved.ModulePrefix, resolved.IgnorePrefixes, resolved.IgnoreRoutes)

	// Shared Go AST package scan & endpoint type inference (runs once across all targets).
	needScanTypes := false
	for _, t := range resolved.Targets {
		if !t.SkipTypes {
			needScanTypes = true
			break
		}
	}

	var scannedPkgs []*scannedPackage
	var pkgsByImport map[string]*scannedPackage
	if needScanTypes {
		pkgs, byImport, err := scanGoPackages(resolved.RootDir, resolved.ModulePrefix, resolved.TypePaths)
		if err != nil {
			return nil, err
		}
		scannedPkgs = pkgs
		pkgsByImport = byImport
	}

	// If any TS target needs types, populate tsFilePath on scanned packages before resolveEndpointTypes
	// so TS endpoint refs have their exact file paths.
	for _, t := range resolved.Targets {
		if t.Target == contracts.TargetTypeScript && !t.SkipTypes && len(scannedPkgs) > 0 {
			typesDir := filepath.Join(t.Path, "types")
			assignTSFilePaths(scannedPkgs, typesDir)
			break
		}
	}

	if len(pkgsByImport) > 0 {
		resolveEndpointTypes(resolved.RootDir, routes, pkgsByImport)
	}

	targetResults := make(map[string]*contracts.TargetResult, len(resolved.Targets))
	var primary *contracts.TargetResult
	var allFiles []string

	for _, targetCfg := range resolved.Targets {
		var tr *contracts.TargetResult
		var genErr error

		switch targetCfg.Target {
		case contracts.TargetTypeScript:
			tr, genErr = w.generateTypeScriptTarget(resolved, targetCfg, routes, scannedPkgs, pkgsByImport)
		case contracts.TargetDart:
			tr, genErr = w.generateDartTarget(resolved, targetCfg, routes, scannedPkgs, pkgsByImport)
		default:
			return nil, fmt.Errorf("wayfinder: unsupported target %q (supported targets: %s, %s)", targetCfg.Target, contracts.TargetTypeScript, contracts.TargetDart)
		}
		if genErr != nil {
			return nil, genErr
		}

		targetResults[targetCfg.Target] = tr
		allFiles = append(allFiles, tr.GeneratedFiles...)
		if primary == nil || targetCfg.Target == contracts.TargetTypeScript {
			primary = tr
		}
	}

	sort.Strings(allFiles)

	result := &contracts.GenerateResult{
		GeneratedFiles: allFiles,
		Targets:        targetResults,
	}
	if primary != nil {
		result.OutputPath = primary.OutputPath
		result.ActionsCount = primary.ActionsCount
		result.RoutesCount = primary.RoutesCount
		result.TypesCount = primary.TypesCount
		result.SchemasCount = primary.SchemasCount
		result.DocsPath = primary.DocsPath
		if len(resolved.Targets) == 1 {
			result.GeneratedFiles = primary.GeneratedFiles
		}
	}

	return result, nil
}

func (w *Wayfinder) generateTypeScriptTarget(
	shared resolvedOptions,
	target resolvedTargetOptions,
	routes []*Route,
	scannedPkgs []*scannedPackage,
	pkgsByImport map[string]*scannedPackage,
) (*contracts.TargetResult, error) {
	outputPath := target.Path
	if outputPath == "" {
		outputPath = "resources/js"
	}

	wayfinderDir := filepath.Join(outputPath, "wayfinder")
	actionsDir := filepath.Join(outputPath, "actions")
	routesDir := filepath.Join(outputPath, "routes")
	typesDir := filepath.Join(outputPath, "types")
	schemasDir := filepath.Join(outputPath, "schemas")

	// Clean only the managed subdirectories so unrelated user files in resources/js are untouched.
	if err := os.RemoveAll(wayfinderDir); err != nil {
		return nil, fmt.Errorf("wayfinder: failed to clean %s: %w", wayfinderDir, err)
	}
	if !target.SkipActions {
		if err := os.RemoveAll(actionsDir); err != nil {
			return nil, fmt.Errorf("wayfinder: failed to clean %s: %w", actionsDir, err)
		}
	}
	if !target.SkipRoutes {
		if err := os.RemoveAll(routesDir); err != nil {
			return nil, fmt.Errorf("wayfinder: failed to clean %s: %w", routesDir, err)
		}
	}
	if !target.SkipTypes {
		if err := os.RemoveAll(typesDir); err != nil {
			return nil, fmt.Errorf("wayfinder: failed to clean %s: %w", typesDir, err)
		}
	}
	if !target.SkipSchemas {
		if err := os.RemoveAll(schemasDir); err != nil {
			return nil, fmt.Errorf("wayfinder: failed to clean %s: %w", schemasDir, err)
		}
	}

	var generatedFiles []string

	// 1. Write runtime wayfinder/index.ts and wayfinder/http.ts.
	runtimePath := filepath.Join(wayfinderDir, "index.ts")
	if err := writeFileWithDirs(runtimePath, wayfinderRuntimeTS); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, runtimePath)

	httpRuntimePath := filepath.Join(wayfinderDir, "http.ts")
	if err := writeFileWithDirs(httpRuntimePath, wayfinderHttpTS); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, httpRuntimePath)

	// 2. Render types/ from the shared scanned Go packages.
	typesCount := 0
	if !target.SkipTypes && len(scannedPkgs) > 0 {
		assignTSFilePaths(scannedPkgs, typesDir)
		files, count, err := writeTSTypes(typesDir, scannedPkgs, pkgsByImport)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		typesCount = count
	}

	// 2b. Generate schemas/ (Zod validation schemas for models and FormRequests).
	schemasCount := 0
	if !target.SkipSchemas {
		files, count, err := generateSchemas(shared.RootDir, schemasDir, typesDir, shared.ModulePrefix, shared.TypePaths, pkgsByImport)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		schemasCount = count
	}

	// 3. Generate actions/.
	actionsCount := 0
	if !target.SkipActions {
		files, count, err := generateActions(actionsDir, runtimePath, routes, target.WithForm, target.WithHttp)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		actionsCount = count
	}

	// 4. Generate routes/.
	routesCount := 0
	if !target.SkipRoutes {
		files, count, err := generateNamedRoutes(routesDir, runtimePath, routes, target.WithForm, target.WithHttp)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		routesCount = count
	}

	sort.Strings(generatedFiles)

	// 5. Generate interactive HTML file explorer (wayfinder/explorer.html) if requested.
	docsPath := ""
	if target.WithDocs {
		var err error
		docsPath, err = generateExplorerDocs(explorerInput{
			OutputPath:     outputPath,
			WayfinderDir:   wayfinderDir,
			ModulePrefix:   shared.ModulePrefix,
			WithForm:       target.WithForm,
			WithHttp:       target.WithHttp,
			SkipActions:    target.SkipActions,
			SkipRoutes:     target.SkipRoutes,
			ActionsCount:   actionsCount,
			RoutesCount:    routesCount,
			TypesCount:     typesCount,
			SchemasCount:   schemasCount,
			GeneratedFiles: generatedFiles,
			Routes:         routes,
		})
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, docsPath)
		sort.Strings(generatedFiles)
	}

	return &contracts.TargetResult{
		Target:         contracts.TargetTypeScript,
		OutputPath:     outputPath,
		ActionsCount:   actionsCount,
		RoutesCount:    routesCount,
		TypesCount:     typesCount,
		SchemasCount:   schemasCount,
		DocsPath:       docsPath,
		GeneratedFiles: generatedFiles,
	}, nil
}

func (w *Wayfinder) resolveOptions(opts ...contracts.GenerateOptions) (resolvedOptions, error) {
	shared := resolvedOptions{
		RootDir: ".",
	}

	base := resolvedTargetOptions{
		Path: "resources/js",
	}

	configTargets := make(map[string]map[string]any)
	if w.config != nil {
		if p := w.config.GetString("wayfinder.path", "resources/js"); p != "" {
			base.Path = p
		}
		base.SkipActions = w.config.GetBool("wayfinder.skip_actions", false)
		base.SkipRoutes = w.config.GetBool("wayfinder.skip_routes", false)
		base.SkipTypes = w.config.GetBool("wayfinder.skip_types", false)
		base.SkipSchemas = w.config.GetBool("wayfinder.skip_schemas", false)
		base.WithForm = w.config.GetBool("wayfinder.with_form", false)
		base.WithHttp = w.config.GetBool("wayfinder.with_http", false)
		base.WithDocs = w.config.GetBool("wayfinder.with_docs", false)
		shared.ModulePrefix = w.config.GetString("wayfinder.module_prefix", "")
		if prefixes, ok := w.config.Get("wayfinder.ignore_prefixes").([]string); ok {
			shared.IgnorePrefixes = prefixes
		}
		if ignoreRoutes, ok := w.config.Get("wayfinder.ignore_routes").([]string); ok {
			shared.IgnoreRoutes = ignoreRoutes
		}
		if typePaths, ok := w.config.Get("wayfinder.type_paths").([]string); ok {
			shared.TypePaths = typePaths
		}
		if rawTargets := w.config.Get("wayfinder.targets"); rawTargets != nil {
			switch tm := rawTargets.(type) {
			case map[string]any:
				for k, v := range tm {
					if m, ok := v.(map[string]any); ok {
						configTargets[strings.ToLower(strings.TrimSpace(k))] = m
					} else {
						configTargets[strings.ToLower(strings.TrimSpace(k))] = map[string]any{}
					}
				}
			case map[string]map[string]any:
				for k, v := range tm {
					configTargets[strings.ToLower(strings.TrimSpace(k))] = v
				}
			}
		}
	}

	var requestedTargets []string
	var optPath string
	optTargetOverrides := make(map[string]contracts.TargetGenerateOptions)

	for _, opt := range opts {
		if opt.Path != "" {
			optPath = opt.Path
		}
		if opt.SkipActions != nil {
			base.SkipActions = *opt.SkipActions
		}
		if opt.SkipRoutes != nil {
			base.SkipRoutes = *opt.SkipRoutes
		}
		if opt.SkipTypes != nil {
			base.SkipTypes = *opt.SkipTypes
		}
		if opt.SkipSchemas != nil {
			base.SkipSchemas = *opt.SkipSchemas
		}
		if opt.WithForm != nil {
			base.WithForm = *opt.WithForm
		}
		if opt.WithHttp != nil {
			base.WithHttp = *opt.WithHttp
		}
		if opt.WithDocs != nil {
			base.WithDocs = *opt.WithDocs
		}
		if opt.ModulePrefix != "" {
			shared.ModulePrefix = opt.ModulePrefix
		}
		if len(opt.IgnorePrefixes) > 0 {
			shared.IgnorePrefixes = opt.IgnorePrefixes
		}
		if len(opt.IgnoreRoutes) > 0 {
			shared.IgnoreRoutes = opt.IgnoreRoutes
		}
		if len(opt.TypePaths) > 0 {
			shared.TypePaths = opt.TypePaths
		}
		if len(opt.Targets) > 0 {
			requestedTargets = opt.Targets
		}
		for k, v := range opt.TargetOptions {
			optTargetOverrides[strings.ToLower(strings.TrimSpace(k))] = v
		}
	}

	if shared.ModulePrefix == "" {
		shared.ModulePrefix = DetectModulePrefix()
	}

	// Determine active target names.
	var targetNames []string
	if len(requestedTargets) > 0 {
		seen := make(map[string]bool, len(requestedTargets))
		for _, raw := range requestedTargets {
			name := strings.ToLower(strings.TrimSpace(raw))
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			targetNames = append(targetNames, name)
		}
	} else if len(configTargets) > 0 {
		for k := range configTargets {
			targetNames = append(targetNames, k)
		}
		sort.Slice(targetNames, func(i, j int) bool {
			if targetNames[i] == contracts.TargetTypeScript {
				return true
			}
			if targetNames[j] == contracts.TargetTypeScript {
				return false
			}
			return targetNames[i] < targetNames[j]
		})
	} else {
		targetNames = []string{contracts.TargetTypeScript}
	}

	for _, name := range targetNames {
		if name != contracts.TargetTypeScript && name != contracts.TargetDart {
			return resolvedOptions{}, fmt.Errorf(
				"wayfinder: unsupported target %q (supported targets: %s, %s)",
				name, contracts.TargetTypeScript, contracts.TargetDart,
			)
		}

		t := base
		t.Target = name
		if name == contracts.TargetDart {
			t.Path = "resources/dart"
		}

		// Apply config/wayfinder.go targets.<name> overrides.
		if cm, ok := configTargets[name]; ok {
			applyTargetConfigMap(&t, cm)
		}

		// Top-level opt.Path applies when running a single target, or to ts when ts has no explicit target path.
		if optPath != "" {
			if len(targetNames) == 1 {
				t.Path = optPath
			} else if name == contracts.TargetTypeScript {
				if cm, ok := configTargets[name]; !ok || getStringFromMap(cm, "path") == "" {
					t.Path = optPath
				}
			}
		}

		// Apply programmatic TargetOptions[name] overrides.
		if ov, ok := optTargetOverrides[name]; ok {
			applyTargetGenerateOptions(&t, ov)
		}

		if t.Path == "" {
			if name == contracts.TargetDart {
				t.Path = "resources/dart"
			} else {
				t.Path = "resources/js"
			}
		}

		shared.Targets = append(shared.Targets, t)
	}

	return shared, nil
}

func getStringFromMap(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func applyTargetConfigMap(t *resolvedTargetOptions, m map[string]any) {
	if v, ok := m["path"].(string); ok && v != "" {
		t.Path = v
	}
	if v, ok := m["skip_actions"].(bool); ok {
		t.SkipActions = v
	}
	if v, ok := m["skip_routes"].(bool); ok {
		t.SkipRoutes = v
	}
	if v, ok := m["skip_types"].(bool); ok {
		t.SkipTypes = v
	}
	if v, ok := m["skip_schemas"].(bool); ok {
		t.SkipSchemas = v
	}
	if v, ok := m["with_form"].(bool); ok {
		t.WithForm = v
	}
	if v, ok := m["with_http"].(bool); ok {
		t.WithHttp = v
	}
	if v, ok := m["with_docs"].(bool); ok {
		t.WithDocs = v
	}
	if v, ok := m["package_name"].(string); ok && v != "" {
		t.PackageName = v
	}
	if v, ok := m["package_version"].(string); ok && v != "" {
		t.PackageVersion = v
	}
	if v, ok := m["package_description"].(string); ok && v != "" {
		t.PackageDescription = v
	}
	if v, ok := m["dio_version"].(string); ok && v != "" {
		t.DioVersion = v
	}
	if v, ok := m["sdk_constraint"].(string); ok && v != "" {
		t.SdkConstraint = v
	}
}

func applyTargetGenerateOptions(t *resolvedTargetOptions, ov contracts.TargetGenerateOptions) {
	if ov.Path != "" {
		t.Path = ov.Path
	}
	if ov.SkipActions != nil {
		t.SkipActions = *ov.SkipActions
	}
	if ov.SkipRoutes != nil {
		t.SkipRoutes = *ov.SkipRoutes
	}
	if ov.SkipTypes != nil {
		t.SkipTypes = *ov.SkipTypes
	}
	if ov.SkipSchemas != nil {
		t.SkipSchemas = *ov.SkipSchemas
	}
	if ov.WithForm != nil {
		t.WithForm = *ov.WithForm
	}
	if ov.WithHttp != nil {
		t.WithHttp = *ov.WithHttp
	}
	if ov.WithDocs != nil {
		t.WithDocs = *ov.WithDocs
	}
	if ov.PackageName != "" {
		t.PackageName = ov.PackageName
	}
	if ov.PackageVersion != "" {
		t.PackageVersion = ov.PackageVersion
	}
	if ov.PackageDescription != "" {
		t.PackageDescription = ov.PackageDescription
	}
	if ov.DioVersion != "" {
		t.DioVersion = ov.DioVersion
	}
	if ov.SdkConstraint != "" {
		t.SdkConstraint = ov.SdkConstraint
	}
}

type dirNode struct {
	// endpoints directly exported in this directory's index.ts (package funcs or named routes).
	endpoints []EndpointSpec
	// controllers maps ControllerName -> []EndpointSpec (written as <ControllerName>.ts).
	controllers map[string][]EndpointSpec
	// children maps subdirectory segment -> *dirNode.
	children map[string]*dirNode
}

func newDirNode() *dirNode {
	return &dirNode{
		controllers: make(map[string][]EndpointSpec),
		children:    make(map[string]*dirNode),
	}
}

func (n *dirNode) child(segment string) *dirNode {
	if c, ok := n.children[segment]; ok {
		return c
	}
	c := newDirNode()
	n.children[segment] = c
	return c
}

func generateActions(actionsDir, runtimePath string, routes []*Route, withForm, withHttp bool) ([]string, int, error) {
	root := newDirNode()
	count := 0

	for _, r := range routes {
		if r.Handler == nil {
			continue
		}

		node := root
		if r.Handler.PackagePath != "" {
			for _, seg := range strings.Split(r.Handler.PackagePath, "/") {
				seg = strings.TrimSpace(seg)
				if seg == "" {
					continue
				}
				node = node.child(seg)
			}
		}

		ep := EndpointSpec{
			ExportName: r.Handler.Method,
			Route:      r,
			DocComment: fmt.Sprintf("@see %s\n@route '%s'", r.Handler.Raw, r.TemplateURL),
		}

		if r.Handler.Controller != "" {
			node.controllers[r.Handler.Controller] = appendUniqueEndpoint(node.controllers[r.Handler.Controller], ep)
		} else {
			node.endpoints = appendUniqueEndpoint(node.endpoints, ep)
		}
		count++
	}

	if count == 0 {
		return nil, 0, nil
	}

	files, err := writeDirTree(actionsDir, runtimePath, root, withForm, withHttp, true)
	if err != nil {
		return nil, 0, err
	}
	return files, count, nil
}

func generateNamedRoutes(routesDir, runtimePath string, routes []*Route, withForm, withHttp bool) ([]string, int, error) {
	root := newDirNode()
	count := 0

	for _, r := range routes {
		if r.Name == "" {
			continue
		}

		parts := strings.Split(r.Name, ".")
		var cleanParts []string
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p != "" {
				cleanParts = append(cleanParts, p)
			}
		}
		if len(cleanParts) == 0 {
			continue
		}

		node := root
		for i := 0; i < len(cleanParts)-1; i++ {
			dirSeg := sanitizeDirSegment(cleanParts[i])
			node = node.child(dirSeg)
		}

		leafName := SanitizeIdentifier(cleanParts[len(cleanParts)-1])
		doc := fmt.Sprintf("@route '%s'", r.TemplateURL)
		if r.Handler != nil {
			doc = fmt.Sprintf("@see %s\n@route '%s'", r.Handler.Raw, r.TemplateURL)
		}

		node.endpoints = appendUniqueEndpoint(node.endpoints, EndpointSpec{
			ExportName: leafName,
			Route:      r,
			DocComment: doc,
		})
		count++
	}

	if count == 0 {
		return nil, 0, nil
	}

	files, err := writeDirTree(routesDir, runtimePath, root, withForm, withHttp, false)
	if err != nil {
		return nil, 0, err
	}
	return files, count, nil
}

func writeDirTree(dirPath, runtimePath string, node *dirNode, withForm, withHttp, isActions bool) ([]string, error) {
	var files []string
	var childImports []ChildImport

	// Write controller files (e.g. PostController.ts).
	controllerNames := make([]string, 0, len(node.controllers))
	for name := range node.controllers {
		controllerNames = append(controllerNames, name)
	}
	sort.Strings(controllerNames)

	for _, ctrlName := range controllerNames {
		ctrlFile := filepath.Join(dirPath, ctrlName+".ts")
		content := RenderModuleFile(ctrlFile, runtimePath, node.controllers[ctrlName], nil, ctrlName, withForm, withHttp)
		if err := writeFileWithDirs(ctrlFile, content); err != nil {
			return nil, err
		}
		files = append(files, ctrlFile)
		childImports = append(childImports, ChildImport{
			ExportName: EscapeReserved(ctrlName),
			ImportPath: "./" + ctrlName,
		})
	}

	// Recurse into subdirectories.
	childNames := make([]string, 0, len(node.children))
	for name := range node.children {
		childNames = append(childNames, name)
	}
	sort.Strings(childNames)

	for _, childName := range childNames {
		subDir := filepath.Join(dirPath, childName)
		subFiles, err := writeDirTree(subDir, runtimePath, node.children[childName], withForm, withHttp, isActions)
		if err != nil {
			return nil, err
		}
		files = append(files, subFiles...)

		importPath := "./" + childName
		// Prevent "./index" self-import ambiguity when a route group is named "index".
		if childName == "index" {
			importPath = "./index/index"
		}
		childImports = append(childImports, ChildImport{
			ExportName: SanitizeIdentifier(childName),
			ImportPath: importPath,
		})
	}

	// Write index.ts for this directory if it has endpoints or children.
	if len(node.endpoints) > 0 || len(childImports) > 0 {
		indexFile := filepath.Join(dirPath, "index.ts")
		defaultName := SanitizeIdentifier(filepath.Base(dirPath))
		content := RenderModuleFile(indexFile, runtimePath, node.endpoints, childImports, defaultName, withForm, withHttp)
		if err := writeFileWithDirs(indexFile, content); err != nil {
			return nil, err
		}
		files = append(files, indexFile)
	}

	return files, nil
}

func appendUniqueEndpoint(list []EndpointSpec, ep EndpointSpec) []EndpointSpec {
	used := make(map[string]bool, len(list))
	for _, existing := range list {
		used[existing.ExportName] = true
	}
	if !used[ep.ExportName] {
		return append(list, ep)
	}

	// Disambiguate colliding endpoint names in the same module.
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s%d", ep.ExportName, i)
		if !used[candidate] {
			ep.ExportName = candidate
			return append(list, ep)
		}
	}
}

func sanitizeDirSegment(seg string) string {
	seg = strings.TrimSpace(seg)
	seg = strings.ReplaceAll(seg, "/", "_")
	seg = strings.ReplaceAll(seg, `\`, "_")
	if seg == "" || seg == "." || seg == ".." {
		return "_"
	}
	return seg
}

func writeFileWithDirs(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("wayfinder: failed to create directory for %s: %w", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return fmt.Errorf("wayfinder: failed to write %s: %w", path, err)
	}
	return nil
}
