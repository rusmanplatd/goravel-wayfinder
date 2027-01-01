package examples

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

func sampleTestRoutes() []*ir.Route {
	return []*ir.Route{
		{
			Methods:      []string{"get", "head"},
			TemplateURL:  "/api/posts",
			Name:         "posts.index",
			Handler:      &ir.ParsedHandler{Controller: "PostController", Method: "Index", PackagePath: "app/http/controllers"},
			ResponseType: &ir.EndpointTypeRef{Parts: []ir.TypeRefPart{{TypeName: "Post"}}},
		},
		{
			Methods:     []string{"get", "head"},
			TemplateURL: "/api/posts/{id}",
			Name:        "posts.show",
			Handler:     &ir.ParsedHandler{Controller: "PostController", Method: "Show", PackagePath: "app/http/controllers"},
			Parameters:  []ir.Parameter{{Name: "id"}},
		},
		{
			Methods:     []string{"post"},
			TemplateURL: "/api/posts",
			Name:        "posts.store",
			Handler:     &ir.ParsedHandler{Controller: "PostController", Method: "Store", PackagePath: "app/http/controllers"},
			RequestType: &ir.EndpointTypeRef{Parts: []ir.TypeRefPart{{TypeName: "CreatePostRequest"}}},
		},
		{
			Methods:     []string{"put", "patch"},
			TemplateURL: "/api/posts/{id}",
			Name:        "posts.update",
			Handler:     &ir.ParsedHandler{Controller: "PostController", Method: "Update", PackagePath: "app/http/controllers"},
			Parameters:  []ir.Parameter{{Name: "id"}},
		},
		{
			Methods:     []string{"delete"},
			TemplateURL: "/api/posts/{id}",
			Name:        "posts.destroy",
			Handler:     &ir.ParsedHandler{Controller: "PostController", Method: "Destroy", PackagePath: "app/http/controllers"},
			Parameters:  []ir.Parameter{{Name: "id"}},
		},
	}
}

func TestRenderReadmeStructureAndRouteCap(t *testing.T) {
	manyRoutes := make([]*ir.Route, 0, 60)
	for i := 1; i <= 60; i++ {
		manyRoutes = append(manyRoutes, &ir.Route{
			Methods:     []string{"get"},
			TemplateURL: fmt.Sprintf("/api/items/%02d", i),
			Name:        fmt.Sprintf("items.r%02d", i),
		})
	}

	md := RenderReadme(Input{
		Target:       contracts.TargetTypeScript,
		OutputPath:   "resources/wayfinder/ts",
		Routes:       manyRoutes,
		ActionsCount: 60,
		RoutesCount:  60,
		TypesCount:   4,
		SchemasCount: 2,
		Options: target.TargetOptions{
			Target:             contracts.TargetTypeScript,
			PackageName:        "acme-web",
			PackageVersion:     "1.2.3",
			PackageDescription: "Custom SDK description.",
			WithDocs:           true,
			WithForm:           true,
			WithHttp:           true,
		},
		GeneratedFiles: []string{
			"resources/wayfinder/ts/wayfinder/index.ts",
			"resources/wayfinder/ts/actions/index.ts",
			"resources/wayfinder/ts/routes/index.ts",
		},
	})

	assert.Contains(t, md, "# acme-web (TypeScript) — Goravel Wayfinder Client")
	assert.Contains(t, md, "Custom SDK description.")
	assert.Contains(t, md, "## Overview")
	assert.Contains(t, md, "## Installation & Setup")
	assert.Contains(t, md, "## Generated Structure")
	assert.Contains(t, md, "## Usage Examples")
	assert.Contains(t, md, "## Routes Summary")
	assert.Contains(t, md, "## Regenerating")
	assert.Contains(t, md, "wayfinder:generate --target=ts")
	assert.Contains(t, md, "...and 10 more routes (60 total)")
	assert.Contains(t, md, "open `index.html`")
}

func TestAllElevenTargetsProduceFiveExamplesAndValidReadme(t *testing.T) {
	allTargets := []struct {
		name           string
		opts           target.TargetOptions
		expectInstall  string
		expectLang     string
		expectOffline  bool
		expectExtraSub string
	}{
		{
			name:           contracts.TargetTypeScript,
			opts:           target.TargetOptions{Target: contracts.TargetTypeScript, WithForm: true, WithHttp: true},
			expectInstall:  "compilerOptions",
			expectLang:     "typescript",
			expectOffline:  true,
			expectExtraSub: "Inertia",
		},
		{
			name:           contracts.TargetGo,
			opts:           target.TargetOptions{Target: contracts.TargetGo, Options: map[string]any{"module_path": "github.com/acme/sdk"}},
			expectInstall:  "replace github.com/acme/sdk",
			expectLang:     "go",
			expectOffline:  true,
			expectExtraSub: "RoundTripper",
		},
		{
			name:           contracts.TargetDart,
			opts:           target.TargetOptions{Target: contracts.TargetDart, PackageName: "acme_dart"},
			expectInstall:  "acme_dart:",
			expectLang:     "dart",
			expectOffline:  false,
			expectExtraSub: "CancelToken",
		},
		{
			name:           contracts.TargetPython,
			opts:           target.TargetOptions{Target: contracts.TargetPython, PackageName: "acme_py"},
			expectInstall:  "pip install -e",
			expectLang:     "python",
			expectOffline:  true,
			expectExtraSub: "requests.Session",
		},
		{
			name:           contracts.TargetAiohttp,
			opts:           target.TargetOptions{Target: contracts.TargetAiohttp, PackageName: "acme_async"},
			expectInstall:  "pip install -e",
			expectLang:     "python",
			expectOffline:  true,
			expectExtraSub: "asyncio.gather",
		},
		{
			name:           contracts.TargetKotlin,
			opts:           target.TargetOptions{Target: contracts.TargetKotlin, Options: map[string]any{"kotlin_package": "com.acme.api"}},
			expectInstall:  "includeBuild",
			expectLang:     "kotlin",
			expectOffline:  false,
			expectExtraSub: "OkHttpClient",
		},
		{
			name:           contracts.TargetKtor,
			opts:           target.TargetOptions{Target: contracts.TargetKtor, Options: map[string]any{"kotlin_package": "com.acme.ktor"}},
			expectInstall:  "includeBuild",
			expectLang:     "kotlin",
			expectOffline:  false,
			expectExtraSub: "ContentNegotiation",
		},
		{
			name:           contracts.TargetSwift,
			opts:           target.TargetOptions{Target: contracts.TargetSwift, PackageName: "AcmeSwift"},
			expectInstall:  ".package(path:",
			expectLang:     "swift",
			expectOffline:  false,
			expectExtraSub: "URLSessionConfiguration",
		},
		{
			name:           contracts.TargetAlamofire,
			opts:           target.TargetOptions{Target: contracts.TargetAlamofire, PackageName: "AcmeAF"},
			expectInstall:  ".package(path:",
			expectLang:     "swift",
			expectOffline:  false,
			expectExtraSub: "RequestInterceptor",
		},
		{
			name:           contracts.TargetJava,
			opts:           target.TargetOptions{Target: contracts.TargetJava, Options: map[string]any{"java_package": "com.acme.java"}},
			expectInstall:  "includeBuild",
			expectLang:     "java",
			expectOffline:  false,
			expectExtraSub: "CloseableHttpClient",
		},
		{
			name:           contracts.TargetSpring,
			opts:           target.TargetOptions{Target: contracts.TargetSpring, Options: map[string]any{"java_package": "com.acme.spring"}},
			expectInstall:  "includeBuild",
			expectLang:     "java",
			expectOffline:  false,
			expectExtraSub: "RestClient.Builder",
		},
	}

	routes := sampleTestRoutes()
	for _, tc := range allTargets {
		t.Run(tc.name, func(t *testing.T) {
			in := Input{
				Target:     tc.name,
				OutputPath: "resources/wayfinder/" + tc.name,
				Options:    tc.opts,
				Routes:     routes,
				GeneratedFiles: []string{
					"resources/wayfinder/ts/actions/app/http/controllers/PostController.ts",
					"resources/wayfinder/ts/routes/posts/index.ts",
					"resources/wayfinder/ts/schemas/app/http/requests/index.ts",
				},
			}

			exs := BuildExamples(in)
			require.Len(t, exs, 5)
			hasOffline := false
			for _, ex := range exs {
				assert.NotEmpty(t, ex.ID)
				assert.True(t, strings.HasPrefix(ex.Path, "playground/examples/"))
				assert.NotEmpty(t, ex.Title)
				assert.Equal(t, tc.expectLang, ex.Language)
				assert.NotEmpty(t, strings.TrimSpace(ex.Code))
				if ex.RunnableOffline {
					hasOffline = true
				}
			}
			assert.Equal(t, tc.expectOffline, hasOffline)
			assert.Contains(t, exs[4].Code, tc.expectExtraSub)

			md := RenderReadme(in)
			assert.Contains(t, md, tc.expectInstall)
			assert.Contains(t, md, "/api/posts")
			assert.Contains(t, md, "wayfinder:generate --target="+tc.name)
		})
	}
}

func TestTypeScriptExamplesWithSkippedActionsAndEmptyFallback(t *testing.T) {
	in := Input{
		Target:     contracts.TargetTypeScript,
		OutputPath: "resources/wayfinder/ts",
		Options: target.TargetOptions{
			Target:      contracts.TargetTypeScript,
			SkipActions: true,
			SkipRoutes:  true,
		},
	}

	exs := BuildExamples(in)
	require.Len(t, exs, 5)
	assert.Contains(t, exs[1].Code, "queryParams")
	assert.NotContains(t, exs[1].Code, "PostController")

	md := RenderReadme(in)
	assert.Contains(t, md, "_No routes were registered during generation._")
}
