package dart

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

func TestGenerateDartTypesStructsEnumsAndGenerics(t *testing.T) {
	rootDir := t.TempDir()

	// Create Go fixture packages: app/models, app/http/responses, modules/iam/models (collision test).
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(rootDir, "app", "models", "post.go"), `package models

import (
	"time"
	"github.com/goravel/framework/database/orm"
)

type PostStatus string

const (
	PostStatusDraft     PostStatus = "draft"
	PostStatusPublished PostStatus = "published"
)

type Priority int

const (
	PriorityLow  Priority = 1
	PriorityHigh Priority = 2
)

const DefaultPageSize = 20

type Author struct {
	ID   uint   `+"`json:\"id\"`"+`
	Name string `+"`json:\"name\"`"+`
}

type Post struct {
	orm.Model
	orm.SoftDeletes
	Title       string     `+"`json:\"title\"`"+`
	DisplayName string     `+"`json:\"display_name\"`"+`
	Rating      float64    `+"`json:\"rating\"`"+`
	Status      PostStatus `+"`json:\"status\"`"+`
	Priority    Priority   `+"`json:\"priority\"`"+`
	PublishedAt *time.Time `+"`json:\"published_at,omitempty\"`"+`
	Author      *Author    `+"`json:\"author,omitempty\"`"+`
	Tags        []string   `+"`json:\"tags\"`"+`
	Meta        map[string]any `+"`json:\"meta,omitempty\"`"+`
	Secret      string     `+"`json:\"-\"`"+`
}
`))

	require.NoError(t, target.WriteFileWithDirs(filepath.Join(rootDir, "app", "http", "responses", "page.go"), `package responses

import "example.com/app/app/models"

type Page[T any] struct {
	Data  []T `+"`json:\"data\"`"+`
	Total int `+"`json:\"total\"`"+`
}

type PostDetailResponse struct {
	Post  models.Post `+"`json:\"post\"`"+`
	Pages Page[models.Post] `+"`json:\"pages\"`"+`
}
`))

	// Second package defining a colliding "PostStatus" symbol to verify barrel `hide`.
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(rootDir, "modules", "iam", "models", "status.go"), `package models

type PostStatus string

const (
	PostStatusActive PostStatus = "active"
)
`))

	pkgs, pkgsByImport, err := ir.ScanGoPackages(rootDir, "example.com/app", ir.DefaultTypePaths)
	require.NoError(t, err)
	require.Len(t, pkgs, 3)

	typesDir := filepath.Join(t.TempDir(), "lib", "src", "types")
	files, count, fileMap, err := generateDartTypes(typesDir, pkgs, pkgsByImport)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, count, 5)
	assert.NotEmpty(t, files)
	assert.NotEmpty(t, fileMap)

	// Check app/models.dart
	modelsBytes, err := os.ReadFile(filepath.Join(typesDir, "app", "models.dart"))
	require.NoError(t, err)
	modelsSrc := string(modelsBytes)

	// Enum generation (string & int)
	assert.Contains(t, modelsSrc, "enum PostStatus {")
	assert.Contains(t, modelsSrc, "draft('draft'),")
	assert.Contains(t, modelsSrc, "published('published');")
	assert.Contains(t, modelsSrc, "static PostStatus fromJson(dynamic value)")
	assert.Contains(t, modelsSrc, "static PostStatus? tryFromJson(dynamic value)")
	assert.Contains(t, modelsSrc, "enum Priority {")
	assert.Contains(t, modelsSrc, "high(2),")
	assert.Contains(t, modelsSrc, "low(1);")

	// Standalone constant
	assert.Contains(t, modelsSrc, "const int defaultPageSize = 20;")

	// Struct fields, DateTime parsing, safe num casts, copyWith sentinel, skipped "-" field
	assert.Contains(t, modelsSrc, "class Post {")
	assert.Contains(t, modelsSrc, "final int id;")
	assert.Contains(t, modelsSrc, "final DateTime? createdAt;")
	assert.Contains(t, modelsSrc, "final DateTime? updatedAt;")
	assert.Contains(t, modelsSrc, "final DateTime? deletedAt;")
	assert.Contains(t, modelsSrc, "final String displayName;")
	assert.Contains(t, modelsSrc, "final double rating;")
	assert.Contains(t, modelsSrc, "final DateTime? publishedAt;")
	assert.Contains(t, modelsSrc, "DateTime.tryParse(json['published_at'].toString())")
	assert.Contains(t, modelsSrc, "publishedAt?.toIso8601String()")
	assert.Contains(t, modelsSrc, "(json['id'] as num).toInt()")
	assert.Contains(t, modelsSrc, "(json['rating'] as num).toDouble()")
	assert.Contains(t, modelsSrc, "PostStatus.fromJson(json['status'])")
	assert.Contains(t, modelsSrc, "const Object _unset = Object();")
	assert.Contains(t, modelsSrc, "Post copyWith({")
	assert.NotContains(t, modelsSrc, "secret")

	// Check app/http/responses.dart for generics & prefixed cross-package imports
	respBytes, err := os.ReadFile(filepath.Join(typesDir, "app", "http", "responses.dart"))
	require.NoError(t, err)
	respSrc := string(respBytes)
	assert.Contains(t, respSrc, "import '../models.dart' as _t0;")
	assert.Contains(t, respSrc, "class Page<T> {")
	assert.Contains(t, respSrc, "factory Page.fromJson(Map<String, dynamic> json, T Function(Object? json) fromJsonT)")
	assert.Contains(t, respSrc, "Map<String, dynamic> toJson(Object? Function(T value) toJsonT)")
	assert.Contains(t, respSrc, "final _t0.Post post;")
	assert.Contains(t, respSrc, "Page.fromJson(json['pages'] as Map<String, dynamic>, (e) => _t0.Post.fromJson(e as Map<String, dynamic>))")

	// Check types.dart barrel resolves PostStatus collision via `hide`
	barrelBytes, err := os.ReadFile(filepath.Join(typesDir, "types.dart"))
	require.NoError(t, err)
	barrelSrc := string(barrelBytes)
	assert.Contains(t, barrelSrc, "export 'app/models.dart';")
	assert.Contains(t, barrelSrc, "export 'modules/iam/models.dart' hide PostStatus;")
}
