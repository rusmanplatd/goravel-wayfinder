package ktor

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
)

func TestKtorGenerateEndToEnd(t *testing.T) {
	projectRoot := t.TempDir()

	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "models", "post.go"), `package models

type Post struct {
	ID         uint64 `+"`json:\"id\"`"+`
	AuthorName string `+"`json:\"author_name\"`"+`
}
`))
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "http", "requests", "store_post.go"), `package requests

type StorePostRequest struct {
	AuthorName string `+"`json:\"author_name\"`"+`
}
`))
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "http", "responses", "page.go"), `package responses

type Page[T any] struct {
	Items []T `+"`json:\"items\"`"+`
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

	outDir := filepath.Join(projectRoot, "resources", "wayfinder", "ktor")
	res, err := New().Generate(&target.SharedContext{
		RootDir:      projectRoot,
		ModulePrefix: "github.com/acme/app",
		Routes:       routes,
		ScannedPkgs:  pkgs,
		PkgsByImport: byImport,
	}, target.TargetOptions{
		Target: contracts.TargetKtor,
		Path:   outDir,
		Options: map[string]any{
			"kotlin_package": "com.acme.ktorclient",
			"ktor_version":   "3.1.0",
		},
	})
	require.NoError(t, err)
	assert.Equal(t, contracts.TargetKtor, res.Target)
	assert.Equal(t, 3, res.ActionsCount)
	assert.Equal(t, 3, res.RoutesCount)
	assert.Equal(t, 3, res.TypesCount)

	gradleBytes, err := os.ReadFile(filepath.Join(outDir, "build.gradle.kts"))
	require.NoError(t, err)
	gradleSrc := string(gradleBytes)
	assert.Contains(t, gradleSrc, "io.ktor:ktor-client-core:3.1.0")
	assert.Contains(t, gradleSrc, "io.ktor:ktor-client-content-negotiation:3.1.0")
	assert.Contains(t, gradleSrc, "io.ktor:ktor-serialization-kotlinx-json:3.1.0")

	clientBytes, err := os.ReadFile(filepath.Join(outDir, "src", "main", "kotlin", "com", "acme", "ktorclient", "wayfinder", "WayfinderClient.kt"))
	require.NoError(t, err)
	clientSrc := string(clientBytes)
	assert.Contains(t, clientSrc, "class WayfinderClient(")
	assert.Contains(t, clientSrc, "suspend inline fun <reified T> request(")
	assert.Contains(t, clientSrc, "WayfinderHttpException.fromStatus(")

	ctrlBytes, err := os.ReadFile(filepath.Join(outDir, "src", "main", "kotlin", "com", "acme", "ktorclient", "actions", "app", "http", "controllers", "PostController.kt"))
	require.NoError(t, err)
	ctrlSrc := string(ctrlBytes)
	assert.Contains(t, ctrlSrc, "object PostController {")
	assert.Contains(t, ctrlSrc, "): Page<Post> = client.request(")
	assert.Contains(t, ctrlSrc, "): Post = client.request(")
	assert.Contains(t, ctrlSrc, "body: StorePostRequest,")
	assert.FileExists(t, filepath.Join(outDir, "src", "main", "kotlin", "com", "acme", "ktorclient", "routes", "posts", "PostsRoutes.kt"))
}
