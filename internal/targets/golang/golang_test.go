package golang

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	contractshttp "github.com/goravel/framework/contracts/http"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

func TestGoIdentifiersAndGoMod(t *testing.T) {
	assert.Equal(t, "UserID", toGoExportedName("user_id"))
	assert.Equal(t, "typeParam", toGoParamName("type"))
	assert.Equal(t, "post_controller", toGoSnakeCase("PostController"))
	assert.Equal(t, "typepkg", sanitizeGoPkgName("type"))

	opts := target.TargetOptions{
		Options: map[string]any{
			"module_path": "github.com/acme/api-client",
			"go_version":  "1.23",
		},
	}
	mod := renderGoMod(deriveGoModulePath(opts, "github.com/acme/app"), opts)
	assert.Equal(t, "module github.com/acme/api-client\n\ngo 1.23\n", mod)
}

func TestGoGenerateCompilesAndPassesVet(t *testing.T) {
	projectRoot := t.TempDir()

	// Two packages both defining "User" to test package isolation & import aliasing.
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "models", "post.go"), `package models

import (
	"time"
	"github.com/goravel/framework/database/orm"
)

type PostStatus string

const (
	PostStatusDraft     PostStatus = "draft"
	PostStatusPublished PostStatus = "published"
)

type User struct {
	ID   uint64 `+"`json:\"id\"`"+`
	Name string `+"`json:\"name\"`"+`
}

type Post struct {
	orm.Model
	Title       string     `+"`json:\"title\"`"+`
	Bio         *string    `+"`json:\"bio,omitempty\"`"+`
	Status      PostStatus `+"`json:\"status\"`"+`
	PublishedAt *time.Time `+"`json:\"published_at,omitempty\"`"+`
}
`))

	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "modules", "iam", "models", "user.go"), `package models

type User struct {
	ID    uint64 `+"`json:\"id\"`"+`
	Email string `+"`json:\"email\"`"+`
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
	Total int `+"`json:\"total\"`"+`
}
`))

	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "http", "controllers", "post_controller.go"), `package controllers

import (
	"github.com/acme/app/app/http/requests"
	"github.com/acme/app/app/http/responses"
	"github.com/acme/app/app/models"
	iammodels "github.com/acme/app/modules/iam/models"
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
	var user iammodels.User
	return ctx.Response().Json(201, user)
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

	outDir := filepath.Join(projectRoot, "resources", "wayfinder", "go")
	res, err := New().Generate(&target.SharedContext{
		RootDir:      projectRoot,
		ModulePrefix: "github.com/acme/app",
		Routes:       routes,
		ScannedPkgs:  pkgs,
		PkgsByImport: byImport,
	}, target.TargetOptions{
		Target: contracts.TargetGo,
		Path:   outDir,
		Options: map[string]any{
			"module_path": "github.com/acme/api-client",
		},
	})
	require.NoError(t, err)
	assert.Equal(t, contracts.TargetGo, res.Target)
	assert.Equal(t, 3, res.ActionsCount)
	assert.Equal(t, 3, res.RoutesCount)
	assert.Equal(t, 6, res.TypesCount)

	// Verify key generated files
	postModelBytes, err := os.ReadFile(filepath.Join(outDir, "types", "app", "models", "types.go"))
	require.NoError(t, err)
	postModelSrc := string(postModelBytes)
	assert.Contains(t, postModelSrc, "type Post struct {")
	assert.Contains(t, postModelSrc, "CreatedAt *time.Time `json:\"created_at,omitempty\"`")
	assert.Contains(t, postModelSrc, "Bio *string `json:\"bio,omitempty\"`")
	assert.Contains(t, postModelSrc, "type PostStatus string")

	// Verify the generated Go module actually compiles and passes go vet!
	buildCmd := exec.Command("go", "build", "./...")
	buildCmd.Dir = outDir
	buildOut, err := buildCmd.CombinedOutput()
	require.NoError(t, err, "generated Go module failed `go build ./...`: %s", string(buildOut))

	vetCmd := exec.Command("go", "vet", "./...")
	vetCmd.Dir = outDir
	vetOut, err := vetCmd.CombinedOutput()
	require.NoError(t, err, "generated Go module failed `go vet ./...`: %s", string(vetOut))
}
