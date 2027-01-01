package requests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

func TestRequestsGenerator(t *testing.T) {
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

type StorePostRequest struct {
	Title string ` + "`json:\"title\"`" + `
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
			TemplateURL: "/api/posts/{id}",
			Name:        "posts.show",
			Parameters:  []ir.Parameter{{Name: "id", OriginalName: "id"}},
			Handler: &ir.ParsedHandler{
				PackagePath:    "app/http/controllers",
				Controller:     "PostController",
				OriginalMethod: "Show",
			},
			ResponseTypeIR: &ir.TypeExpr{
				Kind:          ir.TypeKindNamed,
				PkgImportPath: "example.com/app/app/models",
				TypeName:      "Post",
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
				TypeName:      "StorePostRequest",
			},
			ResponseTypeIR: &ir.TypeExpr{
				Kind:          ir.TypeKindNamed,
				PkgImportPath: "example.com/app/app/models",
				TypeName:      "Post",
			},
		},
	}

	outDir := filepath.Join(tmp, "out-python")
	gen := New()
	res, err := gen.Generate(&target.SharedContext{
		RootDir:      tmp,
		ModulePrefix: "example.com/app",
		Routes:       routes,
		ScannedPkgs:  pkgs,
		PkgsByImport: byImport,
	}, target.TargetOptions{
		Target:      "python",
		Path:        outDir,
		PackageName: "acme_api_client",
		Options: map[string]any{
			"python_requires":  ">=3.11",
			"requests_version": ">=2.32,<3.0",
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
	for _, want := range []string{`name = "acme-api-client"`, `requires-python = ">=3.11"`, `"requests>=2.32,<3.0"`} {
		if !strings.Contains(string(pyproject), want) {
			t.Fatalf("pyproject.toml missing %q", want)
		}
	}

	if _, err := os.Stat(filepath.Join(outDir, "src", "acme_api_client", "py.typed")); err != nil {
		t.Fatalf("py.typed missing: %v", err)
	}

	clientPy, err := os.ReadFile(filepath.Join(outDir, "src", "acme_api_client", "wayfinder", "client.py"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"import requests", "class WayfinderClient:", "def __enter__(", "def __exit__(", "wayfinder_http = WayfinderClient()"} {
		if !strings.Contains(string(clientPy), want) {
			t.Fatalf("client.py missing %q", want)
		}
	}

	actionPy, err := os.ReadFile(filepath.Join(outDir, "src", "acme_api_client", "actions", "app", "http", "controllers", "post_controller.py"))
	if err != nil {
		t.Fatal(err)
	}
	actionStr := string(actionPy)
	for _, want := range []string{
		"from acme_api_client.types.app.models import Post, StorePostRequest",
		"def show_url(id: Any, *, options: RouteQueryOptions | None = None) -> str:",
		"def show_route(id: Any, *, options: RouteQueryOptions | None = None) -> RouteDefinition:",
		"def show(id: Any, *, options: RouteQueryOptions | None = None, headers: Mapping[str, str] | None = None, client: WayfinderClient | None = None) -> Post:",
		"def store(*, body: StorePostRequest | Mapping[str, Any] | None = None,",
		"class PostController:",
	} {
		if !strings.Contains(actionStr, want) {
			t.Fatalf("post_controller.py missing %q:\n%s", want, actionStr)
		}
	}

	routePy, err := os.ReadFile(filepath.Join(outDir, "src", "acme_api_client", "routes", "posts", "__init__.py"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(routePy), "class PostsRoutes:") {
		t.Fatalf("routes/posts/__init__.py missing PostsRoutes")
	}

	if pyBin, lookErr := exec.LookPath("python3"); lookErr == nil {
		out, err := exec.Command(pyBin, "-m", "compileall", "-q", filepath.Join(outDir, "src")).CombinedOutput()
		if err != nil {
			t.Fatalf("python3 -m compileall failed: %v\n%s", err, string(out))
		}
	}
}
