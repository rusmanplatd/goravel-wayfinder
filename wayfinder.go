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

type resolvedOptions struct {
	Path           string
	SkipActions    bool
	SkipRoutes     bool
	SkipTypes      bool
	SkipSchemas    bool
	WithForm       bool
	WithHttp       bool
	WithDocs       bool
	ModulePrefix   string
	IgnorePrefixes []string
	IgnoreRoutes   []string
	TypePaths      []string
	RootDir        string
}

// Generate inspects all registered Goravel routes and writes TypeScript definitions
// for the runtime (wayfinder/), controller actions (actions/), and named routes (routes/).
func (w *Wayfinder) Generate(opts ...contracts.GenerateOptions) (*contracts.GenerateResult, error) {
	if w.router == nil {
		return nil, fmt.Errorf("wayfinder: router is not initialized")
	}

	resolved := w.resolveOptions(opts...)
	outputPath := resolved.Path
	if outputPath == "" {
		outputPath = "resources/js"
	}

	infos := w.router.GetRoutes()
	routes := NormalizeRoutes(infos, resolved.ModulePrefix, resolved.IgnorePrefixes, resolved.IgnoreRoutes)

	wayfinderDir := filepath.Join(outputPath, "wayfinder")
	actionsDir := filepath.Join(outputPath, "actions")
	routesDir := filepath.Join(outputPath, "routes")
	typesDir := filepath.Join(outputPath, "types")
	schemasDir := filepath.Join(outputPath, "schemas")

	// Clean only the managed subdirectories so unrelated user files in resources/js are untouched.
	if err := os.RemoveAll(wayfinderDir); err != nil {
		return nil, fmt.Errorf("wayfinder: failed to clean %s: %w", wayfinderDir, err)
	}
	if !resolved.SkipActions {
		if err := os.RemoveAll(actionsDir); err != nil {
			return nil, fmt.Errorf("wayfinder: failed to clean %s: %w", actionsDir, err)
		}
	}
	if !resolved.SkipRoutes {
		if err := os.RemoveAll(routesDir); err != nil {
			return nil, fmt.Errorf("wayfinder: failed to clean %s: %w", routesDir, err)
		}
	}
	if !resolved.SkipTypes {
		if err := os.RemoveAll(typesDir); err != nil {
			return nil, fmt.Errorf("wayfinder: failed to clean %s: %w", typesDir, err)
		}
	}
	if !resolved.SkipSchemas {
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

	// 2. Generate types/ (models, HTTP requests, HTTP responses, enums, etc.) first
	// so controller actions and named routes can reference inferred request/response types.
	typesCount := 0
	var pkgsByImport map[string]*scannedPackage
	if !resolved.SkipTypes {
		files, count, scanned, err := generateTypes(resolved.RootDir, typesDir, resolved.ModulePrefix, resolved.TypePaths)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		typesCount = count
		pkgsByImport = scanned
	}

	// 2b. Generate schemas/ (Zod validation schemas for models and FormRequests).
	schemasCount := 0
	if !resolved.SkipSchemas {
		files, count, err := generateSchemas(resolved.RootDir, schemasDir, typesDir, resolved.ModulePrefix, resolved.TypePaths, pkgsByImport)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		schemasCount = count
	}

	if len(pkgsByImport) > 0 {
		resolveEndpointTypes(resolved.RootDir, routes, pkgsByImport)
	}

	// 3. Generate actions/.
	actionsCount := 0
	if !resolved.SkipActions {
		files, count, err := generateActions(actionsDir, runtimePath, routes, resolved.WithForm, resolved.WithHttp)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		actionsCount = count
	}

	// 4. Generate routes/.
	routesCount := 0
	if !resolved.SkipRoutes {
		files, count, err := generateNamedRoutes(routesDir, runtimePath, routes, resolved.WithForm, resolved.WithHttp)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		routesCount = count
	}

	sort.Strings(generatedFiles)

	// 5. Generate interactive HTML file explorer (wayfinder/explorer.html) if requested.
	docsPath := ""
	if resolved.WithDocs {
		var err error
		docsPath, err = generateExplorerDocs(explorerInput{
			OutputPath:     outputPath,
			WayfinderDir:   wayfinderDir,
			ModulePrefix:   resolved.ModulePrefix,
			WithForm:       resolved.WithForm,
			WithHttp:       resolved.WithHttp,
			SkipActions:    resolved.SkipActions,
			SkipRoutes:     resolved.SkipRoutes,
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

	return &contracts.GenerateResult{
		OutputPath:     outputPath,
		ActionsCount:   actionsCount,
		RoutesCount:    routesCount,
		TypesCount:     typesCount,
		SchemasCount:   schemasCount,
		DocsPath:       docsPath,
		GeneratedFiles: generatedFiles,
	}, nil
}

func (w *Wayfinder) resolveOptions(opts ...contracts.GenerateOptions) resolvedOptions {
	res := resolvedOptions{
		Path: "resources/js",
	}

	if w.config != nil {
		if p := w.config.GetString("wayfinder.path", "resources/js"); p != "" {
			res.Path = p
		}
		res.SkipActions = w.config.GetBool("wayfinder.skip_actions", false)
		res.SkipRoutes = w.config.GetBool("wayfinder.skip_routes", false)
		res.SkipTypes = w.config.GetBool("wayfinder.skip_types", false)
		res.SkipSchemas = w.config.GetBool("wayfinder.skip_schemas", false)
		res.WithForm = w.config.GetBool("wayfinder.with_form", false)
		res.WithHttp = w.config.GetBool("wayfinder.with_http", false)
		res.WithDocs = w.config.GetBool("wayfinder.with_docs", false)
		res.ModulePrefix = w.config.GetString("wayfinder.module_prefix", "")
		if prefixes, ok := w.config.Get("wayfinder.ignore_prefixes").([]string); ok {
			res.IgnorePrefixes = prefixes
		}
		if ignoreRoutes, ok := w.config.Get("wayfinder.ignore_routes").([]string); ok {
			res.IgnoreRoutes = ignoreRoutes
		}
		if typePaths, ok := w.config.Get("wayfinder.type_paths").([]string); ok {
			res.TypePaths = typePaths
		}
	}

	for _, opt := range opts {
		if opt.Path != "" {
			res.Path = opt.Path
		}
		if opt.SkipActions != nil {
			res.SkipActions = *opt.SkipActions
		}
		if opt.SkipRoutes != nil {
			res.SkipRoutes = *opt.SkipRoutes
		}
		if opt.SkipTypes != nil {
			res.SkipTypes = *opt.SkipTypes
		}
		if opt.SkipSchemas != nil {
			res.SkipSchemas = *opt.SkipSchemas
		}
		if opt.WithForm != nil {
			res.WithForm = *opt.WithForm
		}
		if opt.WithHttp != nil {
			res.WithHttp = *opt.WithHttp
		}
		if opt.WithDocs != nil {
			res.WithDocs = *opt.WithDocs
		}
		if opt.ModulePrefix != "" {
			res.ModulePrefix = opt.ModulePrefix
		}
		if len(opt.IgnorePrefixes) > 0 {
			res.IgnorePrefixes = opt.IgnorePrefixes
		}
		if len(opt.IgnoreRoutes) > 0 {
			res.IgnoreRoutes = opt.IgnoreRoutes
		}
		if len(opt.TypePaths) > 0 {
			res.TypePaths = opt.TypePaths
		}
	}

	if res.RootDir == "" {
		res.RootDir = "."
	}

	if res.ModulePrefix == "" {
		res.ModulePrefix = DetectModulePrefix()
	}

	return res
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
