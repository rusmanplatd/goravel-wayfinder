package alamofire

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

func TestAlamofireGenerateEndToEnd(t *testing.T) {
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
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "http", "controllers", "post_controller.go"), `package controllers

import (
	"github.com/acme/app/app/http/requests"
	"github.com/acme/app/app/models"
)

type PostController struct{}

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
		{Method: "GET|HEAD", Path: "/posts/{id}", Name: "posts.show", Handler: "github.com/acme/app/app/http/controllers.(*PostController).Show-fm"},
		{Method: "POST", Path: "/posts", Name: "posts.store", Handler: "github.com/acme/app/app/http/controllers.(*PostController).Store-fm"},
	}

	routes := ir.NormalizeRoutes(infos, "github.com/acme/app", nil, nil)
	pkgs, byImport, err := ir.ScanGoPackages(projectRoot, "github.com/acme/app", nil)
	require.NoError(t, err)
	ir.ResolveEndpointTypes(projectRoot, routes, byImport)

	outDir := filepath.Join(projectRoot, "resources", "wayfinder", "alamofire")
	res, err := New().Generate(&target.SharedContext{
		RootDir:      projectRoot,
		ModulePrefix: "github.com/acme/app",
		Routes:       routes,
		ScannedPkgs:  pkgs,
		PkgsByImport: byImport,
	}, target.TargetOptions{
		Target:      contracts.TargetAlamofire,
		Path:        outDir,
		PackageName: "AcmeAlamofireClient",
		Options: map[string]any{
			"alamofire_version": "5.10.2",
		},
	})
	require.NoError(t, err)
	assert.Equal(t, contracts.TargetAlamofire, res.Target)
	assert.Equal(t, 2, res.ActionsCount)
	assert.Equal(t, 2, res.RoutesCount)
	assert.Equal(t, 2, res.TypesCount)

	pkgBytes, err := os.ReadFile(filepath.Join(outDir, "Package.swift"))
	require.NoError(t, err)
	pkgSrc := string(pkgBytes)
	assert.Contains(t, pkgSrc, `https://github.com/Alamofire/Alamofire.git", from: "5.10.2"`)
	assert.Contains(t, pkgSrc, `name: "AcmeAlamofireClient"`)

	clientBytes, err := os.ReadFile(filepath.Join(outDir, "Sources", "AcmeAlamofireClient", "Wayfinder", "WayfinderClient.swift"))
	require.NoError(t, err)
	clientSrc := string(clientBytes)
	assert.Contains(t, clientSrc, "import Alamofire")
	assert.Contains(t, clientSrc, "public let session: Session")
	assert.Contains(t, clientSrc, "interceptor: (any RequestInterceptor)?")
	assert.Contains(t, clientSrc, "WayfinderHTTPError.parseValidationErrors")

	ctrlBytes, err := os.ReadFile(filepath.Join(outDir, "Sources", "AcmeAlamofireClient", "Actions", "App", "Http", "Controllers", "PostController.swift"))
	require.NoError(t, err)
	assert.Contains(t, string(ctrlBytes), "public enum PostController {")
	assert.Contains(t, string(ctrlBytes), ") async throws -> Post {")
	assert.FileExists(t, filepath.Join(outDir, "Sources", "AcmeAlamofireClient", "Routes", "Posts", "PostsRoutes.swift"))
}
