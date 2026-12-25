package config

import (
	"github.com/goravel/framework/facades"
)

func init() {
	config := facades.Config()
	config.Add("wayfinder", map[string]any{
		// Base output directory relative to the application root (or absolute).
		"path": "resources/js",

		// Skip generating controller action files.
		"skip_actions": false,

		// Skip generating named route files.
		"skip_routes": false,

		// Skip generating TypeScript types for models, HTTP requests, responses, etc.
		"skip_types": false,

		// Skip generating Zod validation schemas for models and FormRequests.
		"skip_schemas": false,

		// Generate HTML form variants (.form) with method spoofing.
		"with_form": true,

		// Generate fetch-based HTTP client helpers (.fetch) on actions and routes.
		"with_http": true,

		// Generate an interactive HTML file explorer at <path>/wayfinder/explorer.html.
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

		// Optional multi-target configuration. When omitted or empty, Wayfinder
		// defaults to generating only the "ts" target using the top-level options above.
		// Supported targets: "ts", "dart".
		//
		// Example:
		// "targets": map[string]any{
		// 	"ts": map[string]any{
		// 		"path": "resources/js",
		// 	},
		// 	"dart": map[string]any{
		// 		"path":                "resources/dart",
		// 		"package_name":        "wayfinder_client",
		// 		"package_version":     "0.1.0",
		// 		"package_description": "Auto-generated Goravel Wayfinder Dart/Dio client.",
		// 		"dio_version":         "^5.7.0",
		// 		"sdk_constraint":      ">=3.0.0 <4.0.0",
		// 	},
		// },
	})
}
