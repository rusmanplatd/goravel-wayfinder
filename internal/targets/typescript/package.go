package typescript

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

type packageJSONExport struct {
	Types  string `json:"types"`
	Import string `json:"import"`
}

type packageJSONPublishConfig struct {
	Registry string `json:"registry,omitempty"`
	Access   string `json:"access,omitempty"`
	Tag      string `json:"tag,omitempty"`
}

type packageJSON struct {
	Name             string                       `json:"name"`
	Version          string                       `json:"version"`
	Description      string                       `json:"description,omitempty"`
	License          string                       `json:"license,omitempty"`
	Author           string                       `json:"author,omitempty"`
	Repository       string                       `json:"repository,omitempty"`
	Homepage         string                       `json:"homepage,omitempty"`
	Type             string                       `json:"type"`
	Main             string                       `json:"main"`
	Types            string                       `json:"types"`
	Exports          map[string]packageJSONExport `json:"exports"`
	Files            []string                     `json:"files"`
	Scripts          map[string]string            `json:"scripts"`
	Dependencies     map[string]string            `json:"dependencies,omitempty"`
	PeerDependencies map[string]string            `json:"peerDependencies,omitempty"`
	DevDependencies  map[string]string            `json:"devDependencies,omitempty"`
	PublishConfig    *packageJSONPublishConfig    `json:"publishConfig,omitempty"`
}

func renderPackageJSON(opts target.TargetOptions, hasActions, hasRoutes, hasTypes, hasSchemas bool) (string, error) {
	name := strings.TrimSpace(opts.PackageName)
	if name == "" {
		name = "wayfinder-client"
	}
	version := strings.TrimSpace(opts.PackageVersion)
	if version == "" {
		version = "0.1.0"
	}
	desc := strings.TrimSpace(opts.PackageDescription)
	if desc == "" {
		desc = "Auto-generated Goravel Wayfinder TypeScript client."
	}

	exports := map[string]packageJSONExport{
		".": {
			Types:  "./dist/index.d.ts",
			Import: "./dist/index.js",
		},
		"./wayfinder": {
			Types:  "./dist/wayfinder/index.d.ts",
			Import: "./dist/wayfinder/index.js",
		},
		"./*": {
			Types:  "./dist/*.d.ts",
			Import: "./dist/*.js",
		},
	}
	if hasActions {
		exports["./actions"] = packageJSONExport{
			Types:  "./dist/actions/index.d.ts",
			Import: "./dist/actions/index.js",
		}
	}
	if hasRoutes {
		exports["./routes"] = packageJSONExport{
			Types:  "./dist/routes/index.d.ts",
			Import: "./dist/routes/index.js",
		}
	}
	if hasTypes {
		exports["./types"] = packageJSONExport{
			Types:  "./dist/types/index.d.ts",
			Import: "./dist/types/index.js",
		}
	}
	if hasSchemas {
		exports["./schemas"] = packageJSONExport{
			Types:  "./dist/schemas/index.d.ts",
			Import: "./dist/schemas/index.js",
		}
	}

	var peerDeps map[string]string
	if !opts.SkipSchemas {
		peerDeps = map[string]string{
			"zod": opts.OptionString("zod_version", "^4.0.0"),
		}
	}

	devDeps := map[string]string{
		"typescript": opts.OptionString("typescript_version", "^5.7.0"),
	}

	registry := opts.Publish.Registry
	if len(opts.Publish.Registries) > 1 {
		registry = ""
	}

	var pubCfg *packageJSONPublishConfig
	if registry != "" || opts.Publish.Access != "" || opts.Publish.Tag != "" {
		pubCfg = &packageJSONPublishConfig{
			Registry: registry,
			Access:   opts.Publish.Access,
			Tag:      opts.Publish.Tag,
		}
	}

	pkg := packageJSON{
		Name:             name,
		Version:          version,
		Description:      desc,
		License:          strings.TrimSpace(opts.PackageLicense),
		Author:           strings.TrimSpace(opts.PackageAuthor),
		Repository:       strings.TrimSpace(opts.PackageRepository),
		Homepage:         strings.TrimSpace(opts.PackageHomepage),
		Type:             "module",
		Main:             "./dist/index.js",
		Types:            "./dist/index.d.ts",
		Exports:          exports,
		Files:            []string{"dist", "index.html", "wayfinder-runtime", "README.md"},
		Scripts:          map[string]string{"build": "tsc"},
		PeerDependencies: peerDeps,
		DevDependencies:  devDeps,
		PublishConfig:    pubCfg,
	}

	raw, err := json.MarshalIndent(pkg, "", "  ")
	if err != nil {
		return "", err
	}
	return string(raw) + "\n", nil
}

func renderTSConfigJSON() string {
	return `{
  "compilerOptions": {
    "target": "ES2022",
    "module": "ESNext",
    "moduleResolution": "Bundler",
    "declaration": true,
    "declarationMap": true,
    "sourceMap": true,
    "outDir": "./dist",
    "rootDir": ".",
    "strict": true,
    "esModuleInterop": true,
    "skipLibCheck": true
  },
  "include": [
    "index.ts",
    "wayfinder/**/*.ts",
    "actions/**/*.ts",
    "routes/**/*.ts",
    "types/**/*.ts",
    "schemas/**/*.ts"
  ],
  "exclude": [
    "dist",
    "node_modules",
    "wayfinder-runtime"
  ]
}
`
}

func renderRootIndexTS(hasActions, hasRoutes, hasTypes bool) string {
	var b strings.Builder
	b.WriteString("// This file is auto-generated by goravel-wayfinder. Do not edit manually.\n")
	b.WriteString("export * from './wayfinder'\n")
	if hasActions {
		b.WriteString("export * as actions from './actions'\n")
	}
	if hasRoutes {
		b.WriteString("export * as routes from './routes'\n")
	}
	if hasTypes {
		b.WriteString("export * as types from './types'\n")
	}
	return b.String()
}

func hasGeneratedFile(files []string, targetPath string) bool {
	clean := filepath.Clean(targetPath)
	for _, f := range files {
		if filepath.Clean(f) == clean {
			return true
		}
	}
	return false
}
