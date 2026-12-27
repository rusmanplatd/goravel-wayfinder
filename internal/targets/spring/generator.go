package spring

import (
	"path/filepath"
	"sort"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/javashared"
)

// Generator emits a standalone Gradle Java 17+ client library using Spring Framework 6.1+ RestClient and Jackson.
type Generator struct{}

// New returns a new Spring RestClient target generator.
func New() *Generator {
	return &Generator{}
}

func (g *Generator) Name() string        { return contracts.TargetSpring }
func (g *Generator) Aliases() []string   { return []string{"spring-restclient"} }
func (g *Generator) DefaultPath() string { return "resources/wayfinder/spring" }

func (g *Generator) Generate(shared *target.SharedContext, opts target.TargetOptions) (*contracts.TargetResult, error) {
	outputPath := opts.Path
	if outputPath == "" {
		outputPath = g.DefaultPath()
	}

	basePkg := javashared.DeriveJavaPackage(opts, shared.ModulePrefix)
	projectName := javashared.DeriveProjectName(opts, outputPath, "wayfinder-spring-client")
	javaSrcRoot := filepath.Join(outputPath, "src", "main", "java")
	pkgRoot := filepath.Join(javaSrcRoot, javashared.PackageToDir(basePkg))

	wayfinderDir := filepath.Join(pkgRoot, "wayfinder")
	typesDir := filepath.Join(pkgRoot, "types")
	actionsDir := filepath.Join(pkgRoot, "actions")
	routesDir := filepath.Join(pkgRoot, "routes")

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

	// 1. Gradle manifests
	settingsPath := filepath.Join(outputPath, "settings.gradle.kts")
	if err := target.WriteFileWithDirs(settingsPath, javashared.RenderSettingsGradle(projectName)); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, settingsPath)

	buildPath := filepath.Join(outputPath, "build.gradle.kts")
	if err := target.WriteFileWithDirs(buildPath, renderSpringBuildGradle(opts, basePkg)); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, buildPath)

	// 2. Shared + Spring RestClient runtime
	sharedFiles, err := javashared.WriteSharedRuntime(wayfinderDir, basePkg)
	if err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, sharedFiles...)

	clientFiles, err := writeSpringClientFiles(wayfinderDir, basePkg)
	if err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, clientFiles...)

	// 3. Java record models & enums
	typesCount := 0
	var typePkgMap javashared.TypePkgMap
	if !opts.SkipTypes && len(shared.ScannedPkgs) > 0 {
		files, count, pkgMap, err := javashared.GenerateTypes(javaSrcRoot, basePkg, shared.ScannedPkgs, shared.PkgsByImport)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		typesCount = count
		typePkgMap = pkgMap
	}

	// 4. Controller actions
	actionsCount := 0
	if !opts.SkipActions {
		files, count, err := generateSpringActions(javaSrcRoot, basePkg, shared.Routes, typePkgMap)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		actionsCount = count
	}

	// 5. Named routes
	routesCount := 0
	if !opts.SkipRoutes {
		files, count, err := generateSpringNamedRoutes(javaSrcRoot, basePkg, shared.Routes, typePkgMap)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		routesCount = count
	}

	sort.Strings(generatedFiles)

	return &contracts.TargetResult{
		Target:         contracts.TargetSpring,
		OutputPath:     outputPath,
		ActionsCount:   actionsCount,
		RoutesCount:    routesCount,
		TypesCount:     typesCount,
		SchemasCount:   0,
		GeneratedFiles: generatedFiles,
	}, nil
}
