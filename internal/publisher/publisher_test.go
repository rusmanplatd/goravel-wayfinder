package publisher

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
)

type mockRunner struct {
	available map[string]bool
	calls     []CmdSpec
	onRun     func(spec CmdSpec) (CmdOutput, error)
}

func (m *mockRunner) LookPath(file string) (string, error) {
	if m.available != nil && m.available[file] {
		return "/usr/bin/" + file, nil
	}
	return "", fmt.Errorf("not found: %s", file)
}

func (m *mockRunner) Run(_ context.Context, spec CmdSpec) (CmdOutput, error) {
	m.calls = append(m.calls, spec)
	if m.onRun != nil {
		return m.onRun(spec)
	}
	return CmdOutput{Stdout: "ok"}, nil
}

func TestForTargetDispatch(t *testing.T) {
	cases := map[string]string{
		contracts.TargetTypeScript: "npm",
		contracts.TargetPython:     "pypi",
		contracts.TargetAiohttp:    "pypi",
		contracts.TargetDart:       "pub",
		contracts.TargetKotlin:     "maven",
		contracts.TargetKtor:       "maven",
		contracts.TargetJava:       "maven",
		contracts.TargetSpring:     "maven",
		contracts.TargetGo:         "git",
		contracts.TargetSwift:      "git",
		contracts.TargetAlamofire:  "git",
	}
	for tgt, want := range cases {
		p, err := ForTarget(tgt)
		require.NoError(t, err, "target %s", tgt)
		assert.Equal(t, want, p.Name(), "target %s", tgt)
	}

	_, err := ForTarget("unknown")
	require.Error(t, err)
}

func TestResolveEnvVar(t *testing.T) {
	val, err := ResolveEnvVar("")
	require.NoError(t, err)
	assert.Empty(t, val)

	_, err = ResolveEnvVar("WAYFINDER_TEST_MISSING_ENV_XYZ")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "WAYFINDER_TEST_MISSING_ENV_XYZ")

	t.Setenv("WAYFINDER_TEST_TOKEN", "secret-123")
	val, err = ResolveEnvVar("WAYFINDER_TEST_TOKEN")
	require.NoError(t, err)
	assert.Equal(t, "secret-123", val)
}

func TestStampManifestVersion(t *testing.T) {
	dir := t.TempDir()

	// package.json
	require.NoError(t, os.WriteFile(filepath.Join(dir, "package.json"), []byte("{\n  \"name\": \"client\",\n  \"version\": \"0.1.0\"\n}\n"), 0o644))
	require.NoError(t, StampManifestVersion(contracts.TargetTypeScript, dir, "1.4.0"))
	raw, _ := os.ReadFile(filepath.Join(dir, "package.json"))
	assert.Contains(t, string(raw), `"version": "1.4.0"`)

	// pubspec.yaml
	require.NoError(t, os.WriteFile(filepath.Join(dir, "pubspec.yaml"), []byte("name: client\nversion: 0.1.0\n"), 0o644))
	require.NoError(t, StampManifestVersion(contracts.TargetDart, dir, "2.0.0"))
	raw, _ = os.ReadFile(filepath.Join(dir, "pubspec.yaml"))
	assert.Contains(t, string(raw), "version: 2.0.0")

	// pyproject.toml
	require.NoError(t, os.WriteFile(filepath.Join(dir, "pyproject.toml"), []byte("[project]\nname = \"client\"\nversion = \"0.1.0\"\n"), 0o644))
	require.NoError(t, StampManifestVersion(contracts.TargetPython, dir, "3.1.0"))
	raw, _ = os.ReadFile(filepath.Join(dir, "pyproject.toml"))
	assert.Contains(t, string(raw), `version = "3.1.0"`)

	// build.gradle.kts
	require.NoError(t, os.WriteFile(filepath.Join(dir, "build.gradle.kts"), []byte("group = \"com.acme\"\nversion = \"0.1.0\"\n"), 0o644))
	require.NoError(t, StampManifestVersion(contracts.TargetKotlin, dir, "4.2.0"))
	raw, _ = os.ReadFile(filepath.Join(dir, "build.gradle.kts"))
	assert.Contains(t, string(raw), `version = "4.2.0"`)
}

func TestCollectDocsAssets(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Hi\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html/>"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "wayfinder-runtime"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "wayfinder-runtime", "ts-offline.js"), []byte("// js"), 0o644))

	assets := CollectDocsAssets(dir)
	assert.Equal(t, []string{"README.md", "index.html", "wayfinder-runtime/ts-offline.js"}, assets)
}
