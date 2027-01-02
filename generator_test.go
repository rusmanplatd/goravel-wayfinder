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
	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/typescript"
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
	withHttp := true

	res, err := wf.Generate(contracts.GenerateOptions{
		Path:         outDir,
		WithForm:     &withForm,
		WithHttp:     &withHttp,
		ModulePrefix: "goravel",
	})
	require.NoError(t, err)
	require.NotNil(t, res)

	// Unrelated file is preserved; stale file is removed.
	assert.FileExists(t, userFile)
	assert.NoFileExists(t, staleFile)

	// Core files exist.
	assert.FileExists(t, filepath.Join(outDir, "wayfinder", "index.ts"))
	assert.FileExists(t, filepath.Join(outDir, "wayfinder", "http.ts"))
	assert.FileExists(t, filepath.Join(outDir, "actions", "index.ts"))
	assert.FileExists(t, filepath.Join(outDir, "actions", "app", "http", "controllers", "PostController.ts"))
	assert.FileExists(t, filepath.Join(outDir, "actions", "app", "http", "controllers", "TagController.ts"))
	assert.FileExists(t, filepath.Join(outDir, "actions", "app", "http", "controllers", "admin", "DashboardController.ts"))
	assert.FileExists(t, filepath.Join(outDir, "routes", "index.ts"))
	assert.FileExists(t, filepath.Join(outDir, "routes", "posts", "index.ts"))
	assert.FileExists(t, filepath.Join(outDir, "routes", "tags", "index.ts"))
	assert.FileExists(t, filepath.Join(outDir, "routes", "tenant", "index.ts"))

	// Check reserved keyword escaping, form variants, and HTTP fetch variants in PostController.ts.
	postCtrlBytes, err := os.ReadFile(filepath.Join(outDir, "actions", "app", "http", "controllers", "PostController.ts"))
	require.NoError(t, err)
	postCtrl := string(postCtrlBytes)
	assert.Contains(t, postCtrl, "export const deleteMethod: {")
	assert.Contains(t, postCtrl, "/*#__PURE__*/ createEndpoint('/posts/{id}', ['put', 'patch'], { params: [['id', '{id}']], form: true, http })")
	assert.Contains(t, postCtrl, "/*#__PURE__*/ createEndpoint('/posts/{id}', ['delete'], { params: [['id', '{id}']], form: true, http })")
	assert.Contains(t, postCtrl, "form: {")
	assert.Contains(t, postCtrl, "fetch: {")
	assert.Contains(t, postCtrl, "patch: <TResponse = unknown, TBody = unknown>")
	assert.NotContains(t, postCtrl, "Object.assign(")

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
			filepath.Join(outDir, "wayfinder", "http.ts"),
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
	assert.FileExists(t, filepath.Join(outDir2, "wayfinder", "http.ts"))
	assert.NoDirExists(t, filepath.Join(outDir2, "routes"))

	// Without WithHttp, .fetch helpers are omitted from generated action files while wayfinder/http.ts still exists.
	postCtrlBytes, err := os.ReadFile(filepath.Join(outDir2, "actions", "app", "http", "controllers", "PostController.ts"))
	require.NoError(t, err)
	assert.NotContains(t, string(postCtrlBytes), "fetch: {")
}

func TestRenderDomainRoute(t *testing.T) {
	tmpl, params := ir.ExtractParameters("{tenant}.example.com", "/projects/{id}")
	r := &ir.Route{
		Domain:      "{tenant}.example.com",
		Path:        "/projects/{id}",
		TemplateURL: tmpl,
		Methods:     []string{"get", "head"},
		Name:        "tenant.projects.show",
		Parameters:  params,
	}

	out := typescript.RenderModuleFile(
		"/tmp/out/routes/tenant/projects/index.ts",
		"/tmp/out/wayfinder/index.ts",
		[]typescript.EndpointSpec{{ExportName: "show", Route: r}},
		nil,
		"projects",
		true,
		false,
	)

	assert.Contains(t, out, "/*#__PURE__*/ createEndpoint('//{tenant}.example.com/projects/{id}', ['get', 'head'], { params: [['tenant', '{tenant}'], ['id', '{id}']], domain: true, form: true })")
	assert.Contains(t, out, "tenant: string | number, id: string | number")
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
	withHttp := true
	_, err = wf.Generate(contracts.GenerateOptions{
		Path:         outDir,
		WithForm:     &withForm,
		WithHttp:     &withHttp,
		ModulePrefix: "goravel",
	})
	require.NoError(t, err)

	// Compile generated TS to CommonJS JS and run runtime assertions.
	compileCmd := exec.Command(
		tscPath,
		"--strict",
		"--target", "ES2022",
		"--module", "CommonJS",
		"--moduleResolution", "Node",
		"--ignoreDeprecations", "6.0",
		"--outDir", jsDir,
		filepath.Join(outDir, "wayfinder", "index.ts"),
		filepath.Join(outDir, "wayfinder", "http.ts"),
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

	httpScript := `
const assert = require('node:assert/strict');
const PostController = require('./actions/app/http/controllers/PostController.js');
const routes = require('./routes/index.js');
const wf = require('./wayfinder/index.js');

(async () => {
  const calls = [];
  const mockFetch = async (url, init) => {
    calls.push({ url, init, headers: Object.fromEntries(new Headers(init.headers).entries()) });

    if (url.includes('/slow')) {
      return new Promise((_, reject) => {
        init.signal?.addEventListener('abort', () => reject(init.signal.reason || new Error('aborted')));
      });
    }

    if (url.includes('/posts/422-laravel')) {
      return new Response(
        JSON.stringify({ message: 'Validation failed', errors: { title: ['Title is required'] } }),
        { status: 422, statusText: 'Unprocessable Entity', headers: { 'Content-Type': 'application/json' } }
      );
    }

    if (url.includes('/posts/422-goravel')) {
      return new Response(
        JSON.stringify({ errors: { email: { required: 'email is required', email: 'invalid email' } } }),
        { status: 422, statusText: 'Unprocessable Entity', headers: { 'Content-Type': 'application/json' } }
      );
    }

    if (init.method === 'DELETE') {
      return new Response(null, { status: 204 });
    }

    return new Response(
      JSON.stringify({ ok: true, method: init.method, url, body: typeof init.body === 'string' ? init.body : (init.body instanceof FormData ? 'form-data' : null) }),
      { status: 200, headers: { 'Content-Type': 'application/json' } }
    );
  };

  let onRequestCount = 0;
  let onResponseCount = 0;
  let onErrorStatus = null;

  const client = wf.createHttpClient({
    baseUrl: 'https://api.example.com',
    headers: { 'X-App': 'wayfinder' },
    csrf: { token: () => 'csrf-secret' },
    fetch: mockFetch,
    onRequest: (ctx) => {
      onRequestCount++;
      ctx.headers.set('Authorization', 'Bearer token-123');
    },
    onResponse: (res) => {
      onResponseCount++;
      return res;
    },
    onError: (err) => {
      onErrorStatus = err.status;
    },
  });

  // 1. Standalone client with RouteDefinition
  const getRes = await client.request(PostController.show(42, { query: { page: 2 } }));
  assert.equal(getRes.ok, true);
  assert.equal(getRes.method, 'GET');
  assert.equal(getRes.url, 'https://api.example.com/posts/42?page=2');
  assert.equal(calls[0].headers['authorization'], 'Bearer token-123');
  assert.equal(calls[0].headers['x-app'], 'wayfinder');
  assert.equal(calls[0].headers['x-xsrf-token'], undefined); // GET should not attach CSRF

  // 2. Per-endpoint .fetch() with JSON body and CSRF header
  const postRes = await PostController.store.fetch({
    client,
    body: { title: 'Hello' },
  });
  assert.equal(postRes.method, 'POST');
  assert.equal(postRes.body, '{"title":"Hello"}');
  assert.equal(calls[1].headers['content-type'], 'application/json');
  assert.equal(calls[1].headers['x-xsrf-token'], 'csrf-secret');

  // 3. Per-verb .fetch.patch()
  const patchRes = await PostController.update.fetch.patch(7, {
    client,
    body: { title: 'Patched' },
  });
  assert.equal(patchRes.method, 'PATCH');
  assert.equal(patchRes.url, 'https://api.example.com/posts/7');

  // 4. FormData passthrough without forcing application/json
  const fd = new FormData();
  fd.append('name', 'doc');
  const fdRes = await PostController.store.fetch({ client, body: fd });
  assert.equal(fdRes.body, 'form-data');
  assert.equal(calls[3].headers['content-type'], undefined);

  // 5. 204 No Content returns undefined
  const delRes = await routes.posts.deleteMethod.fetch(9, { client });
  assert.equal(delRes, undefined);

  // 6. 422 Laravel-style validation errors
  await assert.rejects(
    () => client.request({ url: '/posts/422-laravel', method: 'post' }, { body: {} }),
    (err) => {
      assert.equal(wf.isHttpError(err), true);
      assert.equal(err.status, 422);
      assert.equal(err.isValidationError, true);
      assert.equal(err.message, 'Validation failed');
      assert.deepEqual(err.validationErrors, { title: ['Title is required'] });
      return true;
    }
  );
  assert.equal(onErrorStatus, 422);

  // 7. 422 Goravel-style nested map validation errors
  await assert.rejects(
    () => client.request({ url: '/posts/422-goravel', method: 'post' }, { body: {} }),
    (err) => {
      assert.equal(wf.isHttpError(err), true);
      assert.deepEqual(err.validationErrors, { email: ['email is required', 'invalid email'] });
      return true;
    }
  );

  // 8. Timeout aborts slow request
  await assert.rejects(
    () => client.request({ url: '/slow', method: 'get' }, { timeout: 25 }),
    (err) => err && (err.name === 'TimeoutError' || /timed out/i.test(err.message))
  );

  // 9. Default global http client with configureHttpClient
  wf.configureHttpClient({ baseUrl: 'https://global.example.com', fetch: mockFetch });
  const globalRes = await PostController.show.fetch(5);
  assert.equal(globalRes.url, 'https://global.example.com/posts/5');

  assert.ok(onRequestCount >= 7);
  assert.ok(onResponseCount >= 7);
})().catch((err) => {
  console.error(err);
  process.exit(1);
});
`
	httpRunCmd := exec.Command(nodePath, "-e", httpScript)
	httpRunCmd.Dir = jsDir
	httpRunOut, err := httpRunCmd.CombinedOutput()
	require.NoError(t, err, "node http client runtime assertions failed:\n%s", string(httpRunOut))
}

func TestTypeScriptPackageScaffoldingDefaultAndCustom(t *testing.T) {
	router := &stubRouter{
		infos: []contractshttp.Info{
			{Method: "GET", Path: "/api/posts", Name: "posts.index", Handler: "github.com/acme/app/app/http/controllers.(*PostController).Index"},
		},
	}

	// 1. Default TypeScript generation always emits package.json, tsconfig.json, index.ts
	defaultDir := t.TempDir()
	wf := NewWayfinder(nil, router)
	res, err := wf.Generate(contracts.GenerateOptions{
		Path:         defaultDir,
		ModulePrefix: "github.com/acme/app",
	})
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(defaultDir, "package.json"))
	assert.FileExists(t, filepath.Join(defaultDir, "tsconfig.json"))
	assert.FileExists(t, filepath.Join(defaultDir, "index.ts"))
	assert.FileExists(t, filepath.Join(defaultDir, "wayfinder", "index.ts"))
	assert.FileExists(t, filepath.Join(defaultDir, "actions", "index.ts"))
	assert.FileExists(t, filepath.Join(defaultDir, "routes", "index.ts"))
	assert.Contains(t, res.GeneratedFiles, filepath.Join(defaultDir, "package.json"))

	rawPkg, err := os.ReadFile(filepath.Join(defaultDir, "package.json"))
	require.NoError(t, err)
	pkgStr := string(rawPkg)
	assert.Contains(t, pkgStr, `"name": "wayfinder-client"`)
	assert.Contains(t, pkgStr, `"version": "0.1.0"`)
	assert.Contains(t, pkgStr, `"type": "module"`)
	assert.Contains(t, pkgStr, `"main": "./dist/index.js"`)
	assert.Contains(t, pkgStr, `"types": "./dist/index.d.ts"`)
	assert.Contains(t, pkgStr, `"dist"`)
	assert.Contains(t, pkgStr, `"index.html"`)
	assert.Contains(t, pkgStr, `"wayfinder-runtime"`)
	assert.Contains(t, pkgStr, `"README.md"`)
	assert.Contains(t, pkgStr, `"peerDependencies"`)
	assert.Contains(t, pkgStr, `"zod"`)

	rawIndex, err := os.ReadFile(filepath.Join(defaultDir, "index.ts"))
	require.NoError(t, err)
	assert.Contains(t, string(rawIndex), "export * from './wayfinder'")
	assert.Contains(t, string(rawIndex), "export * as actions from './actions'")
	assert.Contains(t, string(rawIndex), "export * as routes from './routes'")

	rawTSConfig, err := os.ReadFile(filepath.Join(defaultDir, "tsconfig.json"))
	require.NoError(t, err)
	assert.Contains(t, string(rawTSConfig), `"outDir": "./dist"`)
	assert.Contains(t, string(rawTSConfig), `"declaration": true`)

	// 2. Custom metadata, publishConfig, and skip_schemas=true
	customDir := t.TempDir()
	skipSchemas := true
	_, err = wf.Generate(contracts.GenerateOptions{
		ModulePrefix:   "github.com/acme/app",
		PackageLicense: "MIT",
		Targets:        []string{contracts.TargetTypeScript},
		TargetOptions: map[string]contracts.TargetGenerateOptions{
			contracts.TargetTypeScript: {
				Path:               customDir,
				SkipSchemas:        &skipSchemas,
				PackageName:        "@acme/api-client",
				PackageVersion:     "1.2.0",
				PackageDescription: "Custom TS client",
				PackageAuthor:      "Acme Dev",
				PackageRepository:  "https://github.com/acme/api-client",
				PackageHomepage:    "https://docs.acme.dev",
				Publish: contracts.PublishConfig{
					Registry: "https://npm.pkg.github.com",
					Access:   "restricted",
					Tag:      "next",
				},
			},
		},
	})
	require.NoError(t, err)

	customPkgBytes, err := os.ReadFile(filepath.Join(customDir, "package.json"))
	require.NoError(t, err)
	customPkg := string(customPkgBytes)
	assert.Contains(t, customPkg, `"name": "@acme/api-client"`)
	assert.Contains(t, customPkg, `"version": "1.2.0"`)
	assert.Contains(t, customPkg, `"license": "MIT"`)
	assert.Contains(t, customPkg, `"registry": "https://npm.pkg.github.com"`)
	assert.Contains(t, customPkg, `"access": "restricted"`)
	assert.Contains(t, customPkg, `"tag": "next"`)
	assert.NotContains(t, customPkg, `"zod"`)
}
