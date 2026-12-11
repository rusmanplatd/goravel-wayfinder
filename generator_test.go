package wayfinder

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	contractshttp "github.com/goravel/framework/contracts/http"
	contractsroute "github.com/goravel/framework/contracts/route"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
)

type stubRouter struct {
	contractsroute.Route
	infos []contractshttp.Info
}

func (s *stubRouter) GetRoutes() []contractshttp.Info {
	return s.infos
}

func sampleRoutes() []contractshttp.Info {
	return []contractshttp.Info{
		{
			Method:  contractshttp.MethodGet + "|" + contractshttp.MethodHead,
			Path:    "/",
			Name:    "home",
			Handler: "goravel/routes.Web.func1",
		},
		{
			Method:  contractshttp.MethodGet + "|" + contractshttp.MethodHead,
			Path:    "/posts",
			Name:    "posts.index",
			Handler: "goravel/app/http/controllers.(*PostController).Index-fm",
		},
		{
			Method:  contractshttp.MethodPost,
			Path:    "/posts",
			Name:    "posts.store",
			Handler: "goravel/app/http/controllers.(*PostController).Store-fm",
		},
		{
			Method:  contractshttp.MethodGet + "|" + contractshttp.MethodHead,
			Path:    "/posts/{id}",
			Name:    "posts.show",
			Handler: "goravel/app/http/controllers.(*PostController).Show-fm",
		},
		{
			Method:  contractshttp.MethodPut,
			Path:    "/posts/{id}",
			Name:    "posts.update",
			Handler: "goravel/app/http/controllers.(*PostController).Update-fm",
		},
		{
			Method:  contractshttp.MethodPatch,
			Path:    "/posts/{id}",
			Name:    "posts.update",
			Handler: "goravel/app/http/controllers.(*PostController).Update-fm",
		},
		{
			Method:  contractshttp.MethodDelete,
			Path:    "/posts/{id}",
			Name:    "posts.delete",
			Handler: "goravel/app/http/controllers.(*PostController).Delete-fm",
		},
		{
			Method:  contractshttp.MethodGet,
			Path:    "/users/{user}/archive/{year?}",
			Name:    "users.archive",
			Handler: "goravel/app/http/controllers.(*UserController).Archive-fm",
		},
		{
			Method:  contractshttp.MethodGet,
			Path:    "/dashboard/{section}",
			Name:    "tenant.dashboard",
			Handler: "goravel/app/http/controllers/admin.(*DashboardController).Show-fm",
		},
		{
			Method:  contractshttp.MethodResource,
			Path:    "/tags",
			Name:    "tags",
			Handler: "goravel/app/http/controllers.(*TagController)",
		},
		{
			Method:  contractshttp.MethodGet,
			Path:    "/health",
			Name:    "health",
			Handler: "goravel/app/http/controllers.HealthCheck",
		},
	}
}

func TestWayfinderGenerateEndToEnd(t *testing.T) {
	outDir := t.TempDir()

	// Create an unrelated user file to ensure regeneration does not touch it.
	userFile := filepath.Join(outDir, "app.ts")
	require.NoError(t, os.WriteFile(userFile, []byte("export const app = true\n"), 0o644))

	// Create a stale generated file to verify cleanup.
	staleFile := filepath.Join(outDir, "actions", "stale.ts")
	require.NoError(t, os.MkdirAll(filepath.Dir(staleFile), 0o755))
	require.NoError(t, os.WriteFile(staleFile, []byte("// stale\n"), 0o644))

	wf := NewWayfinder(nil, &stubRouter{infos: sampleRoutes()})
	withForm := true

	res, err := wf.Generate(contracts.GenerateOptions{
		Path:         outDir,
		WithForm:     &withForm,
		ModulePrefix: "goravel",
	})
	require.NoError(t, err)
	require.NotNil(t, res)

	// Unrelated file is preserved; stale file is removed.
	assert.FileExists(t, userFile)
	assert.NoFileExists(t, staleFile)

	// Core files exist.
	assert.FileExists(t, filepath.Join(outDir, "wayfinder", "index.ts"))
	assert.FileExists(t, filepath.Join(outDir, "actions", "index.ts"))
	assert.FileExists(t, filepath.Join(outDir, "actions", "app", "http", "controllers", "PostController.ts"))
	assert.FileExists(t, filepath.Join(outDir, "actions", "app", "http", "controllers", "TagController.ts"))
	assert.FileExists(t, filepath.Join(outDir, "actions", "app", "http", "controllers", "admin", "DashboardController.ts"))
	assert.FileExists(t, filepath.Join(outDir, "routes", "index.ts"))
	assert.FileExists(t, filepath.Join(outDir, "routes", "posts", "index.ts"))
	assert.FileExists(t, filepath.Join(outDir, "routes", "tags", "index.ts"))
	assert.FileExists(t, filepath.Join(outDir, "routes", "tenant", "index.ts"))

	// Check reserved keyword escaping and form variants in PostController.ts.
	postCtrlBytes, err := os.ReadFile(filepath.Join(outDir, "actions", "app", "http", "controllers", "PostController.ts"))
	require.NoError(t, err)
	postCtrl := string(postCtrlBytes)
	assert.Contains(t, postCtrl, "export const deleteMethod =")
	assert.Contains(t, postCtrl, "update.form = updateForm")
	assert.Contains(t, postCtrl, "_method: 'PUT'")
	assert.Contains(t, postCtrl, "_method: 'PATCH'")

	// Type-check generated TypeScript using tsc if installed in the environment.
	if tscPath, err := exec.LookPath("tsc"); err == nil {
		cmd := exec.Command(
			tscPath,
			"--noEmit",
			"--strict",
			"--target", "ES2022",
			"--module", "ESNext",
			"--moduleResolution", "bundler",
			filepath.Join(outDir, "wayfinder", "index.ts"),
			filepath.Join(outDir, "actions", "index.ts"),
			filepath.Join(outDir, "routes", "index.ts"),
		)
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "tsc strict typecheck failed:\n%s", string(output))
	}
}

func TestWayfinderSkipFlags(t *testing.T) {
	outDir := t.TempDir()
	wf := NewWayfinder(nil, &stubRouter{infos: sampleRoutes()})

	skipTrue := true
	res, err := wf.Generate(contracts.GenerateOptions{
		Path:         outDir,
		SkipActions:  &skipTrue,
		ModulePrefix: "goravel",
	})
	require.NoError(t, err)
	assert.Equal(t, 0, res.ActionsCount)
	assert.Greater(t, res.RoutesCount, 0)
	assert.NoDirExists(t, filepath.Join(outDir, "actions"))
	assert.FileExists(t, filepath.Join(outDir, "routes", "index.ts"))

	outDir2 := t.TempDir()
	res2, err := wf.Generate(contracts.GenerateOptions{
		Path:         outDir2,
		SkipRoutes:   &skipTrue,
		ModulePrefix: "goravel",
	})
	require.NoError(t, err)
	assert.Greater(t, res2.ActionsCount, 0)
	assert.Equal(t, 0, res2.RoutesCount)
	assert.FileExists(t, filepath.Join(outDir2, "actions", "index.ts"))
	assert.NoDirExists(t, filepath.Join(outDir2, "routes"))
}

func TestRenderDomainRoute(t *testing.T) {
	tmpl, params := ExtractParameters("{tenant}.example.com", "/projects/{id}")
	r := &Route{
		Domain:      "{tenant}.example.com",
		Path:        "/projects/{id}",
		TemplateURL: tmpl,
		Methods:     []string{"get", "head"},
		Name:        "tenant.projects.show",
		Parameters:  params,
	}

	out := RenderModuleFile(
		"/tmp/out/routes/tenant/projects/index.ts",
		"/tmp/out/wayfinder/index.ts",
		[]EndpointSpec{{ExportName: "show", Route: r}},
		nil,
		"projects",
		true,
	)

	assert.Contains(t, out, "url: '//{tenant}.example.com/projects/{id}'")
	assert.Contains(t, out, "tenant: string | number, id: string | number")
	assert.Contains(t, out, ".replace('{tenant}', parsedArgs.tenant.toString())")
	assert.Contains(t, out, ".replace('{id}', parsedArgs.id.toString())")
}

func TestGeneratedTypeScriptRuntime(t *testing.T) {
	tscPath, err := exec.LookPath("tsc")
	if err != nil {
		t.Skip("tsc not installed")
	}
	nodePath, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}

	outDir := t.TempDir()
	jsDir := filepath.Join(outDir, "dist")

	wf := NewWayfinder(nil, &stubRouter{infos: sampleRoutes()})
	withForm := true
	_, err = wf.Generate(contracts.GenerateOptions{
		Path:         outDir,
		WithForm:     &withForm,
		ModulePrefix: "goravel",
	})
	require.NoError(t, err)

	// Compile generated TS to ESM JS (NodeNext/bundler -> ES2022) and run runtime assertions.
	compileCmd := exec.Command(
		tscPath,
		"--strict",
		"--target", "ES2022",
		"--module", "CommonJS",
		"--moduleResolution", "Node",
		"--ignoreDeprecations", "6.0",
		"--outDir", jsDir,
		filepath.Join(outDir, "wayfinder", "index.ts"),
		filepath.Join(outDir, "actions", "index.ts"),
		filepath.Join(outDir, "routes", "index.ts"),
	)
	compileOut, err := compileCmd.CombinedOutput()
	require.NoError(t, err, "tsc compile failed:\n%s", string(compileOut))

	script := `
const assert = require('node:assert/strict');
const PostController = require('./actions/app/http/controllers/PostController.js');
const UserController = require('./actions/app/http/controllers/UserController.js');
const routes = require('./routes/index.js');
const wf = require('./wayfinder/index.js');

// Single param shorthand, tuple, and object forms
assert.deepEqual(PostController.show(42), { url: '/posts/42', method: 'get' });
assert.deepEqual(PostController.show([42]), { url: '/posts/42', method: 'get' });
assert.deepEqual(PostController.show({ id: 42 }), { url: '/posts/42', method: 'get' });
assert.deepEqual(PostController.show.head(42), { url: '/posts/42', method: 'head' });

// Query params serialization
assert.equal(
  PostController.show.url(42, { query: { page: 2, active: true, tags: ['go', 'ts'] } }),
  '/posts/42?page=2&active=1&tags%5B%5D=go&tags%5B%5D=ts'
);

// Form variants with method spoofing
assert.deepEqual(PostController.store.form(), { action: '/posts', method: 'post' });
assert.deepEqual(PostController.update.form(42), { action: '/posts/42?_method=PUT', method: 'post' });
assert.deepEqual(PostController.update.form.patch(42), { action: '/posts/42?_method=PATCH', method: 'post' });
assert.deepEqual(PostController.deleteMethod.form(42), { action: '/posts/42?_method=DELETE', method: 'post' });

// Optional parameter handling
assert.deepEqual(UserController.archive({ user: 7 }), { url: '/users/7/archive', method: 'get' });
assert.deepEqual(UserController.archive({ user: 7, year: 2026 }), { url: '/users/7/archive/2026', method: 'get' });

// Root route and named routes
assert.deepEqual(routes.home(), { url: '/', method: 'get' });
assert.deepEqual(routes.posts.show(9), { url: '/posts/9', method: 'get' });
assert.deepEqual(routes.tags.destroy(3), { url: '/tags/3', method: 'delete' });

// URL defaults
wf.addUrlDefault('id', 100);
assert.deepEqual(PostController.show({}), { url: '/posts/100', method: 'get' });
`
	runCmd := exec.Command(nodePath, "-e", script)
	runCmd.Dir = jsDir
	runOut, err := runCmd.CombinedOutput()
	require.NoError(t, err, "node runtime assertions failed:\n%s", string(runOut))
}
