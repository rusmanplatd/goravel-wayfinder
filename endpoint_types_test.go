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

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, target.WriteFileWithDirs(path, content))
}

func TestEndpointRequestResponseTypeInference(t *testing.T) {
	projectRoot := t.TempDir()
	outDir := filepath.Join(projectRoot, "resources", "js")

	// Write request structs
	writeTestFile(t, filepath.Join(projectRoot, "app", "http", "requests", "post_request.go"), `package requests

type StorePostRequest struct {
	Title string `+"`json:\"title\"`"+`
	Body  string `+"`json:\"body\"`"+`
}

type UpdatePostRequest struct {
	Title *string `+"`json:\"title,omitempty\"`"+`
}
`)

	// Write response structs (including a generic wrapper)
	writeTestFile(t, filepath.Join(projectRoot, "app", "http", "responses", "post_response.go"), `package responses

type PostResponse struct {
	ID    uint64 `+"`json:\"id\"`"+`
	Title string `+"`json:\"title\"`"+`
}

type ApiResponse[T any] struct {
	Data T `+"`json:\"data\"`"+`
}
`)

	// Write controller referencing request and response types
	writeTestFile(t, filepath.Join(projectRoot, "app", "http", "controllers", "post_controller.go"), `package controllers

import (
	"github.com/acme/app/app/http/requests"
	"github.com/acme/app/app/http/responses"
)

type PostController struct{}

func (c *PostController) Index(ctx any) any {
	var posts []responses.PostResponse
	return ctx.Response().Success().Json(posts)
}

func (c *PostController) Show(ctx any) any {
	return ctx.Response().Json(200, responses.ApiResponse[responses.PostResponse]{})
}

func (c *PostController) Store(ctx any) any {
	var req requests.StorePostRequest
	if err := ctx.Request().ValidateRequest(&req); err != nil {
		return ctx.Response().Json(422, map[string]any{"error": err})
	}
	return ctx.Response().Json(http.StatusCreated, responses.PostResponse{})
}

func (c *PostController) Update(ctx any) any {
	req := &requests.UpdatePostRequest{}
	_ = ctx.Request().Bind(req)
	return ctx.Response().Success().Json(&responses.PostResponse{})
}

func (c *PostController) Destroy(ctx any) any {
	return ctx.Response().Status(204).Json(nil)
}
`)

	infos := []contractshttp.Info{
		{
			Method:  contractshttp.MethodGet + "|" + contractshttp.MethodHead,
			Path:    "/posts",
			Name:    "posts.index",
			Handler: "github.com/acme/app/app/http/controllers.(*PostController).Index-fm",
		},
		{
			Method:  contractshttp.MethodGet + "|" + contractshttp.MethodHead,
			Path:    "/posts/{id}",
			Name:    "posts.show",
			Handler: "github.com/acme/app/app/http/controllers.(*PostController).Show-fm",
		},
		{
			Method:  contractshttp.MethodPost,
			Path:    "/posts",
			Name:    "posts.store",
			Handler: "github.com/acme/app/app/http/controllers.(*PostController).Store-fm",
		},
		{
			Method:  contractshttp.MethodPut + "|" + contractshttp.MethodPatch,
			Path:    "/posts/{id}",
			Name:    "posts.update",
			Handler: "github.com/acme/app/app/http/controllers.(*PostController).Update-fm",
		},
		{
			Method:  contractshttp.MethodDelete,
			Path:    "/posts/{id}",
			Name:    "posts.destroy",
			Handler: "github.com/acme/app/app/http/controllers.(*PostController).Destroy-fm",
		},
	}

	origWD, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(projectRoot))
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	wf := NewWayfinder(nil, &stubRouter{infos: infos})
	withHttp := true
	res, err := wf.Generate(contracts.GenerateOptions{
		Path:         outDir,
		WithHttp:     &withHttp,
		ModulePrefix: "github.com/acme/app",
	})
	require.NoError(t, err)
	require.NotNil(t, res)

	postCtrlBytes, err := os.ReadFile(filepath.Join(outDir, "actions", "app", "http", "controllers", "PostController.ts"))
	require.NoError(t, err)
	postCtrl := string(postCtrlBytes)

	// Verify type imports
	assert.Contains(t, postCtrl, "import type { StorePostRequest, UpdatePostRequest } from '../../../../types/app/http/requests'")
	assert.Contains(t, postCtrl, "import type { ApiResponse, PostResponse } from '../../../../types/app/http/responses'")

	// Verify RouteDefinition generics
	assert.Contains(t, postCtrl, "export const index: {\n    (options?: RouteQueryOptions): RouteDefinition<'get', PostResponse[], unknown>")
	assert.Contains(t, postCtrl, "head: (options?: RouteQueryOptions) => RouteDefinition<'head'>")
	assert.Contains(t, postCtrl, "export const show: {\n    (args: { id: string | number } | [id: string | number] | string | number, options?: RouteQueryOptions): RouteDefinition<'get', ApiResponse<PostResponse>, unknown>")
	assert.Contains(t, postCtrl, "export const store: {\n    (options?: RouteQueryOptions): RouteDefinition<'post', PostResponse, StorePostRequest>")
	assert.Contains(t, postCtrl, "export const update: {\n    (args: { id: string | number } | [id: string | number] | string | number, options?: RouteQueryOptions): RouteDefinition<'put', PostResponse, UpdatePostRequest>")
	assert.Contains(t, postCtrl, "export const destroy: {\n    (args: { id: string | number } | [id: string | number] | string | number, options?: RouteQueryOptions): RouteDefinition<'delete'>")

	// Verify .fetch() default generic parameters
	assert.Contains(t, postCtrl, "<TResponse = PostResponse[], TBody = unknown>(options?: EndpointFetchOptions<TBody>): Promise<TResponse>")
	assert.Contains(t, postCtrl, "<TResponse = ApiResponse<PostResponse>, TBody = unknown>(args: { id: string | number } | [id: string | number] | string | number, options?: EndpointFetchOptions<TBody>): Promise<TResponse>")
	assert.Contains(t, postCtrl, "<TResponse = PostResponse, TBody = StorePostRequest>(options?: EndpointFetchOptions<TBody>): Promise<TResponse>")
	assert.Contains(t, postCtrl, "<TResponse = PostResponse, TBody = UpdatePostRequest>(args: { id: string | number } | [id: string | number] | string | number, options?: EndpointFetchOptions<TBody>): Promise<TResponse>")
	assert.Contains(t, postCtrl, "patch: <TResponse = PostResponse, TBody = UpdatePostRequest>(args: { id: string | number } | [id: string | number] | string | number, options?: EndpointFetchOptions<TBody>) => Promise<TResponse>")

	// Named routes should also carry inferred types
	postsRouteBytes, err := os.ReadFile(filepath.Join(outDir, "routes", "posts", "index.ts"))
	require.NoError(t, err)
	postsRoute := string(postsRouteBytes)
	assert.Contains(t, postsRoute, "import type { StorePostRequest, UpdatePostRequest } from '../../types/app/http/requests'")
	assert.Contains(t, postsRoute, "<TResponse = PostResponse, TBody = StorePostRequest>(options?: EndpointFetchOptions<TBody>): Promise<TResponse>")

	// Type-check generated files + consumer usage (including @ts-expect-error negative checks!) with tsc --strict.
	if tscPath, err := exec.LookPath("tsc"); err == nil {
		consumerFile := filepath.Join(outDir, "consumer_check.ts")
		writeTestFile(t, consumerFile, `import { http } from './wayfinder'
import { index, show, store, update, destroy } from './actions/app/http/controllers/PostController'
import type { PostResponse, ApiResponse } from './types/app/http/responses'

async function verifyTypes() {
    // 1. Standalone http.request infers response & checks body automatically
    const list: PostResponse[] = await http.request(index())
    const single: ApiResponse<PostResponse> = await http.request(show(1))
    const created: PostResponse = await http.request(store(), {
        body: { title: 'Hello', body: 'World' },
    })
    const updated: PostResponse = await http.request(update.patch(1), {
        body: { title: 'Updated' },
    })
    // Untyped route still allows explicit generic override
    const custom: { deleted: boolean } = await http.request<{ deleted: boolean }>(destroy(1))

    // 2. Per-endpoint .fetch() infers response & checks body automatically
    const list2: PostResponse[] = await index.fetch()
    const single2: ApiResponse<PostResponse> = await show.fetch(1)
    const created2: PostResponse = await store.fetch({
        body: { title: 'Hello', body: 'World' },
    })
    const updated2: PostResponse = await update.fetch.patch(1, {
        body: { title: 'Updated' },
    })
    // Explicit override on .fetch() still works
    const custom2: string = await show.fetch<string>(1)

    // 3. Negative checks: invalid body fields must be rejected by tsc
    // @ts-expect-error missing required 'body' field on StorePostRequest
    await store.fetch({ body: { title: 'Only title' } })
    // @ts-expect-error invalid field type on StorePostRequest
    await http.request(store(), { body: { title: 123, body: 'World' } })

    void [list, single, created, updated, custom, list2, single2, created2, updated2, custom2]
}
void verifyTypes
`)

		cmd := exec.Command(
			tscPath,
			"--noEmit",
			"--strict",
			"--target", "ES2022",
			"--module", "ESNext",
			"--moduleResolution", "bundler",
			consumerFile,
		)
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "tsc strict typecheck failed:\n%s", string(output))
	}
}
