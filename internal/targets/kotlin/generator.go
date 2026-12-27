package kotlin

import (
	"path/filepath"
	"sort"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

// Generator emits a standalone Gradle Kotlin / Retrofit client library.
type Generator struct{}

// New returns a new Kotlin/Retrofit target generator.
func New() *Generator {
	return &Generator{}
}

func (g *Generator) Name() string        { return contracts.TargetKotlin }
func (g *Generator) Aliases() []string   { return nil }
func (g *Generator) DefaultPath() string { return "resources/wayfinder/kotlin" }

func (g *Generator) Generate(shared *target.SharedContext, opts target.TargetOptions) (*contracts.TargetResult, error) {
	outputPath := opts.Path
	if outputPath == "" {
		outputPath = g.DefaultPath()
	}

	basePkg := deriveKotlinPackage(opts, shared.ModulePrefix)
	projectName := deriveKotlinProjectName(opts, outputPath)
	kotlinSrcRoot := filepath.Join(outputPath, "src", "main", "kotlin")
	pkgRoot := filepath.Join(kotlinSrcRoot, kotlinPackageToDir(basePkg))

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

	// 1. Write Gradle manifests.
	settingsPath := filepath.Join(outputPath, "settings.gradle.kts")
	if err := target.WriteFileWithDirs(settingsPath, renderSettingsGradle(projectName)); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, settingsPath)

	buildGradlePath := filepath.Join(outputPath, "build.gradle.kts")
	if err := target.WriteFileWithDirs(buildGradlePath, renderBuildGradle(opts, basePkg)); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, buildGradlePath)

	// 2. Write Kotlin Wayfinder & Retrofit client runtimes.
	runtimePath := filepath.Join(wayfinderDir, "Wayfinder.kt")
	if err := target.WriteFileWithDirs(runtimePath, renderWayfinderRuntimeKt(basePkg)); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, runtimePath)

	clientPath := filepath.Join(wayfinderDir, "WayfinderClient.kt")
	if err := target.WriteFileWithDirs(clientPath, renderWayfinderClientKt(basePkg)); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, clientPath)

	// 3. Generate Kotlin @Serializable models & enums.
	typesCount := 0
	var typePkgMap kotlinTypePkgMap
	if !opts.SkipTypes && len(shared.ScannedPkgs) > 0 {
		files, count, pkgMap, err := generateKotlinTypes(kotlinSrcRoot, basePkg, shared.ScannedPkgs, shared.PkgsByImport)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		typesCount = count
		typePkgMap = pkgMap
	}

	// 4. Generate Retrofit controller actions.
	actionsCount := 0
	if !opts.SkipActions {
		files, count, err := generateKotlinActions(kotlinSrcRoot, basePkg, shared.Routes, typePkgMap)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		actionsCount = count
	}

	// 5. Generate Retrofit named routes.
	routesCount := 0
	if !opts.SkipRoutes {
		files, count, err := generateKotlinNamedRoutes(kotlinSrcRoot, basePkg, shared.Routes, typePkgMap)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		routesCount = count
	}

	sort.Strings(generatedFiles)

	return &contracts.TargetResult{
		Target:         contracts.TargetKotlin,
		OutputPath:     outputPath,
		ActionsCount:   actionsCount,
		RoutesCount:    routesCount,
		TypesCount:     typesCount,
		SchemasCount:   0,
		GeneratedFiles: generatedFiles,
	}, nil
}
