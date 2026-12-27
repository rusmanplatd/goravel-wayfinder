package kotlin

import (
	"os"
	"path/filepath"
	"testing"

	contractshttp "github.com/goravel/framework/contracts/http"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/kotlinshared"
)

func TestKotlinIdentifiersAndGradleManifests(t *testing.T) {
	assert.Equal(t, "displayName", kotlinshared.ToCamelCase("display_name"))
	assert.Equal(t, "`object`", kotlinshared.ToCamelCase("object"))
	assert.Equal(t, "`class`", kotlinshared.ToCamelCase("class"))
	assert.Equal(t, "PostController", kotlinshared.ToPascalCase("post_controller"))
	assert.Equal(t, "ACTIVE", kotlinshared.ToEnumEntry("Active"))

	opts := target.TargetOptions{
		PackageName:    "acme-api",
		PackageVersion: "1.2.0",
		Options: map[string]any{
			"kotlin_package":   "com.acme.client",
			"retrofit_version": "2.11.0",
			"kotlin_version":   "2.1.0",
		},
	}
	assert.Equal(t, "com.acme.client", kotlinshared.DeriveKotlinPackage(opts, "github.com/acme/app"))
	assert.Equal(t, "com.acme.app.wayfinder", kotlinshared.DeriveKotlinPackage(target.TargetOptions{}, "acme.com/app"))

	gradle := renderBuildGradle(opts, "com.acme.client")
	assert.Contains(t, gradle, `kotlin("jvm") version "2.1.0"`)
	assert.Contains(t, gradle, `kotlin("plugin.serialization") version "2.1.0"`)
	assert.Contains(t, gradle, `com.squareup.retrofit2:retrofit:2.11.0`)
	assert.Contains(t, gradle, `com.squareup.retrofit2:converter-kotlinx-serialization:2.11.0`)
	assert.Contains(t, gradle, `org.jetbrains.kotlinx:kotlinx-serialization-json:`)
	assert.Contains(t, gradle, `org.jetbrains.kotlinx:kotlinx-coroutines-core:`)
}

func TestKotlinGenerateEndToEnd(t *testing.T) {
	projectRoot := t.TempDir()

	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "models", "post.go"), `package models

import "time"

type PostStatus string

const (
	PostStatusDraft     PostStatus = "draft"
	PostStatusPublished PostStatus = "published"
)

type Post struct {
	ID          uint64     `+"`json:\"id\"`"+`
	DisplayName string     `+"`json:\"display_name\"`"+`
	Status      PostStatus `+"`json:\"status\"`"+`
	CreatedAt   *time.Time `+"`json:\"created_at,omitempty\"`"+`
}
`))

	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "http", "requests", "store_post.go"), `package requests

type StorePostRequest struct {
	DisplayName string `+"`json:\"display_name\"`"+`
}
`))

	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "http", "responses", "page.go"), `package responses

type Page[T any] struct {
	Items []T `+"`json:\"items\"`"+`
	Total int `+"`json:\"total\"`"+`
}
`))

	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "http", "controllers", "post_controller.go"), `package controllers

import (
	"github.com/acme/app/app/http/requests"
	"github.com/acme/app/app/http/responses"
	"github.com/acme/app/app/models"
)

type PostController struct{}

func (c *PostController) Index(ctx any) any {
	var page responses.Page[models.Post]
	return ctx.Response().Success().Json(page)
}

func (c *PostController) Show(ctx any) any {
	var post models.Post
	return ctx.Response().Success().Json(post)
}

func (c *PostController) Store(ctx any) any {
	var req requests.StorePostRequest
	_ = ctx.Request().ValidateRequest(&req)
	var post models.Post
	return ctx.Response().Json(201, post)
}
`))

	infos := []contractshttp.Info{
		{Method: "GET|HEAD", Path: "/posts", Name: "posts.index", Handler: "github.com/acme/app/app/http/controllers.(*PostController).Index-fm"},
		{Method: "GET|HEAD", Path: "/posts/{id}", Name: "posts.show", Handler: "github.com/acme/app/app/http/controllers.(*PostController).Show-fm"},
		{Method: "POST", Path: "/posts", Name: "posts.store", Handler: "github.com/acme/app/app/http/controllers.(*PostController).Store-fm"},
	}

	routes := ir.NormalizeRoutes(infos, "github.com/acme/app", nil, nil)
	pkgs, byImport, err := ir.ScanGoPackages(projectRoot, "github.com/acme/app", nil)
	require.NoError(t, err)
	ir.ResolveEndpointTypes(projectRoot, routes, byImport)

	outDir := filepath.Join(projectRoot, "resources", "wayfinder", "kotlin")
	res, err := New().Generate(&target.SharedContext{
		RootDir:      projectRoot,
		ModulePrefix: "github.com/acme/app",
		Routes:       routes,
		ScannedPkgs:  pkgs,
		PkgsByImport: byImport,
	}, target.TargetOptions{
		Target: contracts.TargetKotlin,
		Path:   outDir,
		Options: map[string]any{
			"kotlin_package": "com.acme.client",
		},
	})
	require.NoError(t, err)
	assert.Equal(t, contracts.TargetKotlin, res.Target)
	assert.Equal(t, 3, res.ActionsCount)
	assert.Equal(t, 3, res.RoutesCount)
	assert.Equal(t, 4, res.TypesCount)

	// Gradle manifests
	assert.FileExists(t, filepath.Join(outDir, "settings.gradle.kts"))
	assert.FileExists(t, filepath.Join(outDir, "build.gradle.kts"))

	// Runtime files
	wfBytes, err := os.ReadFile(filepath.Join(outDir, "src", "main", "kotlin", "com", "acme", "client", "wayfinder", "Wayfinder.kt"))
	require.NoError(t, err)
	assert.Contains(t, string(wfBytes), "class WayfinderHttpException")
	assert.Contains(t, string(wfBytes), "parseValidationErrors")

	clientBytes, err := os.ReadFile(filepath.Join(outDir, "src", "main", "kotlin", "com", "acme", "client", "wayfinder", "WayfinderClient.kt"))
	require.NoError(t, err)
	assert.Contains(t, string(clientBytes), "class WayfinderClient")
	assert.Contains(t, string(clientBytes), "object WayfinderHttp")

	// Models & Enums
	modelsBytes, err := os.ReadFile(filepath.Join(outDir, "src", "main", "kotlin", "com", "acme", "client", "types", "app", "models", "ModelsTypes.kt"))
	require.NoError(t, err)
	modelsSrc := string(modelsBytes)
	assert.Contains(t, modelsSrc, "@Serializable\ndata class Post(")
	assert.Contains(t, modelsSrc, `@SerialName("display_name")`)
	assert.Contains(t, modelsSrc, "val displayName: String,")
	assert.Contains(t, modelsSrc, `@SerialName("created_at")`)
	assert.Contains(t, modelsSrc, "val createdAt: String? = null,")
	assert.Contains(t, modelsSrc, "enum class PostStatus {")
	assert.Contains(t, modelsSrc, `@SerialName("draft")`)

	// Generic response model
	respBytes, err := os.ReadFile(filepath.Join(outDir, "src", "main", "kotlin", "com", "acme", "client", "types", "app", "http", "responses", "ResponsesTypes.kt"))
	require.NoError(t, err)
	assert.Contains(t, string(respBytes), "data class Page<T>(")

	// Retrofit interface & controller wrapper
	apiBytes, err := os.ReadFile(filepath.Join(outDir, "src", "main", "kotlin", "com", "acme", "client", "actions", "app", "http", "controllers", "PostControllerApi.kt"))
	require.NoError(t, err)
	apiSrc := string(apiBytes)
	assert.Contains(t, apiSrc, "interface PostControllerApi {")
	assert.Contains(t, apiSrc, `@GET("posts")`)
	assert.Contains(t, apiSrc, `suspend fun index(`)
	assert.Contains(t, apiSrc, "): Page<Post>")
	assert.Contains(t, apiSrc, `@GET("posts/{id}")`)
	assert.Contains(t, apiSrc, `@Path("id") id: String,`)
	assert.Contains(t, apiSrc, `@POST("posts")`)
	assert.Contains(t, apiSrc, `@Body body: StorePostRequest,`)

	ctrlBytes, err := os.ReadFile(filepath.Join(outDir, "src", "main", "kotlin", "com", "acme", "client", "actions", "app", "http", "controllers", "PostController.kt"))
	require.NoError(t, err)
	ctrlSrc := string(ctrlBytes)
	assert.Contains(t, ctrlSrc, "object PostController {")
	assert.Contains(t, ctrlSrc, "fun showUrl(id: Any, options: RouteQueryOptions? = null): String")
	assert.Contains(t, ctrlSrc, "fun showRoute(id: Any, options: RouteQueryOptions? = null): RouteDefinition")
	assert.Contains(t, ctrlSrc, "suspend fun store(")

	// Named routes
	routesApiPath := filepath.Join(outDir, "src", "main", "kotlin", "com", "acme", "client", "routes", "posts", "PostsRoutesApi.kt")
	assert.FileExists(t, routesApiPath)
}
