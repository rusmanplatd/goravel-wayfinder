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

func TestPyPIPublisherWithUVAndDocsStaging(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "pyproject.toml"), []byte("[project]\nname = \"wayfinder-client\"\nversion = \"0.1.0\"\n"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "src", "wayfinder_client"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Py\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html/>"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "wayfinder-runtime"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "wayfinder-runtime", "python-bridge.js"), []byte("// py"), 0o644))

	t.Setenv("TEST_PYPI_TOKEN", "pypi-secret")

	stagedSeenDuringBuild := false
	runner := &mockRunner{
		available: map[string]bool{"uv": true},
		onRun: func(spec CmdSpec) (CmdOutput, error) {
			if spec.Name == "uv" && len(spec.Args) > 0 && spec.Args[0] == "build" {
				if _, err := os.Stat(filepath.Join(dir, "src", "wayfinder_client", "_wayfinder_docs", "index.html")); err == nil {
					stagedSeenDuringBuild = true
				}
				_ = os.MkdirAll(filepath.Join(dir, "dist"), 0o755)
				_ = os.WriteFile(filepath.Join(dir, "dist", "wayfinder_client-1.0.0.whl"), []byte("whl"), 0o644)
			}
			return CmdOutput{Stdout: "ok"}, nil
		},
	}

	p := &PyPIPublisher{}
	res, err := p.Publish(context.Background(), TargetPublishInput{
		Target:       contracts.TargetPython,
		OutputPath:   dir,
		Version:      "1.0.0",
		StampVersion: true,
		Publish: contracts.PublishConfig{
			Registry: "https://pypi.internal.acme.dev/simple/",
			TokenEnv: "TEST_PYPI_TOKEN",
		},
	}, runner)
	require.NoError(t, err)
	assert.True(t, stagedSeenDuringBuild, "explorer docs should be staged inside package during build")
	assert.NoDirExists(t, filepath.Join(dir, "src", "wayfinder_client", "_wayfinder_docs"), "staged docs should be cleaned up after build")
	assert.Equal(t, "wayfinder-client", res.PackageName)
	assert.Equal(t, "1.0.0", res.Version)

	require.Len(t, runner.calls, 2)
	assert.Equal(t, "uv", runner.calls[0].Name)
	assert.Equal(t, []string{"build"}, runner.calls[0].Args)
	assert.Equal(t, "uv", runner.calls[1].Name)
	assert.Contains(t, runner.calls[1].Args, "--publish-url")
	assert.Contains(t, runner.calls[1].Env, "UV_PUBLISH_TOKEN=pypi-secret")
}

func TestPyPIPublisherFallbackToBuildAndTwine(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "pyproject.toml"), []byte("[project]\nname = \"aiohttp-client\"\nversion = \"0.2.0\"\n"), 0o644))
	t.Setenv("TEST_TWINE_TOKEN", "twine-tok")

	runner := &mockRunner{
		available: map[string]bool{"python3": true, "twine": true},
		onRun: func(spec CmdSpec) (CmdOutput, error) {
			if spec.Name == "python3" {
				_ = os.MkdirAll(filepath.Join(dir, "dist"), 0o755)
				_ = os.WriteFile(filepath.Join(dir, "dist", "aiohttp_client-0.2.0.tar.gz"), []byte("tar"), 0o644)
			}
			return CmdOutput{Stdout: "ok"}, nil
		},
	}

	p := &PyPIPublisher{}
	res, err := p.Publish(context.Background(), TargetPublishInput{
		Target:     contracts.TargetAiohttp,
		OutputPath: dir,
		Publish:    contracts.PublishConfig{TokenEnv: "TEST_TWINE_TOKEN"},
	}, runner)
	require.NoError(t, err)
	assert.Equal(t, "aiohttp-client", res.PackageName)

	require.Len(t, runner.calls, 2)
	assert.Equal(t, "python3", runner.calls[0].Name)
	assert.Equal(t, []string{"-m", "build"}, runner.calls[0].Args)
	assert.Equal(t, "twine", runner.calls[1].Name)
	assert.Contains(t, runner.calls[1].Env, "TWINE_USERNAME=__token__")
	assert.Contains(t, runner.calls[1].Env, "TWINE_PASSWORD=twine-tok")
}
