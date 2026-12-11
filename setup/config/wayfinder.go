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

		// Generate HTML form variants (.form) with method spoofing.
		"with_form": false,

		// Optional Go module prefix to strip from controller handler paths.
		// Auto-detected from go.mod when empty.
		"module_prefix": "",

		// Route path prefixes to exclude from generation (e.g. "/swagger", "/_debug").
		"ignore_prefixes": []string{},

		// Named routes to exclude from generation (supports trailing "*" wildcard).
		"ignore_routes": []string{},
	})
}
