package swift

import (
	"path/filepath"
	"sort"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

// Generator emits a standalone zero-dependency Swift Package Manager URLSession client.
type Generator struct{}

// New returns a new Swift/URLSession target generator.
func New() *Generator {
	return &Generator{}
}

func (g *Generator) Name() string        { return contracts.TargetSwift }
func (g *Generator) Aliases() []string   { return nil }
func (g *Generator) DefaultPath() string { return "resources/wayfinder/swift" }

func (g *Generator) Generate(shared *target.SharedContext, opts target.TargetOptions) (*contracts.TargetResult, error) {
	outputPath := opts.Path
	if outputPath == "" {
		outputPath = g.DefaultPath()
	}

	pkgName := deriveSwiftPackageName(opts, outputPath, shared.ModulePrefix)
	sourcesRoot := filepath.Join(outputPath, "Sources", pkgName)

	wayfinderDir := filepath.Join(sourcesRoot, "Wayfinder")
	typesDir := filepath.Join(sourcesRoot, "Types")
	actionsDir := filepath.Join(sourcesRoot, "Actions")
	routesDir := filepath.Join(sourcesRoot, "Routes")

	cleanDirs := []string{wayfinderDir}
	if !opts.SkipTypes {
		cleanDirs = append(cleanDirs, typesDir)
	}
	if !opts.SkipActions {
		cleanDirs = append(cleanDirs, actionsDir)
	}
	if !opts.SkipRoutes {
		cleanDirs = append(cleanDirs, routesDir)
	}
	if err := target.CleanManagedDirs(cleanDirs...); err != nil {
		return nil, err
	}

	var generatedFiles []string

	// 1. Write Package.swift.
	packageSwiftPath := filepath.Join(outputPath, "Package.swift")
	if err := target.WriteFileWithDirs(packageSwiftPath, renderPackageSwift(pkgName, opts)); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, packageSwiftPath)

	// 2. Write Wayfinder.swift and WayfinderClient.swift runtimes.
	runtimePath := filepath.Join(wayfinderDir, "Wayfinder.swift")
	if err := target.WriteFileWithDirs(runtimePath, wayfinderRuntimeSwift); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, runtimePath)

	clientPath := filepath.Join(wayfinderDir, "WayfinderClient.swift")
	if err := target.WriteFileWithDirs(clientPath, wayfinderClientSwift); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, clientPath)

	syms := buildSwiftSymbolTable(shared.ScannedPkgs)

	// 3. Generate Codable & Sendable models/enums under Sources/<PackageName>/Types/.
	typesCount := 0
	if !opts.SkipTypes && len(shared.ScannedPkgs) > 0 {
		files, count, err := generateSwiftTypes(typesDir, shared.ScannedPkgs, shared.PkgsByImport, syms)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		typesCount = count
	}

	// 4. Generate controller actions under Sources/<PackageName>/Actions/.
	actionsCount := 0
	if !opts.SkipActions {
		files, count, err := generateSwiftActions(actionsDir, shared.Routes, syms)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		actionsCount = count
	}

	// 5. Generate named routes under Sources/<PackageName>/Routes/.
	routesCount := 0
	if !opts.SkipRoutes {
		files, count, err := generateSwiftNamedRoutes(routesDir, shared.Routes, syms)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		routesCount = count
	}

	sort.Strings(generatedFiles)

	return &contracts.TargetResult{
		Target:         contracts.TargetSwift,
		OutputPath:     outputPath,
		ActionsCount:   actionsCount,
		RoutesCount:    routesCount,
		TypesCount:     typesCount,
		SchemasCount:   0,
		GeneratedFiles: generatedFiles,
	}, nil
}
