package javashared

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

func TestJavaIdentifiersAndImportCollisions(t *testing.T) {
	assert.Equal(t, "displayName", ToCamelCase("display_name"))
	assert.Equal(t, "class_", ToCamelCase("class"))
	assert.Equal(t, "default_", ToCamelCase("default"))
	assert.Equal(t, "PostController", ToPascalCase("post_controller"))
	assert.Equal(t, "ACTIVE", ToEnumConstant("Active"))
	assert.Equal(t, "com.acme.api", DeriveJavaPackage(target.TargetOptions{
		Options: map[string]any{"java_package": "com.acme.api"},
	}, ""))

	reg := NewImportRegistry("com.acme.actions", TypePkgMap{
		"app/models":         "com.acme.types.app.models",
		"modules/iam/models": "com.acme.types.modules.iam.models",
	})
	first := reg.ResolveNamedRef("app/models", "User")
	second := reg.ResolveNamedRef("modules/iam/models", "User")
	assert.Equal(t, "User", first)
	assert.Equal(t, "com.acme.types.modules.iam.models.User", second)
	assert.Contains(t, reg.RenderImports(), "import com.acme.types.app.models.User;")
	assert.NotContains(t, reg.RenderImports(), "import com.acme.types.modules.iam.models.User;")
}

func TestGenerateJavaRecordsEnumsAndSharedRuntime(t *testing.T) {
	projectRoot := t.TempDir()
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "models", "post.go"), `package models

import "time"

type PostStatus string

const (
	PostStatusDraft     PostStatus = "draft"
	PostStatusPublished PostStatus = "published"
)

type Post struct {
	ID          uint64     `+"`json:\"id\"`"+`
	DisplayName string     `+"`json:\"display_name\"`"+`
	Status      PostStatus `+"`json:\"status\"`"+`
	CreatedAt   *time.Time `+"`json:\"created_at,omitempty\"`"+`
}

type Page[T any] struct {
	Items []T `+"`json:\"items\"`"+`
}
`))

	pkgs, byImport, err := ir.ScanGoPackages(projectRoot, "github.com/acme/app", nil)
	require.NoError(t, err)

	javaSrc := filepath.Join(projectRoot, "out", "src", "main", "java")
	files, count, _, err := GenerateTypes(javaSrc, "com.acme.client", pkgs, byImport)
	require.NoError(t, err)
	assert.Equal(t, 3, count)
	assert.Len(t, files, 3)

	postBytes, err := os.ReadFile(filepath.Join(javaSrc, "com", "acme", "client", "types", "app", "models", "Post.java"))
	require.NoError(t, err)
	postSrc := string(postBytes)
	assert.Contains(t, postSrc, "public record Post(")
	assert.Contains(t, postSrc, `@JsonProperty("id") Long id`)
	assert.Contains(t, postSrc, `@JsonProperty("display_name") String displayName`)
	assert.Contains(t, postSrc, `@JsonProperty("created_at") OffsetDateTime createdAt`)

	enumBytes, err := os.ReadFile(filepath.Join(javaSrc, "com", "acme", "client", "types", "app", "models", "PostStatus.java"))
	require.NoError(t, err)
	enumSrc := string(enumBytes)
	assert.Contains(t, enumSrc, "public enum PostStatus {")
	assert.Contains(t, enumSrc, "@JsonValue")
	assert.Contains(t, enumSrc, "@JsonCreator")

	pageBytes, err := os.ReadFile(filepath.Join(javaSrc, "com", "acme", "client", "types", "app", "models", "Page.java"))
	require.NoError(t, err)
	assert.Contains(t, string(pageBytes), "public record Page<T>(")

	wfDir := filepath.Join(javaSrc, "com", "acme", "client", "wayfinder")
	rtFiles, err := WriteSharedRuntime(wfDir, "com.acme.client")
	require.NoError(t, err)
	assert.Len(t, rtFiles, 5)
	excBytes, err := os.ReadFile(filepath.Join(wfDir, "WayfinderHttpException.java"))
	require.NoError(t, err)
	assert.Contains(t, string(excBytes), "parseValidationErrors")
}
