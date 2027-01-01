package examples

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
)

func TestBuildSampleContextWithRealRoutes(t *testing.T) {
	routes := []*ir.Route{
		{
			Methods:     []string{"delete"},
			TemplateURL: "/api/articles/{id}",
			Name:        "articles.destroy",
			Handler:     &ir.ParsedHandler{Controller: "ArticleController", Method: "Destroy", PackagePath: "app/http/controllers"},
			Parameters:  []ir.Parameter{{Name: "id"}},
		},
		{
			Methods:     []string{"post"},
			TemplateURL: "/api/articles",
			Name:        "articles.store",
			Handler:     &ir.ParsedHandler{Controller: "ArticleController", Method: "Store", PackagePath: "app/http/controllers"},
			RequestType: &ir.EndpointTypeRef{Parts: []ir.TypeRefPart{{TypeName: "CreateArticleRequest"}}},
		},
		{
			Methods:      []string{"get", "head"},
			TemplateURL:  "/api/articles",
			Name:         "articles.index",
			Handler:      &ir.ParsedHandler{Controller: "ArticleController", Method: "Index", PackagePath: "app/http/controllers"},
			ResponseType: &ir.EndpointTypeRef{Parts: []ir.TypeRefPart{{TypeName: "Article"}}},
		},
		{
			Methods:     []string{"get", "head"},
			TemplateURL: "/api/articles/{slug}",
			Name:        "articles.show",
			Handler:     &ir.ParsedHandler{Controller: "ArticleController", Method: "Show", PackagePath: "app/http/controllers"},
			Parameters:  []ir.Parameter{{Name: "slug"}},
		},
		{
			Methods:     []string{"put", "patch"},
			TemplateURL: "/api/articles/{id}",
			Name:        "articles.update",
			Handler:     &ir.ParsedHandler{Controller: "ArticleController", Method: "Update", PackagePath: "app/http/controllers"},
			Parameters:  []ir.Parameter{{Name: "id"}},
		},
	}

	pkgs := []*ir.ScannedPackage{
		{
			ImportPath: "example.com/app/models",
			Types: map[string]*ir.ScannedType{
				"Article": {Name: "Article", IsStruct: true},
			},
		},
		{
			ImportPath: "example.com/app/http/requests",
			Types: map[string]*ir.ScannedType{
				"CreateArticleRequest": {Name: "CreateArticleRequest", IsStruct: true, IsFormRequest: true},
			},
		},
	}

	ctx := BuildSampleContext(Input{
		Target:      "ts",
		Routes:      routes,
		ScannedPkgs: pkgs,
	})

	assert.True(t, ctx.HasRealRoutes)
	assert.False(t, ctx.List.IsFallback)
	assert.Equal(t, "/api/articles", ctx.List.TemplateURL)
	assert.Equal(t, "Article", ctx.List.ResponseType)

	assert.False(t, ctx.Detail.IsFallback)
	assert.Equal(t, "/api/articles/{slug}", ctx.Detail.TemplateURL)
	assert.Equal(t, "/api/articles/hello-world", ctx.Detail.SampleURL)

	assert.False(t, ctx.Create.IsFallback)
	assert.Equal(t, "POST", ctx.Create.Method)
	assert.Equal(t, "CreateArticleRequest", ctx.Create.RequestType)

	assert.False(t, ctx.Update.IsFallback)
	assert.Equal(t, "PUT", ctx.Update.Method)

	assert.False(t, ctx.Delete.IsFallback)
	assert.Equal(t, "DELETE", ctx.Delete.Method)

	assert.False(t, ctx.Named.IsFallback)
	assert.Equal(t, "articles.index", ctx.Named.Name)

	assert.Equal(t, "Article", ctx.SampleModel)
	assert.Equal(t, "CreateArticleRequest", ctx.SampleRequest)
}

func TestBuildSampleContextEmptyFallback(t *testing.T) {
	ctx := BuildSampleContext(Input{Target: "go"})

	assert.False(t, ctx.HasRealRoutes)
	assert.True(t, ctx.List.IsFallback)
	assert.True(t, ctx.Detail.IsFallback)
	assert.True(t, ctx.Create.IsFallback)
	assert.True(t, ctx.Update.IsFallback)
	assert.True(t, ctx.Delete.IsFallback)
	assert.True(t, ctx.Named.IsFallback)
	assert.Equal(t, "/api/posts", ctx.List.TemplateURL)
	assert.Equal(t, "/api/posts/1", ctx.Detail.SampleURL)
}

func TestUUIDParamAndWayfinderURLHelpers(t *testing.T) {
	routes := []*ir.Route{
		{
			Methods:     []string{"get"},
			TemplateURL: "/api/activity-logs/batch/{uuid}",
			Name:        "activity-logs.batch",
			Handler: &ir.ParsedHandler{
				Controller:     "ActivityLogController",
				Method:         "Batch",
				OriginalMethod: "Batch",
				PackagePath:    "app/http/controllers",
			},
			Parameters: []ir.Parameter{{Name: "uuid"}},
		},
	}

	ctx := BuildSampleContext(Input{Target: "go", Routes: routes})
	assert.Equal(t, "/api/activity-logs/batch/550e8400-e29b-41d4-a716-446655440000", ctx.Detail.SampleURL)

	// Without generated action files -> falls back to BuildRouteURL / build_route_url.
	goFallback := BuildExamples(Input{Target: "go", Routes: routes})
	assert.Contains(t, goFallback[2].Code, `wayfinder.BuildRouteURL("/api/activity-logs/batch/{uuid}", map[string]any{"uuid": "550e8400-e29b-41d4-a716-446655440000"}, nil)`)

	// With generated action files -> uses real generated controller action helpers.
	goReal := BuildExamples(Input{
		Target:         "go",
		ModulePrefix:   "github.com/acme/app",
		Routes:         routes,
		GeneratedFiles: []string{"actions/app/http/controllers/activity_log_controller.go"},
	})
	assert.Contains(t, goReal[1].Code, `"github.com/acme/app/resources/wayfinder/go/actions/app/http/controllers"`)
	assert.Contains(t, goReal[1].Code, `controllers.ActivityLogControllerBatchURL("550e8400-e29b-41d4-a716-446655440000", nil)`)
	assert.Contains(t, goReal[2].Code, `controllers.ActivityLogControllerBatchRoute("550e8400-e29b-41d4-a716-446655440000", nil)`)

	pyReal := BuildExamples(Input{
		Target:         "aiohttp",
		Routes:         routes,
		GeneratedFiles: []string{"src/wayfinder_aiohttp_client/actions/app/http/controllers/activity_log_controller.py"},
	})
	assert.Contains(t, pyReal[1].Code, `from wayfinder_aiohttp_client.actions.app.http.controllers.activity_log_controller import batch_route, batch_url`)
	assert.Contains(t, pyReal[2].Code, `batch_route("550e8400-e29b-41d4-a716-446655440000")`)

	tsReal := BuildExamples(Input{
		Target:         "ts",
		Routes:         routes,
		GeneratedFiles: []string{"actions/app/http/controllers/ActivityLogController.ts"},
	})
	assert.Contains(t, tsReal[2].Code, `import { batch } from '../../actions/app/http/controllers/ActivityLogController';`)
	assert.Contains(t, tsReal[2].Code, `http.request(batch('550e8400-e29b-41d4-a716-446655440000'))`)
}
