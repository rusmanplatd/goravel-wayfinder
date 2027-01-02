package publisher

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
)

func TestNPMPublisherBuildAndPublishWithTokenEnv(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"@acme/client","version":"0.1.0"}`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Docs\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html/>"), 0o644))

	t.Setenv("TEST_NPM_TOKEN", "tok_secret_xyz")

	var capturedUserConfig string
	runner := &mockRunner{
		available: map[string]bool{"npm": true, "tsc": true},
		onRun: func(spec CmdSpec) (CmdOutput, error) {
			if spec.Name == "npm" {
				for i, arg := range spec.Args {
					if arg == "--userconfig" && i+1 < len(spec.Args) {
						raw, err := os.ReadFile(spec.Args[i+1])
						if err == nil {
							capturedUserConfig = string(raw)
						}
					}
				}
			}
			return CmdOutput{Stdout: "published"}, nil
		},
	}

	p := &NPMPublisher{}
	res, err := p.Publish(context.Background(), TargetPublishInput{
		Target:       contracts.TargetTypeScript,
		OutputPath:   dir,
		Version:      "1.2.3",
		StampVersion: true,
		DryRun:       true,
		Publish: contracts.PublishConfig{
			Registry: "https://npm.pkg.github.com",
			Tag:      "next",
			Access:   "restricted",
			TokenEnv: "TEST_NPM_TOKEN",
		},
	}, runner)
	require.NoError(t, err)
	assert.Equal(t, "@acme/client", res.PackageName)
	assert.Equal(t, "1.2.3", res.Version)
	assert.Equal(t, "https://npm.pkg.github.com", res.Registry)
	assert.True(t, res.DryRun)
	assert.Contains(t, res.Artifacts, "dist")
	assert.Contains(t, res.Artifacts, "README.md")
	assert.Contains(t, res.Artifacts, "index.html")

	require.Len(t, runner.calls, 2)
	assert.Equal(t, "tsc", runner.calls[0].Name)
	assert.Equal(t, "npm", runner.calls[1].Name)
	assert.Contains(t, runner.calls[1].Args, "--registry")
	assert.Contains(t, runner.calls[1].Args, "https://npm.pkg.github.com")
	assert.Contains(t, runner.calls[1].Args, "--tag")
	assert.Contains(t, runner.calls[1].Args, "next")
	assert.Contains(t, runner.calls[1].Args, "--access")
	assert.Contains(t, runner.calls[1].Args, "restricted")
	assert.Contains(t, runner.calls[1].Args, "--dry-run")
	assert.Contains(t, capturedUserConfig, "//npm.pkg.github.com/:_authToken=tok_secret_xyz")
}

func TestNPMPublisherMissingTokenEnvFailsBeforeRun(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"client","version":"0.1.0"}`), 0o644))

	runner := &mockRunner{available: map[string]bool{"npm": true, "tsc": true}}
	p := &NPMPublisher{}
	_, err := p.Publish(context.Background(), TargetPublishInput{
		Target:     contracts.TargetTypeScript,
		OutputPath: dir,
		Publish:    contracts.PublishConfig{TokenEnv: "MISSING_NPM_TOKEN_999"},
	}, runner)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "MISSING_NPM_TOKEN_999")
	assert.Empty(t, runner.calls)
}

func TestNPMPublisherDryRunSkipsMissingTokenEnv(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"@acme/client","version":"0.1.0"}`), 0o644))

	runner := &mockRunner{available: map[string]bool{"npm": true, "tsc": true}}
	p := &NPMPublisher{}
	res, err := p.Publish(context.Background(), TargetPublishInput{
		Target:     contracts.TargetTypeScript,
		OutputPath: dir,
		DryRun:     true,
		Publish:    contracts.PublishConfig{TokenEnv: "MISSING_NPM_TOKEN_999"},
	}, runner)
	require.NoError(t, err)
	assert.True(t, res.DryRun)
	require.Len(t, runner.calls, 2)
	assert.Equal(t, "tsc", runner.calls[0].Name)
	assert.Equal(t, "npm", runner.calls[1].Name)
	assert.NotContains(t, runner.calls[1].Args, "--userconfig")
}

func TestNPMPublisherTempDepsInstallCleanupAndSpecifierRewrite(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{
  "name": "@acme/client",
  "version": "0.1.0",
  "peerDependencies": { "zod": "^4.0.0" },
  "devDependencies": { "typescript": "^5.7.0" }
}`), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "schemas"), 0o755))

	runner := &mockRunner{
		available: map[string]bool{"npm": true, "npx": true},
		onRun: func(spec CmdSpec) (CmdOutput, error) {
			if spec.Name == "npm" && len(spec.Args) > 0 && spec.Args[0] == "install" {
				require.NoError(t, os.MkdirAll(filepath.Join(dir, "node_modules", "zod"), 0o755))
				require.NoError(t, os.WriteFile(filepath.Join(dir, "package-lock.json"), []byte(`{}`), 0o644))
			}
			if spec.Name == "npx" {
				// Simulate tsc emitting extensionless relative imports into dist/.
				require.NoError(t, os.MkdirAll(filepath.Join(dir, "dist", "actions"), 0o755))
				require.NoError(t, os.WriteFile(filepath.Join(dir, "dist", "actions", "index.js"), []byte("export const a = 1;\n"), 0o644))
				require.NoError(t, os.WriteFile(filepath.Join(dir, "dist", "actions", "index.d.ts"), []byte("export declare const a: number;\n"), 0o644))
				require.NoError(t, os.WriteFile(filepath.Join(dir, "dist", "http.js"), []byte("export const http = {};\n"), 0o644))
				require.NoError(t, os.WriteFile(filepath.Join(dir, "dist", "http.d.ts"), []byte("export declare const http: object;\n"), 0o644))
				require.NoError(t, os.WriteFile(filepath.Join(dir, "dist", "index.js"), []byte("export * as actions from './actions';\nexport { http } from './http';\n"), 0o644))
				require.NoError(t, os.WriteFile(filepath.Join(dir, "dist", "index.d.ts"), []byte("export * as actions from './actions';\nexport { http } from './http';\n"), 0o644))
			}
			return CmdOutput{Stdout: "ok"}, nil
		},
	}

	p := &NPMPublisher{}
	_, err := p.Publish(context.Background(), TargetPublishInput{
		Target:     contracts.TargetTypeScript,
		OutputPath: dir,
		DryRun:     true,
	}, runner)
	require.NoError(t, err)

	// Expect: npm install -> npx --no-install tsc -> npm publish --dry-run
	require.Len(t, runner.calls, 3)
	assert.Equal(t, "npm", runner.calls[0].Name)
	assert.Contains(t, runner.calls[0].Args, "install")
	assert.Contains(t, runner.calls[0].Args, "typescript@^5.7.0")
	assert.Contains(t, runner.calls[0].Args, "zod@^4.0.0")
	assert.Equal(t, "npx", runner.calls[1].Name)
	assert.Equal(t, "npm", runner.calls[2].Name)
	assert.Contains(t, runner.calls[2].Args, "publish")

	// Temp node_modules and package-lock.json must be cleaned up.
	assert.NoDirExists(t, filepath.Join(dir, "node_modules"))
	assert.NoFileExists(t, filepath.Join(dir, "package-lock.json"))

	// Relative specifiers in dist/index.js and dist/index.d.ts must be rewritten.
	jsBytes, err := os.ReadFile(filepath.Join(dir, "dist", "index.js"))
	require.NoError(t, err)
	assert.Contains(t, string(jsBytes), "from './actions/index.js'")
	assert.Contains(t, string(jsBytes), "from './http.js'")

	dtsBytes, err := os.ReadFile(filepath.Join(dir, "dist", "index.d.ts"))
	require.NoError(t, err)
	assert.Contains(t, string(dtsBytes), "from './actions/index.js'")
	assert.Contains(t, string(dtsBytes), "from './http.js'")
}
