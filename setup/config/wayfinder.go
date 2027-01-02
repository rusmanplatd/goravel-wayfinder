package config

import (
	"github.com/goravel/framework/facades"
)

func init() {
	config := facades.Config()
	config.Add("wayfinder", map[string]any{
		// Base output directory for the default "ts" target (overridable per target below).
		"path": "resources/wayfinder/ts",

		// Skip generating controller action files.
		"skip_actions": false,

		// Skip generating named route files.
		"skip_routes": false,

		// Skip generating typed models/enums for models, HTTP requests, responses, etc.
		"skip_types": false,

		// Skip generating Zod validation schemas for models and FormRequests (TypeScript target).
		"skip_schemas": false,

		// Generate HTML form variants (.form) with method spoofing (TypeScript target).
		"with_form": true,

		// Generate fetch-based HTTP client helpers (.fetch) on actions and routes (TypeScript target).
		"with_http": true,

		// Generate an interactive HTML file explorer at <path>/wayfinder/explorer.html (TypeScript target).
		"with_docs": true,

		// Go source directories, globs, or external Go module package paths (supports "..." suffix)
		// to scan for exported structs, enums, constants, and FormRequests.
		// Example external package: "github.com/acme/goravel-billing/models"
		"type_paths": []string{
			"app/models",
			"app/http/requests",
			"app/http/responses",
			"modules/*/models",
			"modules/*/http/requests",
			"modules/*/http/responses",
		},

		// Optional Go module prefix to strip from controller handler paths.
		// Auto-detected from go.mod when empty.
		"module_prefix": "",

		// Route path prefixes to exclude from generation (e.g. "/swagger", "/_debug").
		"ignore_prefixes": []string{},

		// Named routes to exclude from generation (supports trailing "*" wildcard).
		"ignore_routes": []string{},

		// Optional shared package metadata defaults inherited by all targets
		// (overridable per target under "targets").
		// "package_version":    "0.1.0",
		// "package_license":    "MIT",
		// "package_author":     "Acme Corp <dev@acme.dev>",
		// "package_repository": "https://github.com/acme/api-clients",
		// "package_homepage":   "https://docs.acme.dev",

		// Optional multi-target configuration. When omitted or empty, Wayfinder
		// defaults to generating only the "ts" target.
		// Supported targets: "ts", "dart", "kotlin", "ktor" ("kotlin-ktor"), "go" ("golang"), "swift", "alamofire" ("swift-alamofire"), "java" ("apache-httpclient"), "spring" ("spring-restclient"), "python" ("requests", "python-requests"), "aiohttp" ("python-aiohttp").
		//
		// Example:
		// "targets": map[string]any{
		// 	"ts": map[string]any{
		// 		"path":                "resources/wayfinder/ts",
		// 		"package_name":        "@acme/wayfinder-client",
		// 		"package_version":     "0.1.0",
		// 		"package_description": "Auto-generated Goravel Wayfinder TypeScript client.",
		// 		"publish": map[string]any{
		// 			"access": "public", // shared default inherited by all entries below
		// 			"registries": map[string]any{
		// 				"npm": map[string]any{
		// 					"registry":  "https://registry.npmjs.org",
		// 					"token_env": "NPM_TOKEN",
		// 				},
		// 				"github": map[string]any{
		// 					"registry":  "https://npm.pkg.github.com",
		// 					"token_env": "GITHUB_TOKEN",
		// 				},
		// 			},
		// 		},
		// 	},
		// 	"dart": map[string]any{
		// 		"path":                "resources/wayfinder/dart",
		// 		"package_name":        "wayfinder_client",
		// 		"package_version":     "0.1.0",
		// 		"package_description": "Auto-generated Goravel Wayfinder Dart/Dio client.",
		// 		"dio_version":         "^5.7.0",
		// 		"sdk_constraint":      ">=3.0.0 <4.0.0",
		// 		"publish": map[string]any{
		// 			"registry":  "https://pub.internal.acme.dev",
		// 			"token_env": "PUB_TOKEN",
		// 		},
		// 	},
		// 	"kotlin": map[string]any{
		// 		"path":             "resources/wayfinder/kotlin",
		// 		"kotlin_package":   "com.example.wayfinder",
		// 		"retrofit_version": "2.11.0",
		// 		"publish": map[string]any{
		// 			"registry":     "https://maven.pkg.github.com/acme/wayfinder",
		// 			"username_env": "GITHUB_ACTOR",
		// 			"password_env": "GITHUB_TOKEN",
		// 		},
		// 	},
		// 	"ktor": map[string]any{
		// 		"path":           "resources/wayfinder/ktor",
		// 		"kotlin_package": "com.example.wayfinder",
		// 		"ktor_version":   "3.1.0",
		// 	},
		// 	"go": map[string]any{
		// 		"path":        "resources/wayfinder/go",
		// 		"module_path": "github.com/example/wayfinder-client",
		// 		"go_version":  "1.22",
		// 		"publish": map[string]any{
		// 			"repository": "git@github.com:example/wayfinder-client.git",
		// 			"branch":     "main",
		// 		},
		// 	},
		// 	"swift": map[string]any{
		// 		"path":                "resources/wayfinder/swift",
		// 		"package_name":        "WayfinderClient",
		// 		"swift_tools_version": "5.9",
		// 		"publish": map[string]any{
		// 			"repository": "git@github.com:example/wayfinder-swift.git",
		// 			"branch":     "main",
		// 		},
		// 	},
		// 	"alamofire": map[string]any{
		// 		"path":              "resources/wayfinder/alamofire",
		// 		"package_name":      "WayfinderAlamofireClient",
		// 		"alamofire_version": "5.10.0",
		// 	},
		// 	"java": map[string]any{
		// 		"path":                "resources/wayfinder/java",
		// 		"java_package":        "com.example.wayfinder",
		// 		"httpclient5_version": "5.4.1",
		// 	},
		// 	"spring": map[string]any{
		// 		"path":           "resources/wayfinder/spring",
		// 		"java_package":   "com.example.wayfinder",
		// 		"spring_version": "6.2.1",
		// 	},
		// 	"python": map[string]any{
		// 		"path":             "resources/wayfinder/python",
		// 		"package_name":     "wayfinder_client",
		// 		"python_requires":  ">=3.10",
		// 		"pydantic_version": ">=2.0,<3.0",
		// 		"requests_version": ">=2.31,<3.0",
		// 		"publish": map[string]any{
		// 			"registry":  "https://pypi.internal.acme.dev/simple/",
		// 			"token_env": "PYPI_TOKEN",
		// 		},
		// 	},
		// 	"aiohttp": map[string]any{
		// 		"path":             "resources/wayfinder/aiohttp",
		// 		"package_name":     "wayfinder_aiohttp_client",
		// 		"python_requires":  ">=3.10",
		// 		"pydantic_version": ">=2.0,<3.0",
		// 		"aiohttp_version":  ">=3.9,<4.0",
		// 	},
		// },
	})
}
