package wayfinder

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	contractshttp "github.com/goravel/framework/contracts/http"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
	"github.com/rusmanplatd/goravel-wayfinder/internal/publisher"
)

type stubRunner struct {
	available map[string]bool
	calls     []publisher.CmdSpec
	runFn     func(spec publisher.CmdSpec) (publisher.CmdOutput, error)
}

func (s *stubRunner) LookPath(file string) (string, error) {
	if s.available[file] {
		return "/usr/bin/" + file, nil
	}
	return "", fmt.Errorf("not found: %s", file)
}

func (s *stubRunner) Run(_ context.Context, spec publisher.CmdSpec) (publisher.CmdOutput, error) {
	s.calls = append(s.calls, spec)
	if s.runFn != nil {
		return s.runFn(spec)
	}
	return publisher.CmdOutput{Stdout: "ok"}, nil
}

func TestWayfinderPublishGenerateAndStampFlows(t *testing.T) {
	router := &stubRouter{
		infos: []contractshttp.Info{
			{Method: "GET", Path: "/api/posts", Name: "posts.index", Handler: "github.com/acme/app/app/http/controllers.(*PostController).Index"},
		},
	}

	tsDir := filepath.Join(t.TempDir(), "ts")
	pyDir := filepath.Join(t.TempDir(), "python")
	withDocsFalse := false

	wf := NewWayfinder(nil, router)
	runner := &stubRunner{
		available: map[string]bool{
			"npm": true,
			"tsc": true,
			"uv":  true,
		},
	}
	wf.runner = runner

	// 1. Missing output dir without --generate fails clearly.
	_, err := wf.Publish(contracts.PublishOptions{
		Targets: []string{contracts.TargetTypeScript},
		TargetOptions: map[string]contracts.TargetGenerateOptions{
			contracts.TargetTypeScript: {Path: tsDir},
		},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "wayfinder:generate")

	// 2. Publish with GenerateFirst=true generates and dry-run publishes both ts and python.
	res, err := wf.Publish(contracts.PublishOptions{
		Targets:       []string{contracts.TargetTypeScript, contracts.TargetPython},
		Version:       "1.3.0",
		Registry:      "https://registry.internal.acme.dev",
		DryRun:        true,
		GenerateFirst: true,
		TargetOptions: map[string]contracts.TargetGenerateOptions{
			contracts.TargetTypeScript: {Path: tsDir, WithDocs: &withDocsFalse, PackageName: "@acme/ts"},
			contracts.TargetPython:     {Path: pyDir, WithDocs: &withDocsFalse, PackageName: "acme_py"},
		},
	})
	require.NoError(t, err)
	assert.True(t, res.DryRun)
	require.Len(t, res.Targets, 2)
	assert.Equal(t, "1.3.0", res.Targets[contracts.TargetTypeScript].Version)
	assert.Equal(t, "1.3.0", res.Targets[contracts.TargetPython].Version)
	assert.Equal(t, "https://registry.internal.acme.dev", res.Targets[contracts.TargetTypeScript].Registry)

	// 3. Publish without GenerateFirst stamps new version into existing manifests.
	runner.calls = nil
	res2, err := wf.Publish(contracts.PublishOptions{
		Targets: []string{contracts.TargetTypeScript},
		Version: "1.4.0",
		DryRun:  true,
		TargetOptions: map[string]contracts.TargetGenerateOptions{
			contracts.TargetTypeScript: {Path: tsDir},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, "1.4.0", res2.Targets[contracts.TargetTypeScript].Version)

	rawPkg, err := os.ReadFile(filepath.Join(tsDir, "package.json"))
	require.NoError(t, err)
	assert.Contains(t, string(rawPkg), `"version": "1.4.0"`)
}

func TestPublishConfigMapRegistriesParsingAndInheritance(t *testing.T) {
	var cfg contracts.PublishConfig
	applyPublishConfigMap(&cfg, map[string]any{
		"access": "public",
		"tag":    "latest",
		"registries": map[string]any{
			"npm": map[string]any{
				"registry":  "https://registry.npmjs.org",
				"token_env": "NPM_TOKEN",
			},
			"github": map[string]any{
				"registry":  "https://npm.pkg.github.com",
				"access":    "restricted",
				"token_env": "GITHUB_TOKEN",
			},
		},
	})

	require.Len(t, cfg.Registries, 2)

	// Default alphabetical resolution: github then npm, inheriting parent defaults.
	resolved, err := resolvePublishRegistries(cfg, contracts.PublishOptions{})
	require.NoError(t, err)
	require.Len(t, resolved, 2)
	assert.Equal(t, "github", resolved[0].Name)
	assert.Equal(t, "https://npm.pkg.github.com", resolved[0].Config.Registry)
	assert.Equal(t, "restricted", resolved[0].Config.Access)
	assert.Equal(t, "latest", resolved[0].Config.Tag)
	assert.Equal(t, "GITHUB_TOKEN", resolved[0].Config.TokenEnv)

	assert.Equal(t, "npm", resolved[1].Name)
	assert.Equal(t, "https://registry.npmjs.org", resolved[1].Config.Registry)
	assert.Equal(t, "public", resolved[1].Config.Access)
	assert.Equal(t, "latest", resolved[1].Config.Tag)
	assert.Equal(t, "NPM_TOKEN", resolved[1].Config.TokenEnv)

	// Explicit --registries order preserved.
	ordered, err := resolvePublishRegistries(cfg, contracts.PublishOptions{
		Registries: []string{"npm", "github"},
	})
	require.NoError(t, err)
	require.Len(t, ordered, 2)
	assert.Equal(t, "npm", ordered[0].Name)
	assert.Equal(t, "github", ordered[1].Name)

	// Unknown registry fails fast with available list.
	_, err = resolvePublishRegistries(cfg, contracts.PublishOptions{
		Registries: []string{"gitlab"},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown registry \"gitlab\"")
	assert.Contains(t, err.Error(), "github, npm")

	// Mutual exclusion between --registries and --registry.
	_, err = resolvePublishRegistries(cfg, contracts.PublishOptions{
		Registries: []string{"npm"},
		Registry:   "https://verdaccio.internal",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "cannot be used together")

	// Ad-hoc --registry override works without --registries.
	adHoc, err := resolvePublishRegistries(cfg, contracts.PublishOptions{
		Registry: "https://verdaccio.internal",
	})
	require.NoError(t, err)
	require.Len(t, adHoc, 1)
	assert.Equal(t, "", adHoc[0].Name)
	assert.Equal(t, "https://verdaccio.internal", adHoc[0].Config.Registry)
	assert.Equal(t, "public", adHoc[0].Config.Access)
}

func TestWayfinderPublishMultiRegistryBuildOncePreflightAndContinueOnError(t *testing.T) {
	tsDir := filepath.Join(t.TempDir(), "ts")
	require.NoError(t, os.MkdirAll(tsDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(tsDir, "package.json"), []byte(`{"name":"@acme/sdk","version":"1.0.0"}`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(tsDir, "tsconfig.json"), []byte(`{}`), 0o644))

	multiPub := contracts.PublishConfig{
		Access: "public",
		Registries: map[string]contracts.PublishConfig{
			"npm": {
				Registry: "https://registry.npmjs.org",
				TokenEnv: "TEST_MULTI_NPM_TOKEN",
			},
			"github": {
				Registry: "https://npm.pkg.github.com",
				TokenEnv: "TEST_MULTI_GH_TOKEN",
			},
		},
	}

	// 1. Pre-flight validation fails BEFORE building or publishing when second registry's token is unset.
	t.Setenv("TEST_MULTI_GH_TOKEN", "gh-token")
	t.Setenv("TEST_MULTI_NPM_TOKEN", "")
	wf := NewWayfinder(nil, &stubRouter{})
	runner := &stubRunner{available: map[string]bool{"npm": true, "tsc": true}}
	wf.runner = runner

	_, err := wf.Publish(contracts.PublishOptions{
		Targets: []string{contracts.TargetTypeScript},
		TargetOptions: map[string]contracts.TargetGenerateOptions{
			contracts.TargetTypeScript: {Path: tsDir, Publish: multiPub},
		},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "TEST_MULTI_NPM_TOKEN")
	assert.Empty(t, runner.calls, "pre-flight failure must not invoke tsc or npm publish")

	// 2. Happy path: builds ONCE (1 tsc call) and publishes to both registries in alphabetical order (github, npm).
	t.Setenv("TEST_MULTI_NPM_TOKEN", "npm-token")
	runner.calls = nil
	res, err := wf.Publish(contracts.PublishOptions{
		Targets: []string{contracts.TargetTypeScript},
		Version: "2.0.0",
		TargetOptions: map[string]contracts.TargetGenerateOptions{
			contracts.TargetTypeScript: {Path: tsDir, Publish: multiPub},
		},
	})
	require.NoError(t, err)
	tr := res.Targets[contracts.TargetTypeScript]
	require.NotNil(t, tr)
	require.Len(t, tr.Registries, 2)
	assert.Equal(t, "github", tr.Registries[0].Name)
	assert.Equal(t, "https://npm.pkg.github.com", tr.Registries[0].Registry)
	assert.Empty(t, tr.Registries[0].Error)
	assert.Equal(t, "npm", tr.Registries[1].Name)
	assert.Equal(t, "https://registry.npmjs.org", tr.Registries[1].Registry)
	assert.Empty(t, tr.Registries[1].Error)

	tscCalls := 0
	npmPubCalls := 0
	for _, c := range runner.calls {
		if c.Name == "tsc" {
			tscCalls++
		}
		if c.Name == "npm" && len(c.Args) > 0 && c.Args[0] == "publish" {
			npmPubCalls++
		}
	}
	assert.Equal(t, 1, tscCalls, "should build TypeScript exactly once across multiple registries")
	assert.Equal(t, 2, npmPubCalls, "should invoke npm publish once per registry")

	// 3. Continue-on-error: first registry fails remote upload, second still publishes and aggregated error is returned.
	runner.calls = nil
	runner.runFn = func(spec publisher.CmdSpec) (publisher.CmdOutput, error) {
		if spec.Name == "npm" && strings.Contains(strings.Join(spec.Args, " "), "npm.pkg.github.com") {
			return publisher.CmdOutput{Stderr: "503 service unavailable"}, fmt.Errorf("exit status 1")
		}
		return publisher.CmdOutput{Stdout: "ok"}, nil
	}
	resPartial, err := wf.Publish(contracts.PublishOptions{
		Targets:    []string{contracts.TargetTypeScript},
		Registries: []string{"github", "npm"},
		SkipBuild:  true,
		TargetOptions: map[string]contracts.TargetGenerateOptions{
			contracts.TargetTypeScript: {Path: tsDir, Publish: multiPub},
		},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "[ts:github]")
	require.NotNil(t, resPartial)
	trPartial := resPartial.Targets[contracts.TargetTypeScript]
	require.NotNil(t, trPartial)
	require.Len(t, trPartial.Registries, 2)
	assert.Equal(t, "github", trPartial.Registries[0].Name)
	assert.NotEmpty(t, trPartial.Registries[0].Error)
	assert.Equal(t, "npm", trPartial.Registries[1].Name)
	assert.Empty(t, trPartial.Registries[1].Error)
}

func TestMultiRegistryManifestGeneration(t *testing.T) {
	router := &stubRouter{
		infos: []contractshttp.Info{
			{Method: "GET", Path: "/api/posts", Name: "posts.index", Handler: "github.com/acme/app/app/http/controllers.(*PostController).Index"},
		},
	}

	tmp := t.TempDir()
	tsDir := filepath.Join(tmp, "ts")
	dartDir := filepath.Join(tmp, "dart")
	kotlinDir := filepath.Join(tmp, "kotlin")
	withDocsFalse := false

	wf := NewWayfinder(nil, router)
	_, err := wf.Generate(contracts.GenerateOptions{
		Targets: []string{contracts.TargetTypeScript, contracts.TargetDart, contracts.TargetKotlin},
		TargetOptions: map[string]contracts.TargetGenerateOptions{
			contracts.TargetTypeScript: {
				Path:        tsDir,
				WithDocs:    &withDocsFalse,
				PackageName: "@acme/sdk",
				Publish: contracts.PublishConfig{
					Registry: "https://registry.npmjs.org",
					Access:   "public",
					Tag:      "latest",
					Registries: map[string]contracts.PublishConfig{
						"npm":    {Registry: "https://registry.npmjs.org", TokenEnv: "NPM_TOKEN"},
						"github": {Registry: "https://npm.pkg.github.com", TokenEnv: "GITHUB_TOKEN"},
					},
				},
			},
			contracts.TargetDart: {
				Path:        dartDir,
				WithDocs:    &withDocsFalse,
				PackageName: "acme_sdk",
				Publish: contracts.PublishConfig{
					Registry: "https://pub.dev",
					Registries: map[string]contracts.PublishConfig{
						"pub":      {Registry: "https://pub.dev"},
						"internal": {Registry: "https://pub.internal.acme.dev", TokenEnv: "PUB_TOKEN"},
					},
				},
			},
			contracts.TargetKotlin: {
				Path:        kotlinDir,
				WithDocs:    &withDocsFalse,
				PackageName: "acme-kotlin-sdk",
				Publish: contracts.PublishConfig{
					Registries: map[string]contracts.PublishConfig{
						"github":  {Registry: "https://maven.pkg.github.com/acme/sdk", UsernameEnv: "GH_USER", PasswordEnv: "GH_TOKEN"},
						"central": {Registry: "https://s01.oss.sonatype.org/service/local/staging/deploy/maven2/", UsernameEnv: "OSSRH_USER", PasswordEnv: "OSSRH_PASS"},
					},
				},
			},
		},
	})
	require.NoError(t, err)

	pkgJSON, err := os.ReadFile(filepath.Join(tsDir, "package.json"))
	require.NoError(t, err)
	assert.NotContains(t, string(pkgJSON), `"registry"`, "multi-registry package.json must omit publishConfig.registry")
	assert.Contains(t, string(pkgJSON), `"access": "public"`)
	assert.Contains(t, string(pkgJSON), `"tag": "latest"`)

	pubspec, err := os.ReadFile(filepath.Join(dartDir, "pubspec.yaml"))
	require.NoError(t, err)
	assert.NotContains(t, string(pubspec), "publish_to:", "multi-registry pubspec.yaml must omit publish_to")

	gradle, err := os.ReadFile(filepath.Join(kotlinDir, "build.gradle.kts"))
	require.NoError(t, err)
	assert.Contains(t, string(gradle), `System.getenv("WAYFINDER_MAVEN_USERNAME")`)
	assert.Contains(t, string(gradle), `System.getenv("WAYFINDER_MAVEN_PASSWORD")`)
}
