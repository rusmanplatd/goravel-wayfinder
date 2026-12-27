package typescript

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	contractshttp "github.com/goravel/framework/contracts/http"
	"github.com/rusmanplatd/goravel-wayfinder/contracts"
	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"

	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

func TestWayfinderGenerateWithDocsExplorer(t *testing.T) {
	outDir := t.TempDir()

	routes := ir.NormalizeRoutes([]contractshttp.Info{
		{Method: "GET|HEAD", Path: "/posts", Name: "posts.index", Handler: "goravel/app/http/controllers.(*PostController).Index-fm"},
		{Method: "GET|HEAD", Path: "/posts/{id}", Name: "posts.show", Handler: "goravel/app/http/controllers.(*PostController).Show-fm"},
		{Method: "POST", Path: "/posts", Name: "posts.store", Handler: "goravel/app/http/controllers.(*PostController).Store-fm"},
	}, "goravel", nil, nil)
	res, err := New().Generate(&target.SharedContext{
		ModulePrefix: "goravel",
		Routes:       routes,
	}, target.TargetOptions{
		Target:   contracts.TargetTypeScript,
		Path:     outDir,
		WithForm: true,
		WithHttp: true,
		WithDocs: true,
	})
	require.NoError(t, err)
	require.NotNil(t, res)

	expectedDocsPath := filepath.Join(outDir, "wayfinder", "explorer.html")
	assert.Equal(t, expectedDocsPath, res.DocsPath)
	assert.FileExists(t, expectedDocsPath)
	assert.Contains(t, res.GeneratedFiles, expectedDocsPath)

	raw, err := os.ReadFile(expectedDocsPath)
	require.NoError(t, err)
	html := string(raw)

	assert.Contains(t, html, "<!DOCTYPE html>")
	assert.Contains(t, html, "Goravel Wayfinder — Generated File Explorer")
	assert.Contains(t, html, "monaco-editor")
	assert.Contains(t, html, `id="monacoContainer"`)
	assert.NotContains(t, html, "__WAYFINDER_DATA__")

	// Extract and parse the embedded JSON payload.
	const startMarker = `<script id="wayfinder-data" type="application/json">`
	startIdx := strings.Index(html, startMarker)
	require.NotEqual(t, -1, startIdx, "embedded JSON script tag must exist")
	rest := html[startIdx+len(startMarker):]
	endIdx := strings.Index(rest, "</script>")
	require.NotEqual(t, -1, endIdx, "closing script tag must exist")

	jsonStr := strings.ReplaceAll(rest[:endIdx], `<\/`, "</")
	var payload explorerData
	require.NoError(t, json.Unmarshal([]byte(jsonStr), &payload))

	assert.Equal(t, "goravel", payload.Meta.ModulePrefix)
	assert.True(t, payload.Meta.WithForm)
	assert.True(t, payload.Meta.WithHttp)
	assert.Equal(t, res.ActionsCount, payload.Meta.Counts.Actions)
	assert.Equal(t, res.RoutesCount, payload.Meta.Counts.Routes)
	assert.NotEmpty(t, payload.Files)
	assert.NotEmpty(t, payload.Routes)

	// Verify explorer.html does not embed itself.
	filesByPath := make(map[string]explorerFile, len(payload.Files))
	for _, f := range payload.Files {
		assert.NotEqual(t, "wayfinder/explorer.html", f.Path)
		filesByPath[f.Path] = f
	}

	// Verify expected categories & exports are captured.
	postCtrl, ok := filesByPath["actions/app/http/controllers/PostController.ts"]
	require.True(t, ok, "PostController.ts should be in explorer files")
	assert.Equal(t, "actions", postCtrl.Category)
	assert.Greater(t, postCtrl.Lines, 0)
	assert.Greater(t, postCtrl.Size, 0)
	assert.NotEmpty(t, postCtrl.Exports)

	runtimeFile, ok := filesByPath["wayfinder/index.ts"]
	require.True(t, ok, "wayfinder/index.ts should be in explorer files")
	assert.Equal(t, "runtime", runtimeFile.Category)

	postsRoute, ok := filesByPath["routes/posts/index.ts"]
	require.True(t, ok, "routes/posts/index.ts should be in explorer files")
	assert.Equal(t, "routes", postsRoute.Category)

	// Verify route jump links resolve to generated files.
	foundShow := false
	for _, r := range payload.Routes {
		if r.Name == "posts.show" {
			foundShow = true
			assert.Equal(t, "/posts/{id}", r.URL)
			assert.Equal(t, "actions/app/http/controllers/PostController.ts", r.ActionFile)
			assert.Equal(t, "routes/posts/index.ts", r.RouteFile)
			assert.Contains(t, r.Methods, "GET")
		}
	}
	assert.True(t, foundShow, "expected posts.show in explorer routes")
}

func TestWayfinderGenerateWithoutDocsSkipsExplorer(t *testing.T) {
	outDir := t.TempDir()
	res, err := New().Generate(&target.SharedContext{
		ModulePrefix: "goravel",
	}, target.TargetOptions{
		Target: contracts.TargetTypeScript,
		Path:   outDir,
	})
	require.NoError(t, err)
	assert.Empty(t, res.DocsPath)
	assert.NoFileExists(t, filepath.Join(outDir, "wayfinder", "explorer.html"))
}

func TestExtractTSExports(t *testing.T) {
	src := `// generated
export const show = () => {}
export function buildUrl() {}
export interface Post { id: number }
export type PostID = number
export enum Status { Draft = 'draft' }
export class HttpError extends Error {}
const internal = 1
`
	exports := extractTSExports(src)
	require.Len(t, exports, 6)
	assert.Equal(t, explorerSymbol{Kind: "const", Name: "show", Line: 2}, exports[0])
	assert.Equal(t, explorerSymbol{Kind: "function", Name: "buildUrl", Line: 3}, exports[1])
	assert.Equal(t, explorerSymbol{Kind: "interface", Name: "Post", Line: 4}, exports[2])
	assert.Equal(t, explorerSymbol{Kind: "type", Name: "PostID", Line: 5}, exports[3])
	assert.Equal(t, explorerSymbol{Kind: "enum", Name: "Status", Line: 6}, exports[4])
	assert.Equal(t, explorerSymbol{Kind: "class", Name: "HttpError", Line: 7}, exports[5])
}

func TestExplorerEscapesClosingScriptTag(t *testing.T) {
	outDir := t.TempDir()
	wfDir := filepath.Join(outDir, "wayfinder")
	sampleFile := filepath.Join(wfDir, "index.ts")
	require.NoError(t, target.WriteFileWithDirs(sampleFile, "export const html = '</script><!-- test -->'\n"))

	docsPath, err := generateExplorerDocs(explorerInput{
		OutputPath:     outDir,
		WayfinderDir:   wfDir,
		GeneratedFiles: []string{sampleFile},
	})
	require.NoError(t, err)

	raw, err := os.ReadFile(docsPath)
	require.NoError(t, err)
	html := string(raw)

	// Only three </script> tags should exist in the file (theme script, JSON data block, main JS block).
	// None should come from the embedded file content because Go's json.Marshal escapes '<' as '\u003c'.
	assert.Equal(t, 3, strings.Count(html, "</script>"))
	assert.Contains(t, html, `\u003c/script\u003e`)
}
