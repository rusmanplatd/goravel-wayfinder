package wayfinder

import (
	"context"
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
	"github.com/rusmanplatd/goravel-wayfinder/internal/publisher"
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
	runner     publisher.Runner
}

func NewWayfinder(cfg config.Config, router route.Route) *Wayfinder {
	w := &Wayfinder{
		config: cfg,
		router: router,
		byName: make(map[string]target.Generator),
		runner: publisher.OSRunner{},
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
		base.PackageVersion = strings.TrimSpace(w.config.GetString("wayfinder.package_version", ""))
		base.PackageLicense = strings.TrimSpace(w.config.GetString("wayfinder.package_license", ""))
		base.PackageAuthor = strings.TrimSpace(w.config.GetString("wayfinder.package_author", ""))
		base.PackageRepository = strings.TrimSpace(w.config.GetString("wayfinder.package_repository", ""))
		base.PackageHomepage = strings.TrimSpace(w.config.GetString("wayfinder.package_homepage", ""))
		if rawPublish, ok := w.config.Get("wayfinder.publish").(map[string]any); ok {
			applyPublishConfigMap(&base.Publish, rawPublish)
		}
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
		if opt.PackageVersion != "" {
			base.PackageVersion = opt.PackageVersion
		}
		if opt.PackageLicense != "" {
			base.PackageLicense = opt.PackageLicense
		}
		if opt.PackageAuthor != "" {
			base.PackageAuthor = opt.PackageAuthor
		}
		if opt.PackageRepository != "" {
			base.PackageRepository = opt.PackageRepository
		}
		if opt.PackageHomepage != "" {
			base.PackageHomepage = opt.PackageHomepage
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
		case "package_license":
			if v, ok := rawVal.(string); ok && v != "" {
				t.PackageLicense = v
			}
		case "package_author":
			if v, ok := rawVal.(string); ok && v != "" {
				t.PackageAuthor = v
			}
		case "package_repository":
			if v, ok := rawVal.(string); ok && v != "" {
				t.PackageRepository = v
			}
		case "package_homepage":
			if v, ok := rawVal.(string); ok && v != "" {
				t.PackageHomepage = v
			}
		case "publish":
			if pm, ok := rawVal.(map[string]any); ok {
				applyPublishConfigMap(&t.Publish, pm)
			}
		default:
			t.Options[k] = rawVal
		}
	}
}

func applyPublishConfigMap(dst *contracts.PublishConfig, m map[string]any) {
	if dst == nil || m == nil {
		return
	}
	for k, rawVal := range m {
		switch k {
		case "registry":
			if v, ok := rawVal.(string); ok && strings.TrimSpace(v) != "" {
				dst.Registry = strings.TrimSpace(v)
			}
		case "repository":
			if v, ok := rawVal.(string); ok && strings.TrimSpace(v) != "" {
				dst.Repository = strings.TrimSpace(v)
			}
		case "branch":
			if v, ok := rawVal.(string); ok && strings.TrimSpace(v) != "" {
				dst.Branch = strings.TrimSpace(v)
			}
		case "tag":
			if v, ok := rawVal.(string); ok && strings.TrimSpace(v) != "" {
				dst.Tag = strings.TrimSpace(v)
			}
		case "tag_prefix":
			if v, ok := rawVal.(string); ok {
				dst.TagPrefix = v
			}
		case "access":
			if v, ok := rawVal.(string); ok && strings.TrimSpace(v) != "" {
				dst.Access = strings.TrimSpace(v)
			}
		case "tool":
			if v, ok := rawVal.(string); ok && strings.TrimSpace(v) != "" {
				dst.Tool = strings.TrimSpace(v)
			}
		case "token_env":
			if v, ok := rawVal.(string); ok && strings.TrimSpace(v) != "" {
				dst.TokenEnv = strings.TrimSpace(v)
			}
		case "username_env":
			if v, ok := rawVal.(string); ok && strings.TrimSpace(v) != "" {
				dst.UsernameEnv = strings.TrimSpace(v)
			}
		case "password_env":
			if v, ok := rawVal.(string); ok && strings.TrimSpace(v) != "" {
				dst.PasswordEnv = strings.TrimSpace(v)
			}
		case "scope":
			if v, ok := rawVal.(string); ok && strings.TrimSpace(v) != "" {
				dst.Scope = strings.TrimSpace(v)
			}
		case "extra_args":
			if v, ok := rawVal.([]string); ok && len(v) > 0 {
				dst.ExtraArgs = append([]string(nil), v...)
			}
		case "registries":
			switch regs := rawVal.(type) {
			case map[string]any:
				if dst.Registries == nil {
					dst.Registries = make(map[string]contracts.PublishConfig, len(regs))
				}
				for rawName, rawEntry := range regs {
					name := strings.TrimSpace(rawName)
					if name == "" {
						continue
					}
					if em, ok := rawEntry.(map[string]any); ok {
						entry := dst.Registries[name]
						applyPublishConfigMap(&entry, em)
						entry.Registries = nil
						dst.Registries[name] = entry
					}
				}
			case map[string]map[string]any:
				if dst.Registries == nil {
					dst.Registries = make(map[string]contracts.PublishConfig, len(regs))
				}
				for rawName, em := range regs {
					name := strings.TrimSpace(rawName)
					if name == "" {
						continue
					}
					entry := dst.Registries[name]
					applyPublishConfigMap(&entry, em)
					entry.Registries = nil
					dst.Registries[name] = entry
				}
			}
		}
	}
}

func mergePublishConfig(dst *contracts.PublishConfig, src contracts.PublishConfig) {
	if src.Registry != "" {
		dst.Registry = src.Registry
	}
	if src.Repository != "" {
		dst.Repository = src.Repository
	}
	if src.Branch != "" {
		dst.Branch = src.Branch
	}
	if src.Tag != "" {
		dst.Tag = src.Tag
	}
	if src.TagPrefix != "" {
		dst.TagPrefix = src.TagPrefix
	}
	if src.Access != "" {
		dst.Access = src.Access
	}
	if src.Tool != "" {
		dst.Tool = src.Tool
	}
	if src.TokenEnv != "" {
		dst.TokenEnv = src.TokenEnv
	}
	if src.UsernameEnv != "" {
		dst.UsernameEnv = src.UsernameEnv
	}
	if src.PasswordEnv != "" {
		dst.PasswordEnv = src.PasswordEnv
	}
	if src.Scope != "" {
		dst.Scope = src.Scope
	}
	if len(src.ExtraArgs) > 0 {
		dst.ExtraArgs = append([]string(nil), src.ExtraArgs...)
	}
	if len(src.Registries) > 0 {
		if dst.Registries == nil {
			dst.Registries = make(map[string]contracts.PublishConfig, len(src.Registries))
		}
		for rawName, regCfg := range src.Registries {
			name := strings.TrimSpace(rawName)
			if name == "" {
				continue
			}
			existing := dst.Registries[name]
			mergePublishConfig(&existing, regCfg)
			existing.Registries = nil
			dst.Registries[name] = existing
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
	if ov.PackageLicense != "" {
		t.PackageLicense = ov.PackageLicense
	}
	if ov.PackageAuthor != "" {
		t.PackageAuthor = ov.PackageAuthor
	}
	if ov.PackageRepository != "" {
		t.PackageRepository = ov.PackageRepository
	}
	if ov.PackageHomepage != "" {
		t.PackageHomepage = ov.PackageHomepage
	}
	mergePublishConfig(&t.Publish, ov.Publish)
	if len(ov.Options) > 0 {
		if t.Options == nil {
			t.Options = make(map[string]any, len(ov.Options))
		}
		for k, v := range ov.Options {
			t.Options[k] = v
		}
	}
}

type resolvedPublishRegistry struct {
	Name   string
	Config contracts.PublishConfig
}

func inheritPublishConfig(parent, child contracts.PublishConfig, opts contracts.PublishOptions) contracts.PublishConfig {
	base := parent
	base.Registries = nil
	if len(parent.ExtraArgs) > 0 {
		base.ExtraArgs = append([]string(nil), parent.ExtraArgs...)
	}
	mergePublishConfig(&base, child)
	base.Registries = nil
	if opts.Tag != "" {
		base.Tag = opts.Tag
	}
	if opts.Access != "" {
		base.Access = opts.Access
	}
	return base
}

func resolvePublishRegistries(pubCfg contracts.PublishConfig, opts contracts.PublishOptions) ([]resolvedPublishRegistry, error) {
	hasNamed := len(opts.Registries) > 0
	hasAdHoc := strings.TrimSpace(opts.Registry) != ""
	if hasNamed && hasAdHoc {
		return nil, fmt.Errorf("wayfinder: --registries and --registry cannot be used together")
	}

	if hasAdHoc {
		cfg := inheritPublishConfig(pubCfg, contracts.PublishConfig{Registry: strings.TrimSpace(opts.Registry)}, opts)
		return []resolvedPublishRegistry{{Name: "", Config: cfg}}, nil
	}

	if hasNamed {
		available := make([]string, 0, len(pubCfg.Registries))
		for k := range pubCfg.Registries {
			available = append(available, k)
		}
		sort.Strings(available)

		seen := make(map[string]bool, len(opts.Registries))
		out := make([]resolvedPublishRegistry, 0, len(opts.Registries))
		for _, rawName := range opts.Registries {
			name := strings.TrimSpace(rawName)
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			entry, ok := pubCfg.Registries[name]
			if !ok {
				if len(available) == 0 {
					return nil, fmt.Errorf("wayfinder: unknown registry %q (no named registries configured under publish.registries)", name)
				}
				return nil, fmt.Errorf("wayfinder: unknown registry %q (configured registries: %s)", name, strings.Join(available, ", "))
			}
			out = append(out, resolvedPublishRegistry{
				Name:   name,
				Config: inheritPublishConfig(pubCfg, entry, opts),
			})
		}
		if len(out) > 0 {
			return out, nil
		}
	}

	if len(pubCfg.Registries) > 0 {
		names := make([]string, 0, len(pubCfg.Registries))
		for k := range pubCfg.Registries {
			names = append(names, k)
		}
		sort.Strings(names)
		out := make([]resolvedPublishRegistry, 0, len(names))
		for _, name := range names {
			out = append(out, resolvedPublishRegistry{
				Name:   name,
				Config: inheritPublishConfig(pubCfg, pubCfg.Registries[name], opts),
			})
		}
		return out, nil
	}

	return []resolvedPublishRegistry{{
		Name:   "",
		Config: inheritPublishConfig(pubCfg, contracts.PublishConfig{}, opts),
	}}, nil
}

func registryDisplayTarget(cfg contracts.PublishConfig) string {
	if r := strings.TrimSpace(cfg.Registry); r != "" {
		return r
	}
	return strings.TrimSpace(cfg.Repository)
}

// Publish builds and publishes generated target packages to configured registries.
func (w *Wayfinder) Publish(opts ...contracts.PublishOptions) (*contracts.PublishResult, error) {
	var merged contracts.PublishOptions
	for _, opt := range opts {
		if len(opt.Targets) > 0 {
			merged.Targets = opt.Targets
		}
		if opt.Version != "" {
			merged.Version = opt.Version
		}
		if opt.Registry != "" {
			merged.Registry = opt.Registry
		}
		if len(opt.Registries) > 0 {
			merged.Registries = opt.Registries
		}
		if opt.Tag != "" {
			merged.Tag = opt.Tag
		}
		if opt.Access != "" {
			merged.Access = opt.Access
		}
		if opt.DryRun {
			merged.DryRun = true
		}
		if opt.GenerateFirst {
			merged.GenerateFirst = true
		}
		if opt.SkipBuild {
			merged.SkipBuild = true
		}
		if len(opt.TargetOptions) > 0 {
			if merged.TargetOptions == nil {
				merged.TargetOptions = make(map[string]contracts.TargetGenerateOptions, len(opt.TargetOptions))
			}
			for k, v := range opt.TargetOptions {
				merged.TargetOptions[k] = v
			}
		}
	}

	if len(merged.Registries) > 0 && strings.TrimSpace(merged.Registry) != "" {
		return nil, fmt.Errorf("wayfinder: --registries and --registry cannot be used together")
	}

	genOpts := contracts.GenerateOptions{
		Targets:        merged.Targets,
		PackageVersion: merged.Version,
		TargetOptions:  merged.TargetOptions,
	}

	if merged.GenerateFirst {
		if _, err := w.Generate(genOpts); err != nil {
			return nil, err
		}
	}

	resolved, err := w.resolveOptions(genOpts)
	if err != nil {
		return nil, err
	}

	runner := w.runner
	if runner == nil {
		runner = publisher.OSRunner{}
	}

	ctx := context.Background()
	results := make(map[string]*contracts.PublishTargetResult, len(resolved.Targets))
	var aggErrors []string

	for _, t := range resolved.Targets {
		pub, err := publisher.ForTarget(t.Target)
		if err != nil {
			return nil, err
		}

		entries, err := resolvePublishRegistries(t.Publish, merged)
		if err != nil {
			return nil, fmt.Errorf("wayfinder: publish [%s] failed: %w", t.Target, err)
		}

		version := t.PackageVersion
		if merged.Version != "" {
			version = merged.Version
		}
		pkgName := t.PackageName
		if pkgName == "" && t.Target == contracts.TargetGo {
			pkgName = t.OptionString("module_path", "")
		}

		// Pre-flight validate all selected registries before building or uploading.
		for _, entry := range entries {
			in := publisher.TargetPublishInput{
				Target:       t.Target,
				OutputPath:   t.Path,
				PackageName:  pkgName,
				Version:      version,
				StampVersion: merged.Version != "" && !merged.GenerateFirst,
				DryRun:       merged.DryRun,
				SkipBuild:    merged.SkipBuild,
				Publish:      entry.Config,
			}
			if err := pub.Validate(in, runner); err != nil {
				if entry.Name != "" {
					return nil, fmt.Errorf("wayfinder: publish [%s:%s] validation failed: %w", t.Target, entry.Name, err)
				}
				return nil, fmt.Errorf("wayfinder: publish [%s] failed: %w", t.Target, err)
			}
		}

		if len(entries) == 1 {
			entry := entries[0]
			tr, err := pub.Publish(ctx, publisher.TargetPublishInput{
				Target:       t.Target,
				OutputPath:   t.Path,
				PackageName:  pkgName,
				Version:      version,
				StampVersion: merged.Version != "" && !merged.GenerateFirst,
				DryRun:       merged.DryRun,
				SkipBuild:    merged.SkipBuild,
				Publish:      entry.Config,
			}, runner)
			if err != nil {
				if entry.Name != "" {
					return nil, fmt.Errorf("wayfinder: publish [%s:%s] failed: %w", t.Target, entry.Name, err)
				}
				return nil, fmt.Errorf("wayfinder: publish [%s] failed: %w", t.Target, err)
			}
			tr.Registries = []*contracts.PublishRegistryResult{{
				Name:     entry.Name,
				Registry: tr.Registry,
				DryRun:   tr.DryRun,
				Warnings: tr.Warnings,
				Logs:     tr.Logs,
			}}
			results[t.Target] = tr
			continue
		}

		// Multi-registry: build and stamp once (entry 0), then publish to remaining registries with continue-on-error.
		agg := &contracts.PublishTargetResult{
			Target:      t.Target,
			PackageName: pkgName,
			Version:     version,
			OutputPath:  t.Path,
			DryRun:      merged.DryRun,
			Registries:  make([]*contracts.PublishRegistryResult, 0, len(entries)),
		}
		var registryLabels []string
		var allLogs []string
		var targetErrs []string

		for i, entry := range entries {
			tr, err := pub.Publish(ctx, publisher.TargetPublishInput{
				Target:       t.Target,
				OutputPath:   t.Path,
				PackageName:  pkgName,
				Version:      version,
				StampVersion: (merged.Version != "" && !merged.GenerateFirst) && i == 0,
				DryRun:       merged.DryRun,
				SkipBuild:    merged.SkipBuild || i > 0,
				Publish:      entry.Config,
			}, runner)
			if err != nil {
				agg.Registries = append(agg.Registries, &contracts.PublishRegistryResult{
					Name:     entry.Name,
					Registry: registryDisplayTarget(entry.Config),
					DryRun:   merged.DryRun,
					Error:    err.Error(),
				})
				targetErrs = append(targetErrs, fmt.Sprintf("[%s:%s] %v", t.Target, entry.Name, err))
				continue
			}

			if tr.PackageName != "" {
				agg.PackageName = tr.PackageName
			}
			if tr.Version != "" {
				agg.Version = tr.Version
			}
			if len(agg.Artifacts) == 0 && len(tr.Artifacts) > 0 {
				agg.Artifacts = tr.Artifacts
			}
			if tr.Registry != "" {
				registryLabels = append(registryLabels, tr.Registry)
			}
			if len(tr.Warnings) > 0 {
				agg.Warnings = append(agg.Warnings, tr.Warnings...)
			}
			if strings.TrimSpace(tr.Logs) != "" {
				allLogs = append(allLogs, tr.Logs)
			}
			agg.Registries = append(agg.Registries, &contracts.PublishRegistryResult{
				Name:     entry.Name,
				Registry: tr.Registry,
				DryRun:   tr.DryRun,
				Warnings: tr.Warnings,
				Logs:     tr.Logs,
			})
		}

		agg.Registry = strings.Join(registryLabels, ", ")
		agg.Logs = strings.Join(allLogs, "\n")
		results[t.Target] = agg
		if len(targetErrs) > 0 {
			aggErrors = append(aggErrors, targetErrs...)
		}
	}

	pubResult := &contracts.PublishResult{
		DryRun:  merged.DryRun,
		Targets: results,
	}
	if len(aggErrors) > 0 {
		return pubResult, fmt.Errorf("wayfinder: publish failed for one or more registries: %s", strings.Join(aggErrors, "; "))
	}
	return pubResult, nil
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
