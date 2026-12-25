package wayfinder

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
)

func (w *Wayfinder) generateDartTarget(
	shared resolvedOptions,
	target resolvedTargetOptions,
	routes []*Route,
	scannedPkgs []*scannedPackage,
	pkgsByImport map[string]*scannedPackage,
) (*contracts.TargetResult, error) {
	outputPath := target.Path
	if outputPath == "" {
		outputPath = "resources/dart"
	}

	pkgName := deriveDartPackageName(target.PackageName, outputPath, shared.ModulePrefix)
	libDir := filepath.Join(outputPath, "lib")
	srcDir := filepath.Join(libDir, "src")

	wayfinderDir := filepath.Join(srcDir, "wayfinder")
	typesDir := filepath.Join(srcDir, "types")
	actionsDir := filepath.Join(srcDir, "actions")
	routesDir := filepath.Join(srcDir, "routes")

	// Clean managed subdirectories under lib/src/ so stale generated files are removed.
	if err := os.RemoveAll(wayfinderDir); err != nil {
		return nil, fmt.Errorf("wayfinder: failed to clean %s: %w", wayfinderDir, err)
	}
	if !target.SkipTypes {
		if err := os.RemoveAll(typesDir); err != nil {
			return nil, fmt.Errorf("wayfinder: failed to clean %s: %w", typesDir, err)
		}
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

	var generatedFiles []string

	// 1. Write pubspec.yaml.
	pubspecPath := filepath.Join(outputPath, "pubspec.yaml")
	if err := writeFileWithDirs(pubspecPath, renderDartPubspec(target, pkgName)); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, pubspecPath)

	// 2. Write Dart core runtime and Dio HTTP client runtime.
	runtimePath := filepath.Join(wayfinderDir, "wayfinder.dart")
	if err := writeFileWithDirs(runtimePath, wayfinderRuntimeDart); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, runtimePath)

	httpRuntimePath := filepath.Join(wayfinderDir, "http_client.dart")
	if err := writeFileWithDirs(httpRuntimePath, wayfinderHttpRuntimeDart); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, httpRuntimePath)

	// 3. Generate Dart models & enums under lib/src/types/.
	typesCount := 0
	hasTypes := false
	var dartTypeFiles dartTypeFileMap
	if !target.SkipTypes && len(scannedPkgs) > 0 {
		files, count, fileMap, err := generateDartTypes(typesDir, scannedPkgs, pkgsByImport)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		typesCount = count
		hasTypes = len(files) > 0
		dartTypeFiles = fileMap
	}
	// 4. Generate Dart controller actions under lib/src/actions/.
	actionsCount := 0
	hasActions := false
	if !target.SkipActions {
		files, count, err := generateDartActions(actionsDir, runtimePath, httpRuntimePath, routes, pkgsByImport, dartTypeFiles)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		actionsCount = count
		hasActions = len(files) > 0
	}

	// 5. Generate Dart named routes under lib/src/routes/.
	routesCount := 0
	hasRoutes := false
	if !target.SkipRoutes {
		files, count, err := generateDartNamedRoutes(routesDir, runtimePath, httpRuntimePath, routes, pkgsByImport, dartTypeFiles)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		routesCount = count
		hasRoutes = len(files) > 0
	}

	// 4. Write public package barrel lib/<package_name>.dart.
	barrelPath := filepath.Join(libDir, pkgName+".dart")
	if err := writeFileWithDirs(barrelPath, renderDartPackageBarrel(pkgName, hasTypes, hasActions, hasRoutes)); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, barrelPath)

	sort.Strings(generatedFiles)

	return &contracts.TargetResult{
		Target:         contracts.TargetDart,
		OutputPath:     outputPath,
		ActionsCount:   actionsCount,
		RoutesCount:    routesCount,
		TypesCount:     typesCount,
		SchemasCount:   0,
		GeneratedFiles: generatedFiles,
	}, nil
}
