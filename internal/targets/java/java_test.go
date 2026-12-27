package java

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

func TestApacheHttpClientGenerateEndToEnd(t *testing.T) {
	projectRoot := t.TempDir()

	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "models", "post.go"), `package models

import "time"

type Post struct {
	ID        uint64     `+"`json:\"id\"`"+`
	Title     string     `+"`json:\"title\"`"+`
	CreatedAt *time.Time `+"`json:\"created_at,omitempty\"`"+`
}
`))
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "http", "requests", "store_post.go"), `package requests

type StorePostRequest struct {
	Title string `+"`json:\"title\"`"+`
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

	outDir := filepath.Join(projectRoot, "resources", "wayfinder", "java")
	res, err := New().Generate(&target.SharedContext{
		RootDir:      projectRoot,
		ModulePrefix: "github.com/acme/app",
		Routes:       routes,
		ScannedPkgs:  pkgs,
		PkgsByImport: byImport,
	}, target.TargetOptions{
		Target: contracts.TargetJava,
		Path:   outDir,
		Options: map[string]any{
			"java_package":        "com.acme.client",
			"httpclient5_version": "5.4.1",
		},
	})
	require.NoError(t, err)
	assert.Equal(t, contracts.TargetJava, res.Target)
	assert.Equal(t, 3, res.ActionsCount)
	assert.Equal(t, 3, res.RoutesCount)
	assert.Equal(t, 3, res.TypesCount)

	gradleBytes, err := os.ReadFile(filepath.Join(outDir, "build.gradle.kts"))
	require.NoError(t, err)
	assert.Contains(t, string(gradleBytes), "org.apache.httpcomponents.client5:httpclient5:5.4.1")
	assert.Contains(t, string(gradleBytes), "com.fasterxml.jackson.datatype:jackson-datatype-jsr310:")

	clientBytes, err := os.ReadFile(filepath.Join(outDir, "src", "main", "java", "com", "acme", "client", "wayfinder", "WayfinderClient.java"))
	require.NoError(t, err)
	assert.Contains(t, string(clientBytes), "public class WayfinderClient implements AutoCloseable")
	assert.Contains(t, string(clientBytes), "CloseableHttpClient")

	ctrlBytes, err := os.ReadFile(filepath.Join(outDir, "src", "main", "java", "com", "acme", "client", "actions", "app", "http", "controllers", "PostController.java"))
	require.NoError(t, err)
	ctrlSrc := string(ctrlBytes)
	assert.Contains(t, ctrlSrc, "public static Page<Post> index(")
	assert.Contains(t, ctrlSrc, "new TypeReference<Page<Post>>() {}")
	assert.Contains(t, ctrlSrc, "public static Post show(Object id)")
	assert.Contains(t, ctrlSrc, "public static Post store(StorePostRequest body)")
	assert.FileExists(t, filepath.Join(outDir, "src", "main", "java", "com", "acme", "client", "routes", "posts", "PostsRoutes.java"))
}
