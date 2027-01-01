package explorer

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

func TestProfileForTargetCoversAllTargets(t *testing.T) {
	cases := []struct {
		target string
		lang   string
		ext    string
	}{
		{contracts.TargetTypeScript, "typescript", "ts"},
		{contracts.TargetDart, "dart", "dart"},
		{contracts.TargetGo, "go", "go"},
		{contracts.TargetKotlin, "kotlin", "kt"},
		{contracts.TargetKtor, "kotlin", "kt"},
		{contracts.TargetSwift, "swift", "swift"},
		{contracts.TargetAlamofire, "swift", "swift"},
		{contracts.TargetJava, "java", "java"},
		{contracts.TargetSpring, "java", "java"},
		{contracts.TargetPython, "python", "py"},
		{contracts.TargetAiohttp, "python", "py"},
	}

	for _, tc := range cases {
		p := ProfileForTarget(tc.target)
		assert.Equal(t, tc.target, p.Target)
		assert.Equal(t, tc.lang, p.DefaultLanguage)
		assert.Equal(t, tc.ext, p.DefaultExtension)
		assert.NotEmpty(t, p.Label)
		assert.NotEmpty(t, p.StarterContent)
	}
}

func TestClassifyGeneratedFileAcrossTargets(t *testing.T) {
	assert.Equal(t, "actions", classifyGeneratedFile("actions/app/http/controllers/PostController.ts"))
	assert.Equal(t, "actions", classifyGeneratedFile("lib/actions/post_controller.dart"))
	assert.Equal(t, "actions", classifyGeneratedFile("src/main/kotlin/com/example/actions/PostControllerApi.kt"))
	assert.Equal(t, "routes", classifyGeneratedFile("routes/posts/index.ts"))
	assert.Equal(t, "routes", classifyGeneratedFile("Sources/WayfinderClient/Routes/PostsRoutes.swift"))
	assert.Equal(t, "types", classifyGeneratedFile("types/models/post.ts"))
	assert.Equal(t, "types", classifyGeneratedFile("lib/models/post.dart"))
	assert.Equal(t, "schemas", classifyGeneratedFile("schemas/models/post.ts"))
	assert.Equal(t, "runtime", classifyGeneratedFile("wayfinder/index.ts"))
	assert.Equal(t, "runtime", classifyGeneratedFile("pubspec.yaml"))
	assert.Equal(t, "runtime", classifyGeneratedFile("go.mod"))
	assert.Equal(t, "runtime", classifyGeneratedFile("Package.swift"))
	assert.Equal(t, "runtime", classifyGeneratedFile("build.gradle.kts"))
	assert.Equal(t, "runtime", classifyGeneratedFile("pyproject.toml"))
	assert.Equal(t, "runtime", classifyGeneratedFile("src/wayfinder_client/py.typed"))
	assert.Equal(t, "other", classifyGeneratedFile("README.md"))
}

func TestExtractSymbolsMultiLanguage(t *testing.T) {
	t.Run("typescript", func(t *testing.T) {
		src := `export const show = () => {}
export function buildUrl() {}
export interface Post { id: number }
export type PostID = number
export enum Status { Draft = 'draft' }
export class HttpError extends Error {}
const internal = 1
`
		syms := extractSymbols("actions/PostController.ts", src)
		require.Len(t, syms, 6)
		assert.Equal(t, Symbol{Kind: "const", Name: "show", Line: 1}, syms[0])
		assert.Equal(t, Symbol{Kind: "function", Name: "buildUrl", Line: 2}, syms[1])
		assert.Equal(t, Symbol{Kind: "interface", Name: "Post", Line: 3}, syms[2])
		assert.Equal(t, Symbol{Kind: "type", Name: "PostID", Line: 4}, syms[3])
		assert.Equal(t, Symbol{Kind: "enum", Name: "Status", Line: 5}, syms[4])
		assert.Equal(t, Symbol{Kind: "class", Name: "HttpError", Line: 6}, syms[5])
	})

	t.Run("go", func(t *testing.T) {
		src := `package actions
type Post struct { ID int }
type Client interface { Do() error }
func ShowPost(id int) error { return nil }
const DefaultTimeout = 30
func helper() {}
`
		syms := extractSymbols("actions/post.go", src)
		require.Len(t, syms, 4)
		assert.Equal(t, Symbol{Kind: "class", Name: "Post", Line: 2}, syms[0])
		assert.Equal(t, Symbol{Kind: "interface", Name: "Client", Line: 3}, syms[1])
		assert.Equal(t, Symbol{Kind: "function", Name: "ShowPost", Line: 4}, syms[2])
		assert.Equal(t, Symbol{Kind: "const", Name: "DefaultTimeout", Line: 5}, syms[3])
	})

	t.Run("dart", func(t *testing.T) {
		src := `class Post { final int id; }
enum Status { draft }
typedef PostMap = Map<String, dynamic>;
const apiVersion = 'v1';
`
		syms := extractSymbols("lib/types/post.dart", src)
		require.Len(t, syms, 4)
		assert.Equal(t, Symbol{Kind: "class", Name: "Post", Line: 1}, syms[0])
		assert.Equal(t, Symbol{Kind: "enum", Name: "Status", Line: 2}, syms[1])
		assert.Equal(t, Symbol{Kind: "type", Name: "PostMap", Line: 3}, syms[2])
		assert.Equal(t, Symbol{Kind: "const", Name: "apiVersion", Line: 4}, syms[3])
	})

	t.Run("python", func(t *testing.T) {
		src := `class OrderStatus(str, Enum):
    PENDING = "pending"

class Post(BaseModel):
    id: int

def show_url(id: int) -> str:
    return f"/posts/{id}"

async def show(id: int) -> Post:
    pass

def _internal_helper():
    pass
`
		syms := extractSymbols("src/wayfinder_client/actions/post_controller.py", src)
		require.Len(t, syms, 4)
		assert.Equal(t, Symbol{Kind: "enum", Name: "OrderStatus", Line: 1}, syms[0])
		assert.Equal(t, Symbol{Kind: "class", Name: "Post", Line: 4}, syms[1])
		assert.Equal(t, Symbol{Kind: "function", Name: "show_url", Line: 7}, syms[2])
		assert.Equal(t, Symbol{Kind: "function", Name: "show", Line: 10}, syms[3])
	})

	t.Run("kotlin", func(t *testing.T) {
		src := `data class Post(val id: Long)
interface PostApi {}
enum class Status { DRAFT }
object WayfinderRuntime {}
`
		syms := extractSymbols("src/main/kotlin/Post.kt", src)
		require.Len(t, syms, 4)
		assert.Equal(t, Symbol{Kind: "class", Name: "Post", Line: 1}, syms[0])
		assert.Equal(t, Symbol{Kind: "interface", Name: "PostApi", Line: 2}, syms[1])
		assert.Equal(t, Symbol{Kind: "enum", Name: "Status", Line: 3}, syms[2])
		assert.Equal(t, Symbol{Kind: "class", Name: "WayfinderRuntime", Line: 4}, syms[3])
	})

	t.Run("swift", func(t *testing.T) {
		src := `public struct Post: Codable {}
public enum Status: String {}
public protocol WayfinderTransport {}
public func buildURL() -> String { "" }
`
		syms := extractSymbols("Sources/Post.swift", src)
		require.Len(t, syms, 4)
		assert.Equal(t, Symbol{Kind: "class", Name: "Post", Line: 1}, syms[0])
		assert.Equal(t, Symbol{Kind: "enum", Name: "Status", Line: 2}, syms[1])
		assert.Equal(t, Symbol{Kind: "interface", Name: "WayfinderTransport", Line: 3}, syms[2])
		assert.Equal(t, Symbol{Kind: "function", Name: "buildURL", Line: 4}, syms[3])
	})

	t.Run("java", func(t *testing.T) {
		src := `public record Post(Long id) {}
public interface PostClient {}
public enum Status { DRAFT }
`
		syms := extractSymbols("src/main/java/Post.java", src)
		require.Len(t, syms, 3)
		assert.Equal(t, Symbol{Kind: "class", Name: "Post", Line: 1}, syms[0])
		assert.Equal(t, Symbol{Kind: "interface", Name: "PostClient", Line: 2}, syms[1])
		assert.Equal(t, Symbol{Kind: "enum", Name: "Status", Line: 3}, syms[2])
	})
}

func TestGenerateEmitsRootIndexHTMLAndMetadata(t *testing.T) {
	outDir := t.TempDir()
	actionFile := filepath.Join(outDir, "actions", "post_controller.go")
	require.NoError(t, target.WriteFileWithDirs(actionFile, "package actions\ntype PostController struct{}\nfunc Show() {}\n"))
	modFile := filepath.Join(outDir, "go.mod")
	require.NoError(t, target.WriteFileWithDirs(modFile, "module example.com/client\ngo 1.22\n"))

	routes := ir.NormalizeRoutes([]contractshttp.Info{
		{Method: "GET", Path: "/posts/{id}", Name: "posts.show", Handler: "goravel/app/http/controllers.(*PostController).Show-fm"},
	}, "goravel", nil, nil)

	expRes, err := Generate(Input{
		Target:         contracts.TargetGo,
		OutputPath:     outDir,
		ModulePrefix:   "goravel",
		ActionsCount:   1,
		RoutesCount:    1,
		GeneratedFiles: []string{actionFile, modFile},
		Routes:         routes,
	})
	require.NoError(t, err)
	docsPath := expRes.DocsPath
	assert.Equal(t, filepath.Join(outDir, "index.html"), docsPath)
	assert.FileExists(t, docsPath)
	assert.Len(t, expRes.RuntimeFiles, 2)

	raw, err := os.ReadFile(docsPath)
	require.NoError(t, err)
	html := string(raw)

	assert.Contains(t, html, "<!DOCTYPE html>")
	assert.Contains(t, html, WayfinderExplorerMarker)
	assert.Contains(t, html, "wayfinder-explorer-playground::")
	assert.Contains(t, html, "getLanguageForPath")
	assert.Contains(t, html, "normalizePlaygroundPath")
	assert.Contains(t, html, "offlinePgEditor")
	assert.Contains(t, html, "registerCompletionItemProvider")
	assert.Contains(t, html, "readOnly: !isPg")
	assert.Contains(t, html, "btnRunPlayground")
	assert.Contains(t, html, "runTypeScriptPlayground")
	assert.Contains(t, html, "runGoPlayground")
	assert.Contains(t, html, "DecompressionStream")
	assert.Contains(t, html, "./wayfinder-runtime/yaegi.wasm.js")
	assert.Contains(t, html, "./wayfinder-runtime/ts-offline.js")
	assert.NotContains(t, html, "__WAYFINDER_DATA__")

	const startMarker = `<script id="wayfinder-data" type="application/json">`
	startIdx := strings.Index(html, startMarker)
	require.NotEqual(t, -1, startIdx)
	rest := html[startIdx+len(startMarker):]
	endIdx := strings.Index(rest, "</script>")
	require.NotEqual(t, -1, endIdx)

	jsonStr := strings.ReplaceAll(rest[:endIdx], `<\/`, "</")
	var payload Data
	require.NoError(t, json.Unmarshal([]byte(jsonStr), &payload))

	assert.Equal(t, contracts.TargetGo, payload.Meta.Target)
	assert.Equal(t, "Go / net/http", payload.Meta.TargetLabel)
	assert.Equal(t, "go", payload.Meta.DefaultLanguage)
	assert.Equal(t, "go", payload.Meta.DefaultExtension)
	assert.Equal(t, "goravel", payload.Meta.ModulePrefix)
	require.Len(t, payload.Files, 2)
	require.Len(t, payload.Routes, 1)
	assert.Equal(t, "actions/post_controller.go", payload.Routes[0].ActionFile)
}

func TestExplorerEscapesClosingScriptTag(t *testing.T) {
	outDir := t.TempDir()
	sampleFile := filepath.Join(outDir, "wayfinder", "index.ts")
	require.NoError(t, target.WriteFileWithDirs(sampleFile, "export const html = '</script><!-- test -->'\n"))

	expRes, err := Generate(Input{
		Target:         contracts.TargetTypeScript,
		OutputPath:     outDir,
		GeneratedFiles: []string{sampleFile},
	})
	require.NoError(t, err)
	docsPath := expRes.DocsPath

	raw, err := os.ReadFile(docsPath)
	require.NoError(t, err)
	html := string(raw)

	assert.Equal(t, 3, strings.Count(html, "</script>"))
	assert.Contains(t, html, `\u003c/script\u003e`)
}

func TestCleanStaleOnlyRemovesWayfinderExplorer(t *testing.T) {
	outDir := t.TempDir()
	customIndex := filepath.Join(outDir, "index.html")
	require.NoError(t, os.WriteFile(customIndex, []byte("<html><body>Custom App</body></html>"), 0o644))

	require.NoError(t, CleanStale(outDir))
	assert.FileExists(t, customIndex, "non-wayfinder index.html must be preserved")

	require.NoError(t, os.WriteFile(customIndex, []byte("<!DOCTYPE html>\n"+WayfinderExplorerMarker+"\n<html></html>"), 0o644))
	require.NoError(t, CleanStale(outDir))
	assert.NoFileExists(t, customIndex, "stale wayfinder index.html must be removed")
}

func TestExplorerEmbedsPlaygroundExamplesAndReadme(t *testing.T) {
	routes := ir.NormalizeRoutes([]contractshttp.Info{
		{Method: "GET", Path: "/api/posts", Name: "posts.index", Handler: "goravel/app/http/controllers.(*PostController).Index-fm"},
		{Method: "GET", Path: "/api/posts/{id}", Name: "posts.show", Handler: "goravel/app/http/controllers.(*PostController).Show-fm"},
		{Method: "POST", Path: "/api/posts", Name: "posts.store", Handler: "goravel/app/http/controllers.(*PostController).Store-fm"},
	}, "goravel", nil, nil)

	targets := []struct {
		name      string
		ext       string
		hasOfflEx bool
	}{
		{contracts.TargetTypeScript, ".ts", true},
		{contracts.TargetDart, ".dart", false},
		{contracts.TargetGo, ".go", true},
		{contracts.TargetKotlin, ".kt", false},
		{contracts.TargetKtor, ".kt", false},
		{contracts.TargetSwift, ".swift", false},
		{contracts.TargetAlamofire, ".swift", false},
		{contracts.TargetJava, ".java", false},
		{contracts.TargetSpring, ".java", false},
	}

	for _, tc := range targets {
		t.Run(tc.name, func(t *testing.T) {
			outDir := t.TempDir()
			readmePath := filepath.Join(outDir, "README.md")
			require.NoError(t, target.WriteFileWithDirs(readmePath, "# Generated README\n"))

			expRes, err := Generate(Input{
				Target:         tc.name,
				OutputPath:     outDir,
				ModulePrefix:   "goravel",
				Options:        target.TargetOptions{Target: tc.name, WithForm: true, WithHttp: true},
				GeneratedFiles: []string{readmePath},
				Routes:         routes,
			})
			require.NoError(t, err)

			raw, err := os.ReadFile(expRes.DocsPath)
			require.NoError(t, err)
			html := string(raw)

			assert.Contains(t, html, "STARTER_EXAMPLES")
			assert.Contains(t, html, "seedStarterPlaygroundState")
			assert.Contains(t, html, "mergeMissingStarterExamples")

			const startMarker = `<script id="wayfinder-data" type="application/json">`
			startIdx := strings.Index(html, startMarker)
			require.NotEqual(t, -1, startIdx)
			rest := html[startIdx+len(startMarker):]
			endIdx := strings.Index(rest, "</script>")
			require.NotEqual(t, -1, endIdx)

			jsonStr := strings.ReplaceAll(rest[:endIdx], `<\/`, "</")
			var payload Data
			require.NoError(t, json.Unmarshal([]byte(jsonStr), &payload))

			require.Len(t, payload.Files, 1)
			assert.Equal(t, "README.md", payload.Files[0].Path)

			require.Len(t, payload.Meta.Examples, 5)
			foundOffline := false
			for _, ex := range payload.Meta.Examples {
				assert.True(t, strings.HasPrefix(ex.Path, "playground/examples/"))
				assert.True(t, strings.HasSuffix(ex.Path, tc.ext))
				assert.NotEmpty(t, strings.TrimSpace(ex.Content))
				if ex.OfflineSafe {
					foundOffline = true
				}
			}
			assert.Equal(t, tc.hasOfflEx, foundOffline)
		})
	}
}
