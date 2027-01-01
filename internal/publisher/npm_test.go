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
