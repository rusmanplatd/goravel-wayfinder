package wayfinder

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/goravel/framework/contracts/config"
	"github.com/goravel/framework/contracts/route"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
	"github.com/rusmanplatd/goravel-wayfinder/internal/examples"
	"github.com/rusmanplatd/goravel-wayfinder/internal/explorer"
	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/aiohttp"
	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/alamofire"
	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/dart"
	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/golang"
	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/java"
	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/kotlin"
	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/ktor"
	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/requests"
	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/spring"
	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/swift"
	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/typescript"
)

type Wayfinder struct {
	config     config.Config
	router     route.Route
	generators []target.Generator
	byName     map[string]target.Generator
}

func NewWayfinder(cfg config.Config, router route.Route) *Wayfinder {
	w := &Wayfinder{
		config: cfg,
		router: router,
		byName: make(map[string]target.Generator),
	}
	w.registerGenerator(typescript.New())
	w.registerGenerator(dart.New())
	w.registerGenerator(kotlin.New())
	w.registerGenerator(ktor.New())
	w.registerGenerator(golang.New())
	w.registerGenerator(swift.New())
	w.registerGenerator(alamofire.New())
	w.registerGenerator(java.New())
	w.registerGenerator(spring.New())
	w.registerGenerator(requests.New())
	w.registerGenerator(aiohttp.New())
	return w
}

func (w *Wayfinder) registerGenerator(gen target.Generator) {
	if gen == nil {
		return
	}
	w.generators = append(w.generators, gen)
	w.byName[strings.ToLower(strings.TrimSpace(gen.Name()))] = gen
	for _, alias := range gen.Aliases() {
		a := strings.ToLower(strings.TrimSpace(alias))
		if a != "" {
			w.byName[a] = gen
		}
	}
}

func (w *Wayfinder) supportedTargetNames() []string {
	names := make([]string, 0, len(w.generators))
	for _, gen := range w.generators {
		names = append(names, gen.Name())
	}
	return names
}

type resolvedOptions struct {
	ModulePrefix   string
	IgnorePrefixes []string
	IgnoreRoutes   []string
	TypePaths      []string
	RootDir        string
	Targets        []target.TargetOptions
}

// Generate inspects all registered Goravel routes and writes definitions for each
// configured target.
func (w *Wayfinder) Generate(opts ...contracts.GenerateOptions) (*contracts.GenerateResult, error) {
	if w.router == nil {
		return nil, fmt.Errorf("wayfinder: router is not initialized")
	}

	resolved, err := w.resolveOptions(opts...)
	if err != nil {
		return nil, err
	}

	infos := w.router.GetRoutes()
	routes := ir.NormalizeRoutes(infos, resolved.ModulePrefix, resolved.IgnorePrefixes, resolved.IgnoreRoutes)

	// Shared Go AST package scan & endpoint type inference (runs once across all targets).
	needScanTypes := false
	for _, t := range resolved.Targets {
		if !t.SkipTypes {
			needScanTypes = true
			break
		}
	}

	var scannedPkgs []*ir.ScannedPackage
	var pkgsByImport map[string]*ir.ScannedPackage
	if needScanTypes {
		pkgs, byImport, err := ir.ScanGoPackages(resolved.RootDir, resolved.ModulePrefix, resolved.TypePaths)
		if err != nil {
			return nil, err
		}
		scannedPkgs = pkgs
		pkgsByImport = byImport
	}

	// If any TS target needs types, populate TSFilePath on scanned packages before ResolveEndpointTypes
	// so TS endpoint refs have their exact file paths.
	for _, t := range resolved.Targets {
		if t.Target == contracts.TargetTypeScript && !t.SkipTypes && len(scannedPkgs) > 0 {
			typesDir := filepath.Join(t.Path, "types")
			ir.AssignTSFilePaths(scannedPkgs, typesDir)
			break
		}
	}

	if len(pkgsByImport) > 0 {
		ir.ResolveEndpointTypes(resolved.RootDir, routes, pkgsByImport)
	}

	sharedCtx := &target.SharedContext{
		RootDir:        resolved.RootDir,
		ModulePrefix:   resolved.ModulePrefix,
		IgnorePrefixes: resolved.IgnorePrefixes,
		IgnoreRoutes:   resolved.IgnoreRoutes,
		TypePaths:      resolved.TypePaths,
		Routes:         routes,
		ScannedPkgs:    scannedPkgs,
		PkgsByImport:   pkgsByImport,
	}

	targetResults := make(map[string]*contracts.TargetResult, len(resolved.Targets))
	var primary *contracts.TargetResult
	var allFiles []string

	for _, targetCfg := range resolved.Targets {
		gen, ok := w.byName[targetCfg.Target]
		if !ok {
			return nil, fmt.Errorf(
				"wayfinder: unsupported target %q (supported targets: %s)",
				targetCfg.Target, strings.Join(w.supportedTargetNames(), ", "),
			)
		}

		tr, genErr := gen.Generate(sharedCtx, targetCfg)
		if genErr != nil {
			return nil, genErr
		}

		// Always generate and overwrite <target-path>/README.md before Explorer runs.
		readmePath := filepath.Join(tr.OutputPath, "README.md")
		readmeContent := examples.RenderReadme(examples.Input{
			Target:         targetCfg.Target,
			OutputPath:     tr.OutputPath,
			ModulePrefix:   sharedCtx.ModulePrefix,
			Options:        targetCfg,
			Routes:         sharedCtx.Routes,
			ScannedPkgs:    sharedCtx.ScannedPkgs,
			GeneratedFiles: tr.GeneratedFiles,
			ActionsCount:   tr.ActionsCount,
			RoutesCount:    tr.RoutesCount,
			TypesCount:     tr.TypesCount,
			SchemasCount:   tr.SchemasCount,
		})
		if writeErr := target.WriteFileWithDirs(readmePath, readmeContent); writeErr != nil {
			return nil, writeErr
		}
		tr.GeneratedFiles = appendUniqueFile(tr.GeneratedFiles, readmePath)
		sort.Strings(tr.GeneratedFiles)

		if targetCfg.WithDocs {
			expRes, docsErr := explorer.Generate(explorer.Input{
				Target:         targetCfg.Target,
				OutputPath:     tr.OutputPath,
				ModulePrefix:   sharedCtx.ModulePrefix,
				Options:        targetCfg,
				WithForm:       targetCfg.WithForm,
				WithHttp:       targetCfg.WithHttp,
				SkipActions:    targetCfg.SkipActions,
				SkipRoutes:     targetCfg.SkipRoutes,
				ActionsCount:   tr.ActionsCount,
				RoutesCount:    tr.RoutesCount,
				TypesCount:     tr.TypesCount,
				SchemasCount:   tr.SchemasCount,
				GeneratedFiles: tr.GeneratedFiles,
				Routes:         sharedCtx.Routes,
				ScannedPkgs:    sharedCtx.ScannedPkgs,
			})
			if docsErr != nil {
				return nil, docsErr
			}
			tr.DocsPath = expRes.DocsPath
			tr.GeneratedFiles = append(tr.GeneratedFiles, expRes.DocsPath)
			tr.GeneratedFiles = append(tr.GeneratedFiles, expRes.RuntimeFiles...)
			sort.Strings(tr.GeneratedFiles)
		} else {
			if cleanErr := explorer.CleanStale(tr.OutputPath); cleanErr != nil {
				return nil, cleanErr
			}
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

func (w *Wayfinder) resolveOptions(opts ...contracts.GenerateOptions) (resolvedOptions, error) {
	shared := resolvedOptions{
		RootDir: ".",
	}

	var base target.TargetOptions
	configTargets := make(map[string]map[string]any)
	configTopPath := ""

	if w.config != nil {
		if p := strings.TrimSpace(w.config.GetString("wayfinder.path", "")); p != "" {
			configTopPath = p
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
					key := strings.ToLower(strings.TrimSpace(k))
					if m, ok := v.(map[string]any); ok {
						configTargets[key] = m
					} else {
						configTargets[key] = map[string]any{}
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
		shared.ModulePrefix = ir.DetectModulePrefix()
	}

	// Normalize configTargets and optTargetOverrides keys via canonical target names.
	canonConfigTargets := make(map[string]map[string]any, len(configTargets))
	for rawKey, m := range configTargets {
		if gen, ok := w.byName[rawKey]; ok {
			canonConfigTargets[gen.Name()] = m
		} else {
			canonConfigTargets[rawKey] = m
		}
	}
	canonOptOverrides := make(map[string]contracts.TargetGenerateOptions, len(optTargetOverrides))
	for rawKey, ov := range optTargetOverrides {
		if gen, ok := w.byName[rawKey]; ok {
			canonOptOverrides[gen.Name()] = ov
		} else {
			canonOptOverrides[rawKey] = ov
		}
	}

	// Determine active canonical target names.
	var targetNames []string
	if len(requestedTargets) > 0 {
		seen := make(map[string]bool, len(requestedTargets))
		for _, raw := range requestedTargets {
			name := strings.ToLower(strings.TrimSpace(raw))
			if name == "" {
				continue
			}
			if gen, ok := w.byName[name]; ok {
				name = gen.Name()
			}
			if seen[name] {
				continue
			}
			seen[name] = true
			targetNames = append(targetNames, name)
		}
	} else if len(canonConfigTargets) > 0 {
		for k := range canonConfigTargets {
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
		gen, ok := w.byName[name]
		if !ok {
			return resolvedOptions{}, fmt.Errorf(
				"wayfinder: unsupported target %q (supported targets: %s)",
				name, strings.Join(w.supportedTargetNames(), ", "),
			)
		}

		canonName := gen.Name()
		t := base
		t.Target = canonName
		t.Path = gen.DefaultPath()
		t.Options = make(map[string]any)

		if configTopPath != "" && canonName == contracts.TargetTypeScript {
			t.Path = configTopPath
		}

		if cm, ok := canonConfigTargets[canonName]; ok {
			applyTargetConfigMap(&t, cm)
		}

		if optPath != "" {
			if len(targetNames) == 1 {
				t.Path = optPath
			} else if canonName == contracts.TargetTypeScript {
				if cm, ok := canonConfigTargets[canonName]; !ok || getStringFromMap(cm, "path") == "" {
					t.Path = optPath
				}
			}
		}

		if ov, ok := canonOptOverrides[canonName]; ok {
			applyTargetGenerateOptions(&t, ov)
		}

		if t.Path == "" {
			t.Path = gen.DefaultPath()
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

func applyTargetConfigMap(t *target.TargetOptions, m map[string]any) {
	if t.Options == nil {
		t.Options = make(map[string]any)
	}
	for k, rawVal := range m {
		switch k {
		case "path":
			if v, ok := rawVal.(string); ok && v != "" {
				t.Path = v
			}
		case "skip_actions":
			if v, ok := rawVal.(bool); ok {
				t.SkipActions = v
			}
		case "skip_routes":
			if v, ok := rawVal.(bool); ok {
				t.SkipRoutes = v
			}
		case "skip_types":
			if v, ok := rawVal.(bool); ok {
				t.SkipTypes = v
			}
		case "skip_schemas":
			if v, ok := rawVal.(bool); ok {
				t.SkipSchemas = v
			}
		case "with_form":
			if v, ok := rawVal.(bool); ok {
				t.WithForm = v
			}
		case "with_http":
			if v, ok := rawVal.(bool); ok {
				t.WithHttp = v
			}
		case "with_docs":
			if v, ok := rawVal.(bool); ok {
				t.WithDocs = v
			}
		case "package_name":
			if v, ok := rawVal.(string); ok && v != "" {
				t.PackageName = v
			}
		case "package_version":
			if v, ok := rawVal.(string); ok && v != "" {
				t.PackageVersion = v
			}
		case "package_description":
			if v, ok := rawVal.(string); ok && v != "" {
				t.PackageDescription = v
			}
		default:
			t.Options[k] = rawVal
		}
	}
}

func applyTargetGenerateOptions(t *target.TargetOptions, ov contracts.TargetGenerateOptions) {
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
	if len(ov.Options) > 0 {
		if t.Options == nil {
			t.Options = make(map[string]any, len(ov.Options))
		}
		for k, v := range ov.Options {
			t.Options[k] = v
		}
	}
}

func appendUniqueFile(files []string, path string) []string {
	clean := filepath.Clean(path)
	for _, existing := range files {
		if filepath.Clean(existing) == clean {
			return files
		}
	}
	return append(files, path)
}
