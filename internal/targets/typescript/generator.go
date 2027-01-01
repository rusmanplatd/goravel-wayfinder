package typescript

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

// Generator emits TypeScript client definitions (wayfinder runtime, types, Zod schemas,
// controller actions, named routes, and optional explorer.html).
type Generator struct{}

// New returns a new TypeScript target generator.
func New() *Generator {
	return &Generator{}
}

func (g *Generator) Name() string        { return contracts.TargetTypeScript }
func (g *Generator) Aliases() []string   { return nil }
func (g *Generator) DefaultPath() string { return "resources/wayfinder/ts" }

func (g *Generator) Generate(shared *target.SharedContext, opts target.TargetOptions) (*contracts.TargetResult, error) {
	outputPath := opts.Path
	if outputPath == "" {
		outputPath = g.DefaultPath()
	}

	wayfinderDir := filepath.Join(outputPath, "wayfinder")
	actionsDir := filepath.Join(outputPath, "actions")
	routesDir := filepath.Join(outputPath, "routes")
	typesDir := filepath.Join(outputPath, "types")
	schemasDir := filepath.Join(outputPath, "schemas")

	cleanDirs := []string{wayfinderDir}
	if !opts.SkipActions {
		cleanDirs = append(cleanDirs, actionsDir)
	}
	if !opts.SkipRoutes {
		cleanDirs = append(cleanDirs, routesDir)
	}
	if !opts.SkipTypes {
		cleanDirs = append(cleanDirs, typesDir)
	}
	if !opts.SkipSchemas {
		cleanDirs = append(cleanDirs, schemasDir)
	}
	if err := target.CleanManagedDirs(cleanDirs...); err != nil {
		return nil, err
	}

	var generatedFiles []string

	// 1. Write runtime wayfinder/index.ts and wayfinder/http.ts.
	runtimePath := filepath.Join(wayfinderDir, "index.ts")
	if err := target.WriteFileWithDirs(runtimePath, wayfinderRuntimeTS); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, runtimePath)

	httpRuntimePath := filepath.Join(wayfinderDir, "http.ts")
	if err := target.WriteFileWithDirs(httpRuntimePath, wayfinderHttpTS); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, httpRuntimePath)

	// 2. Render types/ from the shared scanned Go packages.
	typesCount := 0
	if !opts.SkipTypes && len(shared.ScannedPkgs) > 0 {
		ir.AssignTSFilePaths(shared.ScannedPkgs, typesDir)
		resolveTSVarsAndFuncs(shared.ScannedPkgs)
		files, count, err := writeTSTypes(typesDir, shared.ScannedPkgs, shared.PkgsByImport)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		typesCount = count
	}

	// 2b. Generate schemas/ (Zod validation schemas for models and FormRequests).
	schemasCount := 0
	if !opts.SkipSchemas {
		files, count, err := generateSchemas(shared.RootDir, schemasDir, typesDir, shared.ModulePrefix, shared.TypePaths, shared.PkgsByImport)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		schemasCount = count
	}

	// 3. Generate actions/.
	actionsCount := 0
	if !opts.SkipActions {
		files, count, err := generateActions(actionsDir, runtimePath, shared.Routes, opts.WithForm, opts.WithHttp)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		actionsCount = count
	}

	// 4. Generate routes/.
	routesCount := 0
	if !opts.SkipRoutes {
		files, count, err := generateNamedRoutes(routesDir, runtimePath, shared.Routes, opts.WithForm, opts.WithHttp)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		routesCount = count
	}

	// 5. Always emit npm package scaffolding (package.json, tsconfig.json, root index.ts).
	hasActions := hasGeneratedFile(generatedFiles, filepath.Join(actionsDir, "index.ts"))
	hasRoutes := hasGeneratedFile(generatedFiles, filepath.Join(routesDir, "index.ts"))
	hasTypes := hasGeneratedFile(generatedFiles, filepath.Join(typesDir, "index.ts"))
	hasSchemas := hasGeneratedFile(generatedFiles, filepath.Join(schemasDir, "index.ts"))

	rootIndexPath := filepath.Join(outputPath, "index.ts")
	if err := target.WriteFileWithDirs(rootIndexPath, renderRootIndexTS(hasActions, hasRoutes, hasTypes, hasSchemas)); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, rootIndexPath)

	tsconfigPath := filepath.Join(outputPath, "tsconfig.json")
	if err := target.WriteFileWithDirs(tsconfigPath, renderTSConfigJSON()); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, tsconfigPath)

	pkgJSON, err := renderPackageJSON(opts, hasActions, hasRoutes, hasTypes, hasSchemas)
	if err != nil {
		return nil, err
	}
	pkgJSONPath := filepath.Join(outputPath, "package.json")
	if err := target.WriteFileWithDirs(pkgJSONPath, pkgJSON); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, pkgJSONPath)

	sort.Strings(generatedFiles)

	return &contracts.TargetResult{
		Target:         contracts.TargetTypeScript,
		OutputPath:     outputPath,
		ActionsCount:   actionsCount,
		RoutesCount:    routesCount,
		TypesCount:     typesCount,
		SchemasCount:   schemasCount,
		GeneratedFiles: generatedFiles,
	}, nil
}

func resolveTSVarsAndFuncs(pkgs []*ir.ScannedPackage) {
	for _, pkg := range pkgs {
		if len(pkg.ExportedVarOrder) == 0 && len(pkg.Vars) > 0 {
			resolvePackageVars(pkg)
		}
		if len(pkg.ExportedFuncOrder) == 0 && len(pkg.Funcs) > 0 {
			resolvePackageFuncs(pkg)
		}
	}
}

type dirNode struct {
	endpoints   []EndpointSpec
	controllers map[string][]EndpointSpec
	children    map[string]*dirNode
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

func generateActions(actionsDir, runtimePath string, routes []*ir.Route, withForm, withHttp bool) ([]string, int, error) {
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

func generateNamedRoutes(routesDir, runtimePath string, routes []*ir.Route, withForm, withHttp bool) ([]string, int, error) {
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
			dirSeg := ir.SanitizeDirSegment(cleanParts[i])
			node = node.child(dirSeg)
		}

		leafName := ir.SanitizeIdentifier(cleanParts[len(cleanParts)-1])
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

	controllerNames := make([]string, 0, len(node.controllers))
	for name := range node.controllers {
		controllerNames = append(controllerNames, name)
	}
	sort.Strings(controllerNames)

	for _, ctrlName := range controllerNames {
		ctrlFile := filepath.Join(dirPath, ctrlName+".ts")
		content := RenderModuleFile(ctrlFile, runtimePath, node.controllers[ctrlName], nil, ctrlName, withForm, withHttp)
		if err := target.WriteFileWithDirs(ctrlFile, content); err != nil {
			return nil, err
		}
		files = append(files, ctrlFile)
		childImports = append(childImports, ChildImport{
			ExportName: ir.EscapeReserved(ctrlName),
			ImportPath: "./" + ctrlName,
		})
	}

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
		if childName == "index" {
			importPath = "./index/index"
		}
		childImports = append(childImports, ChildImport{
			ExportName: ir.SanitizeIdentifier(childName),
			ImportPath: importPath,
		})
	}

	if len(node.endpoints) > 0 || len(childImports) > 0 {
		indexFile := filepath.Join(dirPath, "index.ts")
		defaultName := ir.SanitizeIdentifier(filepath.Base(dirPath))
		content := RenderModuleFile(indexFile, runtimePath, node.endpoints, childImports, defaultName, withForm, withHttp)
		if err := target.WriteFileWithDirs(indexFile, content); err != nil {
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
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s%d", ep.ExportName, i)
		if !used[candidate] {
			ep.ExportName = candidate
			return append(list, ep)
		}
	}
}
