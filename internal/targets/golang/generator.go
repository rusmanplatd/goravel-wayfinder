package golang

import (
	"path/filepath"
	"sort"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

// Generator emits a standalone zero-dependency Go net/http client module.
type Generator struct{}

// New returns a new Go/net/http target generator.
func New() *Generator {
	return &Generator{}
}

func (g *Generator) Name() string        { return contracts.TargetGo }
func (g *Generator) Aliases() []string   { return []string{"golang"} }
func (g *Generator) DefaultPath() string { return "resources/wayfinder/go" }

func (g *Generator) Generate(shared *target.SharedContext, opts target.TargetOptions) (*contracts.TargetResult, error) {
	outputPath := opts.Path
	if outputPath == "" {
		outputPath = g.DefaultPath()
	}

	modulePath := deriveGoModulePath(opts, shared.ModulePrefix)
	wayfinderDir := filepath.Join(outputPath, "wayfinder")
	typesDir := filepath.Join(outputPath, "types")
	actionsDir := filepath.Join(outputPath, "actions")
	routesDir := filepath.Join(outputPath, "routes")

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

	// 1. Write go.mod.
	goModPath := filepath.Join(outputPath, "go.mod")
	if err := target.WriteFileWithDirs(goModPath, renderGoMod(modulePath, opts)); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, goModPath)

	// 2. Write wayfinder/wayfinder.go runtime.
	runtimePath := filepath.Join(wayfinderDir, "wayfinder.go")
	if err := target.WriteFileWithDirs(runtimePath, wayfinderRuntimeGo); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, runtimePath)

	// 3. Generate Go models & enums under types/.
	typesCount := 0
	var typePkgMap goTypePkgMap
	if !opts.SkipTypes && len(shared.ScannedPkgs) > 0 {
		files, count, pkgMap, err := generateGoTypes(outputPath, modulePath, shared.ScannedPkgs, shared.PkgsByImport)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		typesCount = count
		typePkgMap = pkgMap
	}

	// 4. Generate controller actions under actions/.
	actionsCount := 0
	if !opts.SkipActions {
		files, count, err := generateGoActions(outputPath, modulePath, shared.Routes, typePkgMap)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		actionsCount = count
	}

	// 5. Generate named routes under routes/.
	routesCount := 0
	if !opts.SkipRoutes {
		files, count, err := generateGoNamedRoutes(outputPath, modulePath, shared.Routes, typePkgMap)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		routesCount = count
	}

	sort.Strings(generatedFiles)

	return &contracts.TargetResult{
		Target:         contracts.TargetGo,
		OutputPath:     outputPath,
		ActionsCount:   actionsCount,
		RoutesCount:    routesCount,
		TypesCount:     typesCount,
		SchemasCount:   0,
		GeneratedFiles: generatedFiles,
	}, nil
}
