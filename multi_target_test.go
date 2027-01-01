package wayfinder

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	contractsconfig "github.com/goravel/framework/contracts/config"
	contractshttp "github.com/goravel/framework/contracts/http"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

type stubConfig struct {
	contractsconfig.Config
	values map[string]any
}

func (s *stubConfig) Get(path string, defaultValue ...any) any {
	if v, ok := s.values[path]; ok {
		return v
	}
	if len(defaultValue) > 0 {
		return defaultValue[0]
	}
	return nil
}

func (s *stubConfig) GetString(path string, defaultValue ...string) string {
	if v, ok := s.values[path].(string); ok {
		return v
	}
	if len(defaultValue) > 0 {
		return defaultValue[0]
	}
	return ""
}

func (s *stubConfig) GetBool(path string, defaultValue ...bool) bool {
	if v, ok := s.values[path].(bool); ok {
		return v
	}
	if len(defaultValue) > 0 {
		return defaultValue[0]
	}
	return false
}

func TestResolveOptionsLegacyDefault(t *testing.T) {
	cfg := &stubConfig{
		values: map[string]any{
			"wayfinder.path":        "resources/frontend",
			"wayfinder.with_http":   true,
			"wayfinder.skip_routes": true,
		},
	}
	wf := NewWayfinder(cfg, &stubRouter{})
	resolved, err := wf.resolveOptions()
	require.NoError(t, err)
	require.Len(t, resolved.Targets, 1)
	assert.Equal(t, contracts.TargetTypeScript, resolved.Targets[0].Target)
	assert.Equal(t, "resources/frontend", resolved.Targets[0].Path)
	assert.True(t, resolved.Targets[0].WithHttp)
	assert.True(t, resolved.Targets[0].SkipRoutes)
}

func TestResolveOptionsMultiTargetConfigAndOverrides(t *testing.T) {
	cfg := &stubConfig{
		values: map[string]any{
			"wayfinder.module_prefix": "example.com/app",
			"wayfinder.with_http":     true,
			"wayfinder.targets": map[string]any{
				"ts": map[string]any{
					"path":        "resources/js",
					"skip_routes": false,
				},
				"dart": map[string]any{
					"path":            "packages/api_client",
					"skip_routes":     true,
					"package_name":    "api_client",
					"package_version": "1.2.3",
					"dio_version":     "^5.8.0",
				},
			},
		},
	}

	wf := NewWayfinder(cfg, &stubRouter{})
	resolved, err := wf.resolveOptions()
	require.NoError(t, err)
	require.Len(t, resolved.Targets, 2)

	assert.Equal(t, "example.com/app", resolved.ModulePrefix)

	tsTarget := resolved.Targets[0]
	assert.Equal(t, contracts.TargetTypeScript, tsTarget.Target)
	assert.Equal(t, "resources/js", tsTarget.Path)
	assert.False(t, tsTarget.SkipRoutes)
	assert.True(t, tsTarget.WithHttp)

	dartTarget := resolved.Targets[1]
	assert.Equal(t, contracts.TargetDart, dartTarget.Target)
	assert.Equal(t, "packages/api_client", dartTarget.Path)
	assert.True(t, dartTarget.SkipRoutes)
	assert.True(t, dartTarget.WithHttp)
	assert.Equal(t, "api_client", dartTarget.PackageName)
	assert.Equal(t, "1.2.3", dartTarget.PackageVersion)
	assert.Equal(t, "^5.8.0", dartTarget.OptionString("dio_version", ""))
}

func TestResolveOptionsSingleDartTargetWithPath(t *testing.T) {
	wf := NewWayfinder(nil, &stubRouter{})
	resolved, err := wf.resolveOptions(contracts.GenerateOptions{
		Targets: []string{"dart"},
		Path:    "dist/dart",
	})
	require.NoError(t, err)
	require.Len(t, resolved.Targets, 1)
	assert.Equal(t, contracts.TargetDart, resolved.Targets[0].Target)
	assert.Equal(t, "dist/dart", resolved.Targets[0].Path)
}

func TestResolveOptionsRejectsUnsupportedTarget(t *testing.T) {
	wf := NewWayfinder(nil, &stubRouter{})
	_, err := wf.resolveOptions(contracts.GenerateOptions{
		Targets: []string{"ts", "ruby"},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `unsupported target "ruby"`)
	assert.Contains(t, err.Error(), "ts, dart, kotlin, ktor, go, swift, alamofire, java, spring, python, aiohttp")
}

func TestResolveOptionsUniformDefaultsAndGolangAlias(t *testing.T) {
	wf := NewWayfinder(nil, &stubRouter{})
	resolved, err := wf.resolveOptions(contracts.GenerateOptions{
		Targets: []string{"ts", "dart", "kotlin", "kotlin-ktor", "ktor", "golang", "go", "swift", "swift-alamofire", "alamofire", "apache-httpclient", "java", "spring-restclient", "spring", "requests", "python-requests", "python", "python-aiohttp", "aiohttp"},
	})
	require.NoError(t, err)
	require.Len(t, resolved.Targets, 11)

	expected := map[string]string{
		contracts.TargetTypeScript: "resources/wayfinder/ts",
		contracts.TargetDart:       "resources/wayfinder/dart",
		contracts.TargetKotlin:     "resources/wayfinder/kotlin",
		contracts.TargetKtor:       "resources/wayfinder/ktor",
		contracts.TargetGo:         "resources/wayfinder/go",
		contracts.TargetSwift:      "resources/wayfinder/swift",
		contracts.TargetAlamofire:  "resources/wayfinder/alamofire",
		contracts.TargetJava:       "resources/wayfinder/java",
		contracts.TargetSpring:     "resources/wayfinder/spring",
		contracts.TargetPython:     "resources/wayfinder/python",
		contracts.TargetAiohttp:    "resources/wayfinder/aiohttp",
	}
	for _, tgt := range resolved.Targets {
		assert.Equal(t, expected[tgt.Target], tgt.Path)
	}
}

func TestGenerateAllFiveTargetsInOneRun(t *testing.T) {
	projectRoot := t.TempDir()
	origWD, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(projectRoot))
	t.Cleanup(func() { _ = os.Chdir(origWD) })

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

	wf := NewWayfinder(nil, &stubRouter{infos: infos})
	res, err := wf.Generate(contracts.GenerateOptions{
		Targets:      []string{"ts", "dart", "kotlin", "kotlin-ktor", "golang", "swift", "swift-alamofire", "apache-httpclient", "spring-restclient"},
		ModulePrefix: "github.com/acme/app",
		TargetOptions: map[string]contracts.TargetGenerateOptions{
			contracts.TargetKotlin: {
				Options: map[string]any{"kotlin_package": "com.acme.api"},
			},
			contracts.TargetKtor: {
				Options: map[string]any{"kotlin_package": "com.acme.ktor"},
			},
			contracts.TargetGo: {
				Options: map[string]any{"module_path": "github.com/acme/wayfinder-go-client"},
			},
			contracts.TargetSwift: {
				PackageName: "AcmeSwiftClient",
			},
			contracts.TargetAlamofire: {
				PackageName: "AcmeAlamofireClient",
			},
			contracts.TargetJava: {
				Options: map[string]any{"java_package": "com.acme.java"},
			},
			contracts.TargetSpring: {
				Options: map[string]any{"java_package": "com.acme.spring"},
			},
		},
	})
	require.NoError(t, err)
	require.Len(t, res.Targets, 9)

	assert.FileExists(t, filepath.Join(projectRoot, "resources", "wayfinder", "ts", "wayfinder", "index.ts"))
	assert.FileExists(t, filepath.Join(projectRoot, "resources", "wayfinder", "dart", "pubspec.yaml"))
	assert.FileExists(t, filepath.Join(projectRoot, "resources", "wayfinder", "kotlin", "build.gradle.kts"))
	assert.FileExists(t, filepath.Join(projectRoot, "resources", "wayfinder", "ktor", "build.gradle.kts"))
	assert.FileExists(t, filepath.Join(projectRoot, "resources", "wayfinder", "go", "go.mod"))
	assert.FileExists(t, filepath.Join(projectRoot, "resources", "wayfinder", "swift", "Package.swift"))
	assert.FileExists(t, filepath.Join(projectRoot, "resources", "wayfinder", "alamofire", "Package.swift"))
	assert.FileExists(t, filepath.Join(projectRoot, "resources", "wayfinder", "java", "build.gradle.kts"))
	assert.FileExists(t, filepath.Join(projectRoot, "resources", "wayfinder", "spring", "build.gradle.kts"))

	// Verify generated Go package compiles cleanly.
	goDir := filepath.Join(projectRoot, "resources", "wayfinder", "go")
	cmd := exec.Command("go", "build", "./...")
	cmd.Dir = goDir
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "generated Go module failed go build: %s", string(out))
}

func TestMultiTargetExplorerRootIndexHTML(t *testing.T) {
	projectRoot := t.TempDir()
	origWD, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(projectRoot))
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	infos := []contractshttp.Info{
		{Method: "GET|HEAD", Path: "/posts/{id}", Name: "posts.show", Handler: "github.com/acme/app/app/http/controllers.(*PostController).Show-fm"},
	}

	wf := NewWayfinder(nil, &stubRouter{infos: infos})
	withDocsTrue := true
	withDocsFalse := false
	allTargets := []string{
		contracts.TargetTypeScript,
		contracts.TargetDart,
		contracts.TargetKotlin,
		contracts.TargetKtor,
		contracts.TargetGo,
		contracts.TargetSwift,
		contracts.TargetAlamofire,
		contracts.TargetJava,
		contracts.TargetSpring,
	}

	// 1. All 9 targets emit <targetOutputPath>/index.html when with_docs is enabled;
	//    except dart which overrides with_docs to false.
	res, err := wf.Generate(contracts.GenerateOptions{
		Targets:      allTargets,
		ModulePrefix: "github.com/acme/app",
		WithDocs:     &withDocsTrue,
		TargetOptions: map[string]contracts.TargetGenerateOptions{
			contracts.TargetDart: {
				WithDocs: &withDocsFalse,
			},
		},
	})
	require.NoError(t, err)
	require.Len(t, res.Targets, 9)

	for _, name := range allTargets {
		tr := res.Targets[name]
		require.NotNil(t, tr, "missing result for target %s", name)
		indexPath := filepath.Join(tr.OutputPath, "index.html")
		if name == contracts.TargetDart {
			assert.Empty(t, tr.DocsPath)
			assert.NoFileExists(t, indexPath)
			assert.NoDirExists(t, filepath.Join(tr.OutputPath, "wayfinder-runtime"))
		} else {
			assert.Equal(t, indexPath, tr.DocsPath)
			assert.FileExists(t, indexPath)
			assert.Contains(t, tr.GeneratedFiles, indexPath)
			switch name {
			case contracts.TargetTypeScript:
				assert.FileExists(t, filepath.Join(tr.OutputPath, "wayfinder-runtime", "ts-offline.js"))
			case contracts.TargetGo:
				assert.FileExists(t, filepath.Join(tr.OutputPath, "wayfinder-runtime", "wasm_exec.js"))
				assert.FileExists(t, filepath.Join(tr.OutputPath, "wayfinder-runtime", "yaegi.wasm.js"))
			default:
				assert.NoDirExists(t, filepath.Join(tr.OutputPath, "wayfinder-runtime"))
			}
		}
	}

	// TypeScript target must no longer emit legacy wayfinder/explorer.html.
	tsResult := res.Targets[contracts.TargetTypeScript]
	assert.NoFileExists(t, filepath.Join(tsResult.OutputPath, "wayfinder", "explorer.html"))

	// 2. Disabling with_docs removes stale Wayfinder-generated index.html files.
	resOff, err := wf.Generate(contracts.GenerateOptions{
		Targets:      []string{contracts.TargetTypeScript, contracts.TargetGo},
		ModulePrefix: "github.com/acme/app",
		WithDocs:     &withDocsFalse,
	})
	require.NoError(t, err)
	for _, name := range []string{contracts.TargetTypeScript, contracts.TargetGo} {
		tr := resOff.Targets[name]
		assert.Empty(t, tr.DocsPath)
		assert.NoFileExists(t, filepath.Join(tr.OutputPath, "index.html"))
		assert.NoDirExists(t, filepath.Join(tr.OutputPath, "wayfinder-runtime"))
	}
}

func TestMultiTargetReadmeGenerationAndOverwrite(t *testing.T) {
	allTargets := []string{
		contracts.TargetTypeScript,
		contracts.TargetDart,
		contracts.TargetKotlin,
		contracts.TargetKtor,
		contracts.TargetGo,
		contracts.TargetSwift,
		contracts.TargetAlamofire,
		contracts.TargetJava,
		contracts.TargetSpring,
		contracts.TargetPython,
		contracts.TargetAiohttp,
	}

	tmpBase := t.TempDir()
	targetOpts := make(map[string]contracts.TargetGenerateOptions, len(allTargets))
	for _, name := range allTargets {
		dir := filepath.Join(tmpBase, name)
		targetOpts[name] = contracts.TargetGenerateOptions{Path: dir}
		// Seed a pre-existing README.md to verify it is always overwritten.
		require.NoError(t, os.MkdirAll(dir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Old Custom README\n"), 0o644))
	}

	router := &stubRouter{
		infos: []contractshttp.Info{
			{Method: "GET", Path: "/api/posts", Name: "posts.index", Handler: "github.com/acme/app/app/http/controllers.(*PostController).Index"},
			{Method: "GET", Path: "/api/posts/{id}", Name: "posts.show", Handler: "github.com/acme/app/app/http/controllers.(*PostController).Show"},
			{Method: "POST", Path: "/api/posts", Name: "posts.store", Handler: "github.com/acme/app/app/http/controllers.(*PostController).Store"},
		},
	}

	withDocsFalse := false
	wf := NewWayfinder(nil, router)
	res, err := wf.Generate(contracts.GenerateOptions{
		Targets:       allTargets,
		ModulePrefix:  "github.com/acme/app",
		WithDocs:      &withDocsFalse,
		TargetOptions: targetOpts,
	})
	require.NoError(t, err)
	require.Len(t, res.Targets, len(allTargets))

	for _, name := range allTargets {
		tr := res.Targets[name]
		require.NotNil(t, tr, "missing target %s", name)
		readmePath := filepath.Join(tr.OutputPath, "README.md")
		assert.FileExists(t, readmePath)
		assert.Contains(t, tr.GeneratedFiles, readmePath)

		raw, err := os.ReadFile(readmePath)
		require.NoError(t, err)
		content := string(raw)
		assert.NotContains(t, content, "# Old Custom README")
		assert.Contains(t, content, "## Usage Examples")
		assert.Contains(t, content, "/api/posts")
		assert.Contains(t, content, "wayfinder:generate --target="+name)
	}
}

func TestResolveOptionsPackageMetadataAndPublishInheritance(t *testing.T) {
	cfg := &stubConfig{values: map[string]any{
		"wayfinder.package_version":    "2.0.0",
		"wayfinder.package_license":    "MIT",
		"wayfinder.package_author":     "Acme Dev",
		"wayfinder.package_repository": "https://github.com/acme/clients",
		"wayfinder.package_homepage":   "https://docs.acme.dev",
		"wayfinder.publish": map[string]any{
			"access": "restricted",
		},
		"wayfinder.targets": map[string]any{
			"ts": map[string]any{
				"path":         "out/ts",
				"package_name": "@acme/client",
				"publish": map[string]any{
					"registry":  "https://npm.pkg.github.com",
					"token_env": "NPM_TOKEN",
				},
			},
			"dart": map[string]any{
				"path":            "out/dart",
				"package_version": "2.1.0",
				"publish": map[string]any{
					"registry":  "https://pub.internal.acme.dev",
					"token_env": "PUB_TOKEN",
				},
			},
		},
	}}

	wf := NewWayfinder(cfg, &stubRouter{})
	resolved, err := wf.resolveOptions()
	require.NoError(t, err)
	require.Len(t, resolved.Targets, 2)

	byTarget := make(map[string]int, len(resolved.Targets))
	for i, tgt := range resolved.Targets {
		byTarget[tgt.Target] = i
	}

	tsOpt := resolved.Targets[byTarget[contracts.TargetTypeScript]]
	assert.Equal(t, "@acme/client", tsOpt.PackageName)
	assert.Equal(t, "2.0.0", tsOpt.PackageVersion)
	assert.Equal(t, "MIT", tsOpt.PackageLicense)
	assert.Equal(t, "Acme Dev", tsOpt.PackageAuthor)
	assert.Equal(t, "https://github.com/acme/clients", tsOpt.PackageRepository)
	assert.Equal(t, "https://docs.acme.dev", tsOpt.PackageHomepage)
	assert.Equal(t, "restricted", tsOpt.Publish.Access)
	assert.Equal(t, "https://npm.pkg.github.com", tsOpt.Publish.Registry)
	assert.Equal(t, "NPM_TOKEN", tsOpt.Publish.TokenEnv)

	dartOpt := resolved.Targets[byTarget[contracts.TargetDart]]
	assert.Equal(t, "2.1.0", dartOpt.PackageVersion)
	assert.Equal(t, "MIT", dartOpt.PackageLicense)
	assert.Equal(t, "https://pub.internal.acme.dev", dartOpt.Publish.Registry)
	assert.Equal(t, "PUB_TOKEN", dartOpt.Publish.TokenEnv)
}

func TestAllTargetPublishReadyManifestsAndExplorerAssets(t *testing.T) {
	allTargets := []string{
		contracts.TargetTypeScript,
		contracts.TargetDart,
		contracts.TargetKotlin,
		contracts.TargetKtor,
		contracts.TargetGo,
		contracts.TargetSwift,
		contracts.TargetAlamofire,
		contracts.TargetJava,
		contracts.TargetSpring,
		contracts.TargetPython,
		contracts.TargetAiohttp,
	}

	tmpBase := t.TempDir()
	targetOpts := make(map[string]contracts.TargetGenerateOptions, len(allTargets))
	for _, name := range allTargets {
		opts := contracts.TargetGenerateOptions{
			Path: filepath.Join(tmpBase, name),
		}
		switch name {
		case contracts.TargetDart:
			opts.Publish = contracts.PublishConfig{Registry: "https://pub.internal.acme.dev"}
		case contracts.TargetKotlin, contracts.TargetKtor, contracts.TargetJava, contracts.TargetSpring:
			opts.Publish = contracts.PublishConfig{
				Registry:    "https://maven.pkg.github.com/acme/wayfinder",
				UsernameEnv: "GITHUB_ACTOR",
				PasswordEnv: "GITHUB_TOKEN",
			}
		}
		targetOpts[name] = opts
	}

	router := &stubRouter{
		infos: []contractshttp.Info{
			{Method: "GET", Path: "/api/posts", Name: "posts.index", Handler: "github.com/acme/app/app/http/controllers.(*PostController).Index"},
		},
	}

	withDocsFalse := false
	wf := NewWayfinder(nil, router)
	res, err := wf.Generate(contracts.GenerateOptions{
		Targets:           allTargets,
		ModulePrefix:      "github.com/acme/app",
		PackageVersion:    "1.5.0",
		PackageLicense:    "MIT",
		PackageAuthor:     "Acme Dev",
		PackageRepository: "https://github.com/acme/clients",
		PackageHomepage:   "https://docs.acme.dev",
		WithDocs:          &withDocsFalse,
		TargetOptions:     targetOpts,
	})
	require.NoError(t, err)
	require.Len(t, res.Targets, len(allTargets))

	// Dart pubspec.yaml
	dartPubspec, err := os.ReadFile(filepath.Join(tmpBase, contracts.TargetDart, "pubspec.yaml"))
	require.NoError(t, err)
	assert.Contains(t, string(dartPubspec), "version: 1.5.0")
	assert.Contains(t, string(dartPubspec), "publish_to: https://pub.internal.acme.dev")
	assert.Contains(t, string(dartPubspec), "repository: https://github.com/acme/clients")
	assert.Contains(t, string(dartPubspec), "homepage: https://docs.acme.dev")

	// Python & aiohttp pyproject.toml + MANIFEST.in
	for _, pyTarget := range []string{contracts.TargetPython, contracts.TargetAiohttp} {
		dir := filepath.Join(tmpBase, pyTarget)
		pyproject, err := os.ReadFile(filepath.Join(dir, "pyproject.toml"))
		require.NoError(t, err)
		assert.Contains(t, string(pyproject), `version = "1.5.0"`)
		assert.Contains(t, string(pyproject), `readme = "README.md"`)
		assert.Contains(t, string(pyproject), `license = { text = "MIT" }`)
		assert.Contains(t, string(pyproject), `authors = [{ name = "Acme Dev" }]`)
		assert.Contains(t, string(pyproject), `Homepage = "https://docs.acme.dev"`)
		assert.Contains(t, string(pyproject), `Repository = "https://github.com/acme/clients"`)
		assert.Contains(t, string(pyproject), `"_wayfinder_docs/*"`)

		manifestIn, err := os.ReadFile(filepath.Join(dir, "MANIFEST.in"))
		require.NoError(t, err)
		assert.Contains(t, string(manifestIn), "include README.md")
		assert.Contains(t, string(manifestIn), "include index.html")
		assert.Contains(t, string(manifestIn), "recursive-include wayfinder-runtime *")
		assert.Contains(t, res.Targets[pyTarget].GeneratedFiles, filepath.Join(dir, "MANIFEST.in"))
	}

	// JVM targets build.gradle.kts (maven-publish + META-INF/wayfinder)
	for _, jvmTarget := range []string{contracts.TargetKotlin, contracts.TargetKtor, contracts.TargetJava, contracts.TargetSpring} {
		gradleBytes, err := os.ReadFile(filepath.Join(tmpBase, jvmTarget, "build.gradle.kts"))
		require.NoError(t, err)
		gradle := string(gradleBytes)
		assert.Contains(t, gradle, "`maven-publish`")
		assert.Contains(t, gradle, `version = "1.5.0"`)
		assert.Contains(t, gradle, `include("README.md", "index.html", "wayfinder-runtime/**")`)
		assert.Contains(t, gradle, `into("META-INF/wayfinder")`)
		assert.Contains(t, gradle, `https://maven.pkg.github.com/acme/wayfinder`)
		assert.Contains(t, gradle, `System.getenv("GITHUB_ACTOR")`)
		assert.Contains(t, gradle, `System.getenv("GITHUB_TOKEN")`)
		assert.Contains(t, gradle, `name.set("MIT")`)
	}

	// Go & Swift root manifests + README.md coexistence
	assert.FileExists(t, filepath.Join(tmpBase, contracts.TargetGo, "go.mod"))
	assert.FileExists(t, filepath.Join(tmpBase, contracts.TargetGo, "README.md"))
	assert.FileExists(t, filepath.Join(tmpBase, contracts.TargetSwift, "Package.swift"))
	assert.FileExists(t, filepath.Join(tmpBase, contracts.TargetSwift, "README.md"))
	assert.FileExists(t, filepath.Join(tmpBase, contracts.TargetAlamofire, "Package.swift"))
	assert.FileExists(t, filepath.Join(tmpBase, contracts.TargetAlamofire, "README.md"))
}
