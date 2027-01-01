package aiohttp

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

func TestAiohttpGenerator(t *testing.T) {
	tmp := t.TempDir()
	modelsDir := filepath.Join(tmp, "app", "models")
	if err := os.MkdirAll(modelsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	modelSrc := `package models

type Post struct {
	ID    uint   ` + "`json:\"id\"`" + `
	Title string ` + "`json:\"title\"`" + `
}

type PaginatedResponse[T any] struct {
	Data  []T ` + "`json:\"data\"`" + `
	Total int ` + "`json:\"total\"`" + `
}
`
	if err := os.WriteFile(filepath.Join(modelsDir, "post.go"), []byte(modelSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "go.mod"), []byte("module example.com/app\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	pkgs, byImport, err := ir.ScanGoPackages(tmp, "example.com/app", []string{"app/models"})
	if err != nil {
		t.Fatalf("ScanGoPackages: %v", err)
	}

	routes := []*ir.Route{
		{
			Methods:     []string{"get"},
			TemplateURL: "/api/posts",
			Name:        "posts.index",
			Handler: &ir.ParsedHandler{
				PackagePath:    "app/http/controllers",
				Controller:     "PostController",
				OriginalMethod: "Index",
			},
			ResponseTypeIR: &ir.TypeExpr{
				Kind:          ir.TypeKindNamed,
				PkgImportPath: "example.com/app/app/models",
				TypeName:      "PaginatedResponse",
				TypeArgs: []*ir.TypeExpr{
					{
						Kind:          ir.TypeKindNamed,
						PkgImportPath: "example.com/app/app/models",
						TypeName:      "Post",
					},
				},
			},
		},
		{
			Methods:     []string{"post"},
			TemplateURL: "/api/posts",
			Name:        "posts.store",
			Handler: &ir.ParsedHandler{
				PackagePath:    "app/http/controllers",
				Controller:     "PostController",
				OriginalMethod: "Store",
			},
			RequestTypeIR: &ir.TypeExpr{
				Kind:          ir.TypeKindNamed,
				PkgImportPath: "example.com/app/app/models",
				TypeName:      "Post",
			},
			ResponseTypeIR: &ir.TypeExpr{
				Kind:          ir.TypeKindNamed,
				PkgImportPath: "example.com/app/app/models",
				TypeName:      "Post",
			},
		},
	}

	outDir := filepath.Join(tmp, "out-aiohttp")
	gen := New()
	res, err := gen.Generate(&target.SharedContext{
		RootDir:      tmp,
		ModulePrefix: "example.com/app",
		Routes:       routes,
		ScannedPkgs:  pkgs,
		PkgsByImport: byImport,
	}, target.TargetOptions{
		Target:      "aiohttp",
		Path:        outDir,
		PackageName: "acme_async_client",
		Options: map[string]any{
			"python_requires": ">=3.11",
			"aiohttp_version": ">=3.10,<4.0",
		},
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if res.ActionsCount != 2 || res.RoutesCount != 2 || res.TypesCount != 2 {
		t.Fatalf("unexpected counts: %+v", res)
	}

	pyproject, err := os.ReadFile(filepath.Join(outDir, "pyproject.toml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`name = "acme-async-client"`, `requires-python = ">=3.11"`, `"aiohttp>=3.10,<4.0"`} {
		if !strings.Contains(string(pyproject), want) {
			t.Fatalf("pyproject.toml missing %q", want)
		}
	}

	clientPy, err := os.ReadFile(filepath.Join(outDir, "src", "acme_async_client", "wayfinder", "client.py"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"import aiohttp",
		"async def __aenter__(",
		"async def __aexit__(",
		"async def request(",
		"async with aiohttp.ClientSession(timeout=self.timeout) as temp_session:",
		"wayfinder_http = WayfinderClient()",
	} {
		if !strings.Contains(string(clientPy), want) {
			t.Fatalf("client.py missing %q", want)
		}
	}

	actionPy, err := os.ReadFile(filepath.Join(outDir, "src", "acme_async_client", "actions", "app", "http", "controllers", "post_controller.py"))
	if err != nil {
		t.Fatal(err)
	}
	actionStr := string(actionPy)
	for _, want := range []string{
		"from acme_async_client.types.app.models import PaginatedResponse, Post",
		"def index_url(*, options: RouteQueryOptions | None = None) -> str:",
		"async def index(*, options: RouteQueryOptions | None = None, headers: Mapping[str, str] | None = None, client: WayfinderClient | None = None) -> PaginatedResponse[Post]:",
		"response_type=PaginatedResponse[Post]",
		"async def store(*, body: Post | Mapping[str, Any] | None = None,",
		"class PostController:",
		"    async def store(self,",
	} {
		if !strings.Contains(actionStr, want) {
			t.Fatalf("post_controller.py missing %q:\n%s", want, actionStr)
		}
	}

	if pyBin, lookErr := exec.LookPath("python3"); lookErr == nil {
		out, err := exec.Command(pyBin, "-m", "compileall", "-q", filepath.Join(outDir, "src")).CombinedOutput()
		if err != nil {
			t.Fatalf("python3 -m compileall failed: %v\n%s", err, string(out))
		}
	}
}
