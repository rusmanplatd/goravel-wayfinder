package ir

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeIRTestFile(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

func TestResolveModuleDirAndExpandPattern(t *testing.T) {
	extModDir := t.TempDir()
	writeIRTestFile(t, filepath.Join(extModDir, "models", "invoice.go"), "package models\ntype Invoice struct{}\n")
	writeIRTestFile(t, filepath.Join(extModDir, "http", "requests", "create.go"), "package requests\ntype CreateInvoice struct{}\n")
	writeIRTestFile(t, filepath.Join(extModDir, "testdata", "ignored.go"), "package testdata\ntype Ignored struct{}\n")

	modules := map[string]string{
		"github.com/acme/billing":    extModDir,
		"github.com/acme/billing/v2": filepath.Join(extModDir, "v2"),
	}

	// Longest-prefix match
	mp, md, sub, ok := resolveModuleDir("github.com/acme/billing/v2/models", modules)
	assert.True(t, ok)
	assert.Equal(t, "github.com/acme/billing/v2", mp)
	assert.Equal(t, filepath.Join(extModDir, "v2"), md)
	assert.Equal(t, "models", sub)

	// Exact module package path
	exact := expandModulePattern("github.com/acme/billing/models", modules)
	require.Len(t, exact, 1)
	assert.Equal(t, "github.com/acme/billing/models", exact[0].importPath)
	assert.Equal(t, filepath.Join(extModDir, "models"), exact[0].absDir)

	// Glob pattern
	globbed := expandModulePattern("github.com/acme/billing/http/*", modules)
	require.Len(t, globbed, 1)
	assert.Equal(t, "github.com/acme/billing/http/requests", globbed[0].importPath)

	// Recursive "/..." skips testdata
	rec := expandModulePattern("github.com/acme/billing/...", modules)
	var paths []string
	for _, d := range rec {
		paths = append(paths, d.importPath)
	}
	assert.Contains(t, paths, "github.com/acme/billing/models")
	assert.Contains(t, paths, "github.com/acme/billing/http/requests")
	assert.NotContains(t, paths, "github.com/acme/billing/testdata")
}
