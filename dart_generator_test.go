package wayfinder

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	contractshttp "github.com/goravel/framework/contracts/http"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"

	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

func TestMultiTargetTypeScriptAndDartEndToEnd(t *testing.T) {
	rootDir := t.TempDir()

	// Models with orm.Model, time.Time, enums, and nested structs.
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(rootDir, "app", "models", "article.go"), `package models

import (
	"time"
	"github.com/goravel/framework/database/orm"
)

type ArticleStatus string

const (
	ArticleStatusDraft     ArticleStatus = "draft"
	ArticleStatusPublished ArticleStatus = "published"
)

type Article struct {
	orm.Model
	orm.SoftDeletes
	Title       string        `+"`json:\"title\"`"+`
	Status      ArticleStatus `+"`json:\"status\"`"+`
	PublishedAt *time.Time    `+"`json:\"published_at,omitempty\"`"+`
}
`))

	// FormRequest with Rules().
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(rootDir, "app", "http", "requests", "article_request.go"), `package requests

type UpsertArticleRequest struct {
	Title string `+"`json:\"title\"`"+`
}

func (r *UpsertArticleRequest) Rules(ctx any) map[string]any {
	return map[string]any{
		"title": "required|string|min:3",
	}
}
`))

	// Generic response wrapper.
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(rootDir, "app", "http", "responses", "list_response.go"), `package responses

type ListResponse[T any] struct {
	Items []T `+"`json:\"items\"`"+`
	Total int `+"`json:\"total\"`"+`
}
`))

	// Controller wiring requests, models, and generic responses.
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(rootDir, "app", "http", "controllers", "article_controller.go"), `package controllers

import (
	"example.com/blog/app/http/requests"
	"example.com/blog/app/http/responses"
	"example.com/blog/app/models"
)

type ArticleController struct{}

func (c *ArticleController) Index(ctx any) any {
	var resp responses.ListResponse[models.Article]
	return ctx.(interface{ Response() interface{ Success() interface{ Json(any) any } } }).Response().Success().Json(resp)
}

func (c *ArticleController) Store(ctx any) any {
	var req requests.UpsertArticleRequest
	_ = ctx.(interface{ Request() interface{ ValidateRequest(any) error } }).Request().ValidateRequest(&req)
	var article models.Article
	return ctx.(interface{ Response() interface{ Success() interface{ Json(any) any } } }).Response().Success().Json(article)
}

func (c *ArticleController) Update(ctx any) any {
	var req requests.UpsertArticleRequest
	_ = ctx.(interface{ Request() interface{ ValidateRequest(any) error } }).Request().ValidateRequest(&req)
	var article models.Article
	return ctx.(interface{ Response() interface{ Success() interface{ Json(any) any } } }).Response().Success().Json(article)
}
`))

	origWd, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(rootDir))
	defer func() { _ = os.Chdir(origWd) }()

	tsOutDir := filepath.Join(t.TempDir(), "ts_out")
	dartOutDir := filepath.Join(t.TempDir(), "dart_out")
	withHttp := true

	wf := NewWayfinder(nil, &stubRouter{
		infos: []contractshttp.Info{
			{
				Method:  contractshttp.MethodGet + "|" + contractshttp.MethodHead,
				Path:    "/articles",
				Name:    "articles.index",
				Handler: "example.com/blog/app/http/controllers.(*ArticleController).Index-fm",
			},
			{
				Method:  contractshttp.MethodPost,
				Path:    "/articles",
				Name:    "articles.store",
				Handler: "example.com/blog/app/http/controllers.(*ArticleController).Store-fm",
			},
			{
				Method:  contractshttp.MethodPut + "|" + contractshttp.MethodPatch,
				Path:    "/articles/{id}",
				Name:    "articles.update",
				Handler: "example.com/blog/app/http/controllers.(*ArticleController).Update-fm",
			},
		},
	})

	res, err := wf.Generate(contracts.GenerateOptions{
		ModulePrefix: "example.com/blog",
		WithHttp:     &withHttp,
		Targets:      []string{contracts.TargetTypeScript, contracts.TargetDart},
		TargetOptions: map[string]contracts.TargetGenerateOptions{
			contracts.TargetTypeScript: {
				Path: tsOutDir,
			},
			contracts.TargetDart: {
				Path:           dartOutDir,
				PackageName:    "blog_client",
				PackageVersion: "0.2.0",
			},
		},
	})
	require.NoError(t, err)
	require.NotNil(t, res)
	require.Len(t, res.Targets, 2)

	tsRes := res.Targets[contracts.TargetTypeScript]
	dartRes := res.Targets[contracts.TargetDart]
	require.NotNil(t, tsRes)
	require.NotNil(t, dartRes)

	assert.Equal(t, 3, tsRes.ActionsCount)
	assert.Equal(t, 3, tsRes.RoutesCount)
	assert.Equal(t, 4, tsRes.TypesCount)
	assert.Equal(t, 3, dartRes.ActionsCount)
	assert.Equal(t, 3, dartRes.RoutesCount)
	assert.Equal(t, 4, dartRes.TypesCount)

	// Verify TS outputs still generated cleanly.
	assert.FileExists(t, filepath.Join(tsOutDir, "wayfinder", "index.ts"))
	assert.FileExists(t, filepath.Join(tsOutDir, "wayfinder", "http.ts"))
	assert.FileExists(t, filepath.Join(tsOutDir, "types", "app", "models", "index.ts"))
	assert.FileExists(t, filepath.Join(tsOutDir, "actions", "app", "http", "controllers", "ArticleController.ts"))
	assert.FileExists(t, filepath.Join(tsOutDir, "routes", "articles", "index.ts"))

	// Verify Dart package outputs.
	assert.FileExists(t, filepath.Join(dartOutDir, "pubspec.yaml"))
	assert.FileExists(t, filepath.Join(dartOutDir, "lib", "blog_client.dart"))
	assert.FileExists(t, filepath.Join(dartOutDir, "lib", "src", "wayfinder", "wayfinder.dart"))
	assert.FileExists(t, filepath.Join(dartOutDir, "lib", "src", "wayfinder", "http_client.dart"))
	assert.FileExists(t, filepath.Join(dartOutDir, "lib", "src", "types", "types.dart"))
	assert.FileExists(t, filepath.Join(dartOutDir, "lib", "src", "types", "app", "models.dart"))
	assert.FileExists(t, filepath.Join(dartOutDir, "lib", "src", "types", "app", "http", "requests.dart"))
	assert.FileExists(t, filepath.Join(dartOutDir, "lib", "src", "types", "app", "http", "responses.dart"))
	assert.FileExists(t, filepath.Join(dartOutDir, "lib", "src", "actions", "actions.dart"))
	assert.FileExists(t, filepath.Join(dartOutDir, "lib", "src", "actions", "app", "http", "controllers", "article_controller.dart"))
	assert.FileExists(t, filepath.Join(dartOutDir, "lib", "src", "routes", "routes.dart"))
	assert.FileExists(t, filepath.Join(dartOutDir, "lib", "src", "routes", "articles_routes.dart"))

	// Verify generic response decoding on ArticleController.index in Dart.
	ctrlBytes, err := os.ReadFile(filepath.Join(dartOutDir, "lib", "src", "actions", "app", "http", "controllers", "article_controller.dart"))
	require.NoError(t, err)
	ctrlSrc := string(ctrlBytes)
	assert.Contains(t, ctrlSrc, "ListResponse<")
	assert.Contains(t, ctrlSrc, ".fromJson(json as Map<String, dynamic>, (e) => ")
	assert.Contains(t, ctrlSrc, "requestPatch(")
	assert.Contains(t, ctrlSrc, "UpsertArticleRequest ? body.toJson() : body")

	// Run `dart analyze` if Dart SDK is available in the environment.
	if dartPath, err := exec.LookPath("dart"); err == nil {
		pubGet := exec.Command(dartPath, "pub", "get")
		pubGet.Dir = dartOutDir
		if out, err := pubGet.CombinedOutput(); err == nil {
			analyze := exec.Command(dartPath, "analyze")
			analyze.Dir = dartOutDir
			out, err := analyze.CombinedOutput()
			require.NoError(t, err, "dart analyze failed:\n%s", string(out))
		} else {
			t.Logf("skipping dart analyze because dart pub get failed (offline?): %s", string(out))
		}
	}
}
