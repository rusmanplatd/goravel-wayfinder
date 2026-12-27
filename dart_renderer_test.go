package wayfinder

import (
	"os"
	"path/filepath"
	"testing"

	contractshttp "github.com/goravel/framework/contracts/http"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"

	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

func TestGenerateDartActionsAndNamedRoutes(t *testing.T) {
	outDir := t.TempDir()
	wf := NewWayfinder(nil, &stubRouter{infos: sampleRoutes()})

	res, err := wf.Generate(contracts.GenerateOptions{
		Targets:      []string{contracts.TargetDart},
		Path:         outDir,
		ModulePrefix: "goravel",
		TargetOptions: map[string]contracts.TargetGenerateOptions{
			contracts.TargetDart: {
				PackageName: "demo_client",
			},
		},
	})
	require.NoError(t, err)
	require.NotNil(t, res)
	assert.Greater(t, res.ActionsCount, 0)
	assert.Greater(t, res.RoutesCount, 0)

	// Controller action files exist in snake_case.
	postCtrlPath := filepath.Join(outDir, "lib", "src", "actions", "app", "http", "controllers", "post_controller.dart")
	assert.FileExists(t, postCtrlPath)
	assert.FileExists(t, filepath.Join(outDir, "lib", "src", "actions", "app", "http", "controllers", "user_controller.dart"))
	assert.FileExists(t, filepath.Join(outDir, "lib", "src", "actions", "app", "http", "controllers", "admin", "dashboard_controller.dart"))
	assert.FileExists(t, filepath.Join(outDir, "lib", "src", "actions", "actions.dart"))

	postBytes, err := os.ReadFile(postCtrlPath)
	require.NoError(t, err)
	postSrc := string(postBytes)

	assert.Contains(t, postSrc, "abstract final class PostController {")
	assert.Contains(t, postSrc, "static const _PostControllerShowEndpoint show = _PostControllerShowEndpoint();")
	assert.Contains(t, postSrc, "static const _PostControllerUpdateEndpoint update = _PostControllerUpdateEndpoint();")
	assert.Contains(t, postSrc, "static const _PostControllerDeleteEndpoint delete = _PostControllerDeleteEndpoint();")
	// Multi-method update (PUT|PATCH) exposes both requestPut and requestPatch.
	assert.Contains(t, postSrc, "Future<dynamic> requestPut(")
	assert.Contains(t, postSrc, "Future<dynamic> requestPatch(")
	assert.Contains(t, postSrc, "RouteDefinition patch(")
	assert.Contains(t, postSrc, "Future<Response<dynamic>> raw(")

	// Optional parameter on UserController.archive.
	userBytes, err := os.ReadFile(filepath.Join(outDir, "lib", "src", "actions", "app", "http", "controllers", "user_controller.dart"))
	require.NoError(t, err)
	userSrc := string(userBytes)
	assert.Contains(t, userSrc, "RouteParamSpec(name: 'year', placeholder: '{year?}', optional: true)")
	assert.Contains(t, userSrc, "required Object user, Object? year")

	// Named routes files exist.
	postsRoutesPath := filepath.Join(outDir, "lib", "src", "routes", "posts_routes.dart")
	rootRoutesPath := filepath.Join(outDir, "lib", "src", "routes", "root_routes.dart")
	assert.FileExists(t, postsRoutesPath)
	assert.FileExists(t, rootRoutesPath)
	assert.FileExists(t, filepath.Join(outDir, "lib", "src", "routes", "routes.dart"))

	postsRoutesBytes, err := os.ReadFile(postsRoutesPath)
	require.NoError(t, err)
	assert.Contains(t, string(postsRoutesBytes), "abstract final class PostsRoutes {")
	assert.Contains(t, string(postsRoutesBytes), "static const _PostsRoutesShowEndpoint show")

	// Public package barrel exports actions and routes.
	barrelBytes, err := os.ReadFile(filepath.Join(outDir, "lib", "demo_client.dart"))
	require.NoError(t, err)
	assert.Contains(t, string(barrelBytes), "export 'src/actions/actions.dart';")
	assert.Contains(t, string(barrelBytes), "export 'src/routes/routes.dart';")
}

func TestGenerateDartTypedEndpointWiring(t *testing.T) {
	rootDir := t.TempDir()

	require.NoError(t, target.WriteFileWithDirs(filepath.Join(rootDir, "app", "models", "post.go"), `package models

type Post struct {
	ID    uint   `+"`json:\"id\"`"+`
	Title string `+"`json:\"title\"`"+`
}
`))
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(rootDir, "app", "http", "requests", "post_request.go"), `package requests

type CreatePostRequest struct {
	Title string `+"`json:\"title\"`"+`
}
`))
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(rootDir, "app", "http", "controllers", "post_controller.go"), `package controllers

import (
	"example.com/app/app/http/requests"
	"example.com/app/app/models"
)

type PostController struct{}

func (c *PostController) Show(ctx any) any {
	var post models.Post
	return ctx.(interface{ Response() interface{ Success() interface{ Json(any) any } } }).Response().Success().Json(post)
}

func (c *PostController) Store(ctx any) any {
	var req requests.CreatePostRequest
	_ = ctx.(interface{ Request() interface{ ValidateRequest(any) error } }).Request().ValidateRequest(&req)
	var post models.Post
	return ctx.(interface{ Response() interface{ Success() interface{ Json(any) any } } }).Response().Success().Json(post)
}
`))

	outDir := filepath.Join(t.TempDir(), "dart_pkg")
	wf := NewWayfinder(nil, &stubRouter{
		infos: []contractshttp.Info{
			{
				Method:  contractshttp.MethodGet,
				Path:    "/posts/{id}",
				Name:    "posts.show",
				Handler: "example.com/app/app/http/controllers.(*PostController).Show-fm",
			},
			{
				Method:  contractshttp.MethodPost,
				Path:    "/posts",
				Name:    "posts.store",
				Handler: "example.com/app/app/http/controllers.(*PostController).Store-fm",
			},
		},
	})

	// Run from rootDir so relative paths resolve cleanly.
	origWd, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(rootDir))
	defer func() { _ = os.Chdir(origWd) }()

	res, err := wf.Generate(contracts.GenerateOptions{
		Targets:      []string{contracts.TargetDart},
		Path:         outDir,
		ModulePrefix: "example.com/app",
	})
	require.NoError(t, err)
	assert.Equal(t, 2, res.ActionsCount)
	assert.Equal(t, 2, res.RoutesCount)
	assert.Equal(t, 2, res.TypesCount)

	postCtrlBytes, err := os.ReadFile(filepath.Join(outDir, "lib", "src", "actions", "app", "http", "controllers", "post_controller.dart"))
	require.NoError(t, err)
	postCtrl := string(postCtrlBytes)

	// Typed response deserialization + typed request serialization.
	assert.Contains(t, postCtrl, "Future<_t0.Post> request(")
	assert.Contains(t, postCtrl, "_t0.Post.fromJson(json as Map<String, dynamic>)")
	assert.Contains(t, postCtrl, "body is _t1.CreatePostRequest ? body.toJson() : body")
}
