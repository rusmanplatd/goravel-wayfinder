package publisher

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
)

func TestGitPublisherEndToEndWithLocalBareRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	bareRepo := t.TempDir()
	initCmd := exec.Command("git", "init", "--bare", bareRepo)
	require.NoError(t, initCmd.Run())

	outDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outDir, "go.mod"), []byte("module github.com/acme/client\n\ngo 1.22\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(outDir, "README.md"), []byte("# Go Client\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(outDir, "index.html"), []byte("<html/>"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(outDir, "wayfinder-runtime"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(outDir, "wayfinder-runtime", "yaegi.wasm.js"), []byte("// wasm"), 0o644))

	// Provide local git author env so commit succeeds in CI/clean environments.
	t.Setenv("GIT_AUTHOR_NAME", "Wayfinder Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@wayfinder.dev")
	t.Setenv("GIT_COMMITTER_NAME", "Wayfinder Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@wayfinder.dev")

	p := &GitPublisher{}

	// 1. Dry-run does not mutate bare repo.
	dryRes, err := p.Publish(context.Background(), TargetPublishInput{
		Target:      contracts.TargetGo,
		OutputPath:  outDir,
		PackageName: "github.com/acme/client",
		Version:     "1.2.3",
		DryRun:      true,
		Publish: contracts.PublishConfig{
			Repository: bareRepo,
			Branch:     "main",
		},
	}, OSRunner{})
	require.NoError(t, err)
	assert.True(t, dryRes.DryRun)
	assert.Equal(t, "v1.2.3", dryRes.Version)
	assert.Contains(t, dryRes.Artifacts, "index.html")
	assert.Contains(t, dryRes.Artifacts, "wayfinder-runtime/yaegi.wasm.js")

	// 2. Real publish syncs files, commits, tags v1.2.3, and pushes.
	res, err := p.Publish(context.Background(), TargetPublishInput{
		Target:      contracts.TargetGo,
		OutputPath:  outDir,
		PackageName: "github.com/acme/client",
		Version:     "1.2.3",
		Publish: contracts.PublishConfig{
			Repository: bareRepo,
			Branch:     "main",
		},
	}, OSRunner{})
	require.NoError(t, err)
	assert.Equal(t, "v1.2.3", res.Version)

	// Verify tag and files exist in bare repo.
	tagsOut, err := exec.Command("git", "--git-dir", bareRepo, "tag", "-l").CombinedOutput()
	require.NoError(t, err, string(tagsOut))
	assert.Contains(t, string(tagsOut), "v1.2.3")

	treeOut, err := exec.Command("git", "--git-dir", bareRepo, "ls-tree", "-r", "--name-only", "v1.2.3").CombinedOutput()
	require.NoError(t, err, string(treeOut))
	tree := string(treeOut)
	assert.Contains(t, tree, "go.mod")
	assert.Contains(t, tree, "README.md")
	assert.Contains(t, tree, "index.html")
	assert.Contains(t, tree, "wayfinder-runtime/yaegi.wasm.js")
}

func TestGitPublisherSwiftPackageRegistryMode(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Package.swift"), []byte("// swift-tools-version: 5.9\n"), 0o644))

	runner := &mockRunner{available: map[string]bool{"swift": true}}
	p := &GitPublisher{}

	res, err := p.Publish(context.Background(), TargetPublishInput{
		Target:      contracts.TargetSwift,
		OutputPath:  dir,
		PackageName: "WayfinderClient",
		Version:     "1.0.0",
		Publish: contracts.PublishConfig{
			Registry: "https://swift.internal.acme.dev",
			Scope:    "acme",
		},
	}, runner)
	require.NoError(t, err)
	assert.Equal(t, "acme.WayfinderClient", res.PackageName)
	require.Len(t, runner.calls, 1)
	assert.Equal(t, "swift", runner.calls[0].Name)
	assert.Equal(t, []string{"package-registry", "publish", "acme.WayfinderClient", "1.0.0", "--url", "https://swift.internal.acme.dev"}, runner.calls[0].Args)
}
