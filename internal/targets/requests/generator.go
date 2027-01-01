package requests

import (
	"path/filepath"
	"sort"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/pythonshared"
)

// Generator emits a standalone Python 3.10+ client package using psf/requests and Pydantic v2.
type Generator struct{}

// New returns a new Python psf/requests target generator.
func New() *Generator {
	return &Generator{}
}

func (g *Generator) Name() string        { return contracts.TargetPython }
func (g *Generator) Aliases() []string   { return []string{"requests", "python-requests"} }
func (g *Generator) DefaultPath() string { return "resources/wayfinder/python" }

func (g *Generator) Generate(shared *target.SharedContext, opts target.TargetOptions) (*contracts.TargetResult, error) {
	outputPath := opts.Path
	if outputPath == "" {
		outputPath = g.DefaultPath()
	}

	pkgName := pythonshared.DerivePackageName(opts, "wayfinder_client")
	srcRoot := filepath.Join(outputPath, "src")
	pkgRoot := filepath.Join(srcRoot, pkgName)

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

	// 1. pyproject.toml & py.typed
	requestsVer := opts.OptionString("requests_version", ">=2.31,<3.0")
	pyprojectPath := filepath.Join(outputPath, "pyproject.toml")
	pyproject := pythonshared.RenderPyprojectToml(
		opts,
		pkgName,
		"Auto-generated Goravel Wayfinder Python (requests) client.",
		"requests",
		requestsVer,
	)
	if err := target.WriteFileWithDirs(pyprojectPath, pyproject); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, pyprojectPath)

	manifestInPath := filepath.Join(outputPath, "MANIFEST.in")
	if err := target.WriteFileWithDirs(manifestInPath, pythonshared.RenderManifestIn()); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, manifestInPath)

	pyTypedPath := filepath.Join(pkgRoot, "py.typed")
	if err := target.WriteFileWithDirs(pyTypedPath, ""); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, pyTypedPath)

	// 2. Shared + requests runtime
	sharedFiles, err := pythonshared.WriteSharedRuntime(wayfinderDir)
	if err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, sharedFiles...)

	clientFiles, err := writeRequestsClientFiles(wayfinderDir)
	if err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, clientFiles...)

	// 3. Pydantic v2 models & enums
	typesCount := 0
	var typeModMap pythonshared.TypeModuleMap
	if !opts.SkipTypes && len(shared.ScannedPkgs) > 0 {
		files, count, modMap, err := pythonshared.GenerateTypes(srcRoot, pkgName, shared.ScannedPkgs, shared.PkgsByImport)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		typesCount = count
		typeModMap = modMap
	}

	// 4. Controller actions
	actionsCount := 0
	if !opts.SkipActions {
		files, count, err := generateRequestsActions(srcRoot, pkgName, shared.Routes, typeModMap)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		actionsCount = count
	}

	// 5. Named routes
	routesCount := 0
	if !opts.SkipRoutes {
		files, count, err := generateRequestsNamedRoutes(srcRoot, pkgName, shared.Routes, typeModMap)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		routesCount = count
	}

	// 6. Ensure __init__.py across all package directories
	initFiles, err := pythonshared.EnsurePackageInits(pkgRoot, generatedFiles)
	if err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, initFiles...)

	sort.Strings(generatedFiles)

	return &contracts.TargetResult{
		Target:         g.Name(),
		OutputPath:     outputPath,
		ActionsCount:   actionsCount,
		RoutesCount:    routesCount,
		TypesCount:     typesCount,
		GeneratedFiles: generatedFiles,
	}, nil
}
