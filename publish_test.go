package wayfinder

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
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
}

func (s *stubRunner) LookPath(file string) (string, error) {
	if s.available[file] {
		return "/usr/bin/" + file, nil
	}
	return "", fmt.Errorf("not found: %s", file)
}

func (s *stubRunner) Run(_ context.Context, spec publisher.CmdSpec) (publisher.CmdOutput, error) {
	s.calls = append(s.calls, spec)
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
