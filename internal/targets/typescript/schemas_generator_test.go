package typescript

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"

	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

func TestGenerateSchemasEndToEnd(t *testing.T) {
	projectRoot := t.TempDir()
	typesOutDir := filepath.Join(projectRoot, "resources", "js", "types")
	schemasOutDir := filepath.Join(projectRoot, "resources", "js", "schemas")

	// 1. Model file with embedded structs, enum, slice, pointer, json:"-", and local dependency ordering.
	// User is declared BEFORE Address intentionally to verify topological ordering.
	modelCode := `package models

import (
	"github.com/google/uuid"
	"github.com/goravel/framework/database/orm"
	"github.com/goravel/framework/support/carbon"
	"github.com/lib/pq"
)

type Status string

const (
	StatusDraft     Status = "draft"
	StatusPublished Status = "published"
)

type Priority int

const (
	PriorityLow  Priority = 1
	PriorityHigh Priority = 2
)

type User struct {
	orm.Model
	orm.SoftDeletes
	UUID      uuid.UUID        ` + "`json:\"uuid\"`" + `
	Email     string           ` + "`json:\"email\"`" + `
	Bio       *string          ` + "`json:\"bio,omitempty\"`" + `
	Password  string           ` + "`json:\"-\"`" + `
	Tags      pq.StringArray   ` + "`json:\"tags\"`" + `
	Status    Status           ` + "`json:\"status\"`" + `
	Priority  Priority         ` + "`json:\"priority\"`" + `
	Address   Address          ` + "`json:\"address\"`" + `
	LastLogin *carbon.DateTime ` + "`json:\"last_login,omitempty\"`" + `
	secret    string
}

type Address struct {
	City string ` + "`json:\"city\"`" + `
}
`
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "models", "user.go"), modelCode))

	// 2. FormRequest with rich Goravel validation rules, wildcards, nested rules, and cross-package enum import.
	requestCode := `package requests

import (
	"github.com/acme/app/app/models"
	"github.com/goravel/framework/contracts/http"
)

type ValidationItem struct {
	Name string ` + "`form:\"name\" json:\"name\"`" + `
}

type CreateUserRequest struct {
	Name     string           ` + "`form:\"name\" json:\"name\"`" + `
	Email    string           ` + "`form:\"email\" json:\"email\"`" + `
	Website  string           ` + "`form:\"website\" json:\"website\"`" + `
	Role     string           ` + "`form:\"role\" json:\"role\"`" + `
	Age      int              ` + "`form:\"age\" json:\"age\"`" + `
	Nickname *string          ` + "`form:\"nickname\" json:\"nickname\"`" + `
	Tags     []string         ` + "`form:\"tags\" json:\"tags\"`" + `
	Scores   []int            ` + "`form:\"scores\" json:\"scores\"`" + `
	Items    []ValidationItem ` + "`form:\"items\" json:\"items\"`" + `
	Status   models.Status    ` + "`form:\"status\" json:\"status\"`" + `
	Code     string           ` + "`form:\"code\" json:\"code\"`" + `
	Optional string           ` + "`form:\"optional\" json:\"optional\"`" + `
}

func (r *CreateUserRequest) Authorize(ctx http.Context) error { return nil }

func (r *CreateUserRequest) Rules(ctx http.Context) map[string]any {
	return map[string]any{
		"name":         "required|min:2|max:50",
		"email":        []string{"required", "email"},
		"website":      "sometimes|url",
		"role":         "required|in:admin,editor,viewer",
		"age":          "required|int|between:18,120",
		"nickname":     "nullable|string|max:30",
		"tags.*":       "required|string",
		"scores.*":     "required|int",
		"items.*.name": "sometimes|required|string",
		"code":         ` + "`required|regex:^\\d{4,6}$`" + `,
		"confirm":      "required|string",
	}
}
`
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "http", "requests", "create_user_request.go"), requestCode))

	// 3. Responses-only package should NOT be emitted in schemas/.
	responseCode := `package responses

type PingResponse struct {
	OK bool ` + "`json:\"ok\"`" + `
}
`
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "http", "responses", "ping.go"), responseCode))

	// 4. Module model with same name "User".
	moduleModelCode := `package models

type User struct {
	ID   string ` + "`json:\"id\"`" + `
	Role string ` + "`json:\"role\"`" + `
}
`
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "modules", "chat", "models", "user.go"), moduleModelCode))

	_, _, pkgsByImport, err := generateTypes(projectRoot, typesOutDir, "github.com/acme/app", ir.DefaultTypePaths)
	require.NoError(t, err)

	files, count, err := generateSchemas(projectRoot, schemasOutDir, typesOutDir, "github.com/acme/app", ir.DefaultTypePaths, pkgsByImport)
	require.NoError(t, err)
	assert.Equal(t, 7, count) // Address, Priority, Status, User, ValidationItem, CreateUserRequest, chat.User
	assert.NotEmpty(t, files)

	// Responses-only package is excluded from schemas/.
	assert.NoFileExists(t, filepath.Join(schemasOutDir, "app", "http", "responses", "index.ts"))

	// Verify app/models/index.ts
	modelsTS, err := os.ReadFile(filepath.Join(schemasOutDir, "app", "models", "index.ts"))
	require.NoError(t, err)
	ms := string(modelsTS)
	assert.Contains(t, ms, "import { z } from 'zod'")
	assert.Contains(t, ms, "export const StatusSchema = /*#__PURE__*/ z.enum(['draft', 'published'])")
	assert.Contains(t, ms, "export const PrioritySchema = /*#__PURE__*/ z.union([z.literal(1), z.literal(2)])")
	assert.Contains(t, ms, "id: z.number(),")
	assert.Contains(t, ms, "deleted_at: z.string().nullable().optional(),")
	assert.Contains(t, ms, "uuid: z.string(),")
	assert.Contains(t, ms, "bio: z.string().nullable().optional(),")
	assert.Contains(t, ms, "tags: z.array(z.string()),")
	assert.Contains(t, ms, "address: AddressSchema,")
	assert.NotContains(t, ms, "Password")
	assert.NotContains(t, ms, "secret")
	// Topological order: AddressSchema must be declared before UserSchema.
	assert.Less(t, strings.Index(ms, "export const AddressSchema"), strings.Index(ms, "export const UserSchema"))

	// Verify app/http/requests/index.ts
	reqTS, err := os.ReadFile(filepath.Join(schemasOutDir, "app", "http", "requests", "index.ts"))
	require.NoError(t, err)
	rs := string(reqTS)
	assert.Contains(t, rs, "import { StatusSchema } from '../../models'")
	assert.Contains(t, rs, "export const ValidationItemSchema = /*#__PURE__*/ z.object({")
	assert.Contains(t, rs, "export const CreateUserRequestSchema = /*#__PURE__*/ z.object({")
	assert.Contains(t, rs, "name: z.string().min(2).max(50),")
	assert.Contains(t, rs, "email: z.string().email(),")
	assert.Contains(t, rs, "website: z.string().url().optional(),")
	assert.Contains(t, rs, "role: z.enum(['admin', 'editor', 'viewer']),")
	assert.Contains(t, rs, "age: z.number().int().min(18).max(120),")
	assert.Contains(t, rs, "nickname: z.string().max(30).nullable().optional(),")
	assert.Contains(t, rs, "tags: z.array(z.string().min(1)).optional(),")
	assert.Contains(t, rs, "scores: z.array(z.number().int()).optional(),")
	assert.Contains(t, rs, "items: z.array((ValidationItemSchema as z.ZodObject<any>).extend({")
	assert.Contains(t, rs, "name: z.string().min(1).optional(),")
	assert.Contains(t, rs, "code: z.string().regex(new RegExp('^\\\\d{4,6}$')),")
	assert.Contains(t, rs, "optional: z.string().optional(),")
	assert.Contains(t, rs, "confirm: z.string().min(1),")

	// Verify TypeScript syntax & strict types with a minimal zod declaration stub.
	if tscPath, err := exec.LookPath("tsc"); err == nil {
		stubDir := filepath.Join(projectRoot, "node_modules", "zod")
		zodStub := `export interface ZodTypeAny {
  optional(): ZodTypeAny;
  nullable(): ZodTypeAny;
  min(n: number): ZodTypeAny;
  max(n: number): ZodTypeAny;
  length(n: number): ZodTypeAny;
  int(): ZodTypeAny;
  nonnegative(): ZodTypeAny;
  gt(n: number): ZodTypeAny;
  gte(n: number): ZodTypeAny;
  lt(n: number): ZodTypeAny;
  lte(n: number): ZodTypeAny;
  email(): ZodTypeAny;
  url(): ZodTypeAny;
  uuid(): ZodTypeAny;
  ip(opts?: { version?: string }): ZodTypeAny;
  startsWith(s: string): ZodTypeAny;
  endsWith(s: string): ZodTypeAny;
  regex(r: RegExp): ZodTypeAny;
  refine(fn: (v: any) => boolean): ZodTypeAny;
  extend(shape: Record<string, ZodTypeAny>): ZodObject;
}
export interface ZodObject<T = any> extends ZodTypeAny {
  shape: T;
}
export declare namespace z {
  export type ZodObject<T = any> = import('./index').ZodObject<T>;
}
export declare const z: {
  string(): ZodTypeAny;
  number(): ZodTypeAny;
  boolean(): ZodTypeAny;
  unknown(): ZodTypeAny;
  literal(v: string | number | boolean): ZodTypeAny;
  enum(values: readonly [string, ...string[]]): ZodTypeAny;
  array(t: ZodTypeAny): ZodTypeAny;
  record(k: ZodTypeAny, v: ZodTypeAny): ZodTypeAny;
  union(types: readonly [ZodTypeAny, ZodTypeAny, ...ZodTypeAny[]]): ZodTypeAny;
  object(shape: Record<string, ZodTypeAny>): ZodObject;
  instanceof(cls: any): ZodTypeAny;
};
`
		require.NoError(t, target.WriteFileWithDirs(filepath.Join(stubDir, "index.d.ts"), zodStub))

		cmd := exec.Command(
			tscPath,
			"--noEmit",
			"--strict",
			"--target", "ES2022",
			"--module", "ESNext",
			"--moduleResolution", "bundler",
			filepath.Join(schemasOutDir, "index.ts"),
		)
		cmd.Dir = projectRoot
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "tsc strict typecheck failed on generated schemas:\n%s", string(output))
	}
}

func TestWayfinderSkipSchemasAndIndependentScan(t *testing.T) {
	projectRoot := t.TempDir()
	origWD, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(projectRoot))
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	modelCode := `package models

type Post struct {
	ID    uint   ` + "`json:\"id\"`" + `
	Title string ` + "`json:\"title\"`" + `
}
`
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "models", "post.go"), modelCode))

	outDir := filepath.Join(projectRoot, "resources", "wayfinder", "ts")
	gen := New()
	shared := &target.SharedContext{
		RootDir:      projectRoot,
		ModulePrefix: "goravel",
	}

	// 1. SkipSchemas omits schemas/
	res, err := gen.Generate(shared, target.TargetOptions{
		Target:      contracts.TargetTypeScript,
		Path:        outDir,
		SkipSchemas: true,
	})
	require.NoError(t, err)
	assert.Equal(t, 0, res.SchemasCount)
	assert.NoDirExists(t, filepath.Join(outDir, "schemas"))

	// 2. SkipTypes still scans and generates schemas/
	res2, err := gen.Generate(shared, target.TargetOptions{
		Target:    contracts.TargetTypeScript,
		Path:      outDir,
		SkipTypes: true,
	})
	require.NoError(t, err)
	assert.Equal(t, 0, res2.TypesCount)
	assert.Equal(t, 1, res2.SchemasCount)
	assert.FileExists(t, filepath.Join(outDir, "schemas", "app", "models", "index.ts"))
}

func TestGenerateSchemasDynamicRuleExpressions(t *testing.T) {
	root := t.TempDir()
	reqDir := filepath.Join(root, "app", "http", "requests")
	require.NoError(t, os.MkdirAll(reqDir, 0o755))

	reqSrc := `package requests

import (
	"fmt"
	"strings"
)

type CreateRefGeoCountryRequest struct {
	ContinentID string  ` + "`form:\"continent_id\" json:\"continent_id\"`" + `
	Name        string  ` + "`form:\"name\" json:\"name\"`" + `
	IsoCode     string  ` + "`form:\"iso_code\" json:\"iso_code\"`" + `
	PhoneCode   *string ` + "`form:\"phone_code\" json:\"phone_code\"`" + `
	RegionID    string  ` + "`form:\"region_id\" json:\"region_id\"`" + `
	Code        string  ` + "`form:\"code\" json:\"code\"`" + `
}

func (r *CreateRefGeoCountryRequest) Rules(ctx any) map[string]any {
	refGeoContinentsTable := "ref_geo_continents"
	refGeoCountriesTable := "ref_geo_countries"
	isoCodeRule := "required|string|min_len:2|max_len:10|unique:postgres." + refGeoCountriesTable + ",iso_code"
	return map[string]any{
		"continent_id": "required|uuid|exists:postgres." + refGeoContinentsTable + ",id",
		"name":         "required|string|min_len:2|max_len:255",
		"iso_code":     isoCodeRule,
		"phone_code":   "nullable|string|max_len:10",
		"region_id":    strings.Join([]string{"required", "uuid"}, "|"),
		"code":         fmt.Sprintf("required|string|min_len:2|max_len:8|unique:postgres.%s,code", refGeoCountriesTable),
	}
}
`
	require.NoError(t, os.WriteFile(filepath.Join(reqDir, "country_request.go"), []byte(reqSrc), 0o644))

	schemasDir := filepath.Join(root, "resources", "js", "schemas")
	typesDir := filepath.Join(root, "resources", "js", "types")

	files, count, err := generateSchemas(root, schemasDir, typesDir, "goravel", []string{"app/http/requests"}, nil)
	require.NoError(t, err)
	assert.Equal(t, 1, count)
	require.NotEmpty(t, files)

	raw, err := os.ReadFile(filepath.Join(schemasDir, "app", "http", "requests", "index.ts"))
	require.NoError(t, err)
	out := string(raw)

	assert.Contains(t, out, "continent_id: z.string().uuid(),")
	assert.Contains(t, out, "name: z.string().min(2).max(255),")
	assert.Contains(t, out, "iso_code: z.string().min(2).max(10),")
	assert.Contains(t, out, "phone_code: z.string().max(10).nullable().optional(),")
	assert.Contains(t, out, "region_id: z.string().uuid(),")
	assert.Contains(t, out, "code: z.string().min(2).max(8),")
}
