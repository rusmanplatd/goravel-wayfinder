package alamofire

import (
	"fmt"
	"path/filepath"
	"sort"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/swiftshared"
)

// Generator emits a standalone Swift Package Manager client using Alamofire 5.10+ and Swift Concurrency.
type Generator struct{}

// New returns a new Swift/Alamofire target generator.
func New() *Generator {
	return &Generator{}
}

func (g *Generator) Name() string        { return contracts.TargetAlamofire }
func (g *Generator) Aliases() []string   { return []string{"swift-alamofire"} }
func (g *Generator) DefaultPath() string { return "resources/wayfinder/alamofire" }

func (g *Generator) Generate(shared *target.SharedContext, opts target.TargetOptions) (*contracts.TargetResult, error) {
	outputPath := opts.Path
	if outputPath == "" {
		outputPath = g.DefaultPath()
	}

	pkgName := swiftshared.DerivePackageName(opts, outputPath, shared.ModulePrefix)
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

	// 1. Package.swift declaring Alamofire dependency
	packageSwiftPath := filepath.Join(outputPath, "Package.swift")
	if err := target.WriteFileWithDirs(packageSwiftPath, renderAlamofirePackageSwift(pkgName, opts)); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, packageSwiftPath)

	// 2. Shared Wayfinder.swift + Alamofire WayfinderClient.swift
	runtimePath := filepath.Join(wayfinderDir, "Wayfinder.swift")
	if err := target.WriteFileWithDirs(runtimePath, swiftshared.WayfinderRuntimeSwift); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, runtimePath)

	clientPath := filepath.Join(wayfinderDir, "WayfinderClient.swift")
	if err := target.WriteFileWithDirs(clientPath, alamofireClientSwift); err != nil {
		return nil, err
	}
	generatedFiles = append(generatedFiles, clientPath)

	syms := swiftshared.BuildSymbolTable(shared.ScannedPkgs)

	// 3. Shared Codable & Sendable models/enums
	typesCount := 0
	if !opts.SkipTypes && len(shared.ScannedPkgs) > 0 {
		files, count, err := swiftshared.GenerateTypes(typesDir, shared.ScannedPkgs, shared.PkgsByImport, syms)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		typesCount = count
	}

	// 4. Shared controller action namespaces
	actionsCount := 0
	if !opts.SkipActions {
		files, count, err := swiftshared.GenerateActions(actionsDir, shared.Routes, syms)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		actionsCount = count
	}

	// 5. Shared named route namespaces
	routesCount := 0
	if !opts.SkipRoutes {
		files, count, err := swiftshared.GenerateNamedRoutes(routesDir, shared.Routes, syms)
		if err != nil {
			return nil, err
		}
		generatedFiles = append(generatedFiles, files...)
		routesCount = count
	}

	sort.Strings(generatedFiles)

	return &contracts.TargetResult{
		Target:         contracts.TargetAlamofire,
		OutputPath:     outputPath,
		ActionsCount:   actionsCount,
		RoutesCount:    routesCount,
		TypesCount:     typesCount,
		SchemasCount:   0,
		GeneratedFiles: generatedFiles,
	}, nil
}

func renderAlamofirePackageSwift(pkgName string, opts target.TargetOptions) string {
	toolsVer := opts.OptionString("swift_tools_version", "5.9")
	iosVer := opts.OptionString("ios_version", ".v15")
	macosVer := opts.OptionString("macos_version", ".v12")
	afVer := opts.OptionString("alamofire_version", "5.10.0")

	return fmt.Sprintf(`// swift-tools-version: %s
import PackageDescription

let package = Package(
    name: %q,
    platforms: [
        .iOS(%s),
        .macOS(%s),
    ],
    products: [
        .library(
            name: %q,
            targets: [%q]
        ),
    ],
    dependencies: [
        .package(url: "https://github.com/Alamofire/Alamofire.git", from: %q),
    ],
    targets: [
        .target(
            name: %q,
            dependencies: [
                .product(name: "Alamofire", package: "Alamofire"),
            ],
            path: "Sources/%s"
        ),
    ]
)
`, toolsVer, pkgName, iosVer, macosVer, pkgName, pkgName, afVer, pkgName, pkgName)
}
