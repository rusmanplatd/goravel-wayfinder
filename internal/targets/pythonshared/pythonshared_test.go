package pythonshared

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

func TestPythonIdentifiers(t *testing.T) {
	if got := ToSnakeCase("PostController"); got != "post_controller" {
		t.Fatalf("ToSnakeCase(PostController) = %q", got)
	}
	if got := ToSnakeCase("from"); got != "from_" {
		t.Fatalf("ToSnakeCase(from) = %q, want from_", got)
	}
	if got := ToSnakeCase("class"); got != "class_" {
		t.Fatalf("ToSnakeCase(class) = %q, want class_", got)
	}
	if got := ToPascalCase("post_controller"); got != "PostController" {
		t.Fatalf("ToPascalCase(post_controller) = %q", got)
	}
	if got := ToEnumMember("inProgress"); got != "IN_PROGRESS" {
		t.Fatalf("ToEnumMember(inProgress) = %q", got)
	}
	if got := SanitizeModuleSegment("from"); got != "from_pkg" {
		t.Fatalf("SanitizeModuleSegment(from) = %q", got)
	}
	if got := DerivePackageName(target.TargetOptions{PackageName: "Acme-API"}, "wayfinder_client"); got != "acme_api" {
		t.Fatalf("DerivePackageName = %q", got)
	}
	if got := DeriveDistributionName("acme_api"); got != "acme-api" {
		t.Fatalf("DeriveDistributionName = %q", got)
	}
}

func TestRenderPyprojectAndSharedRuntime(t *testing.T) {
	opts := target.TargetOptions{
		PackageName:        "acme_client",
		PackageVersion:     "1.2.3",
		PackageDescription: "Custom Python client",
		Options: map[string]any{
			"python_requires":  ">=3.11",
			"pydantic_version": ">=2.8,<3.0",
		},
	}
	toml := RenderPyprojectToml(opts, "acme_client", "Fallback", "requests", ">=2.32,<3.0")
	for _, want := range []string{
		`name = "acme-client"`,
		`version = "1.2.3"`,
		`requires-python = ">=3.11"`,
		`"pydantic>=2.8,<3.0"`,
		`"requests>=2.32,<3.0"`,
		`where = ["src"]`,
		`readme = "README.md"`,
		`"*" = ["py.typed", "_wayfinder_docs/*", "_wayfinder_docs/**/*"]`,
	} {
		if !strings.Contains(toml, want) {
			t.Fatalf("pyproject.toml missing %q:\n%s", want, toml)
		}
	}

	tmp := t.TempDir()
	files, err := WriteSharedRuntime(tmp)
	if err != nil {
		t.Fatalf("WriteSharedRuntime: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("expected 1 shared runtime file, got %d", len(files))
	}
	raw, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatalf("read runtime.py: %v", err)
	}
	content := string(raw)
	for _, want := range []string{
		"class HttpMethod(str, Enum):",
		"class RouteDefinition:",
		"def build_route_url(",
		"def parse_validation_errors(",
		"class WayfinderHttpError(Exception):",
		"def encode_body(",
		"def decode_response(",
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("runtime.py missing %q", want)
		}
	}
}

func TestGenerateTypesPydanticV2(t *testing.T) {
	tmp := t.TempDir()
	modelsDir := filepath.Join(tmp, "app", "models")
	if err := os.MkdirAll(modelsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	goSrc := `package models

import "time"

type OrderStatus string

const (
	OrderStatusPending OrderStatus = "pending"
	OrderStatusPaid    OrderStatus = "paid"
)

type PaginatedResponse[T any] struct {
	Data  []T ` + "`json:\"data\"`" + `
	Total int ` + "`json:\"total\"`" + `
}

type Post struct {
	ID        uint       ` + "`json:\"id\"`" + `
	From      string     ` + "`json:\"from\"`" + `
	CreatedAt *time.Time ` + "`json:\"created_at,omitempty\"`" + `
	Status    OrderStatus ` + "`json:\"status\"`" + `
}
`
	if err := os.WriteFile(filepath.Join(modelsDir, "post.go"), []byte(goSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "go.mod"), []byte("module example.com/app\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	pkgs, byImport, err := ir.ScanGoPackages(tmp, "example.com/app", []string{"app/models"})
	if err != nil {
		t.Fatalf("ScanGoPackages: %v", err)
	}

	outSrc := filepath.Join(tmp, "out", "src")
	files, count, modMap, err := GenerateTypes(outSrc, "wayfinder_client", pkgs, byImport)
	if err != nil {
		t.Fatalf("GenerateTypes: %v", err)
	}
	if count != 3 || len(files) != 1 {
		t.Fatalf("expected 3 types in 1 file, got count=%d files=%d", count, len(files))
	}
	if modMap["example.com/app/app/models"] != "wayfinder_client.types.app.models" {
		t.Fatalf("unexpected type module map: %+v", modMap)
	}

	raw, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	code := string(raw)
	for _, want := range []string{
		"from __future__ import annotations",
		"class OrderStatus(str, Enum):",
		`PENDING = "pending"`,
		"T = TypeVar(\"T\")",
		"class PaginatedResponse(BaseModel, Generic[T]):",
		"data: list[T]",
		"class Post(BaseModel):",
		"model_config = ConfigDict(populate_by_name=True)",
		"id: int",
		`from_: str = Field(alias="from")`,
		"created_at: datetime | None = None",
		"status: OrderStatus",
		"Post.model_rebuild()",
	} {
		if !strings.Contains(code, want) {
			t.Fatalf("generated types missing %q:\n%s", want, code)
		}
	}
}
