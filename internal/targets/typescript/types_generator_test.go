package typescript

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

func TestGenerateTypesEndToEnd(t *testing.T) {
	projectRoot := t.TempDir()
	typesOutDir := filepath.Join(projectRoot, "resources", "js", "types")

	// 1. Model file with embedded orm.Model, orm.SoftDeletes, uuid, carbon, jsonb, pointer fields, enums.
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

type JSONB map[string]any

type User struct {
	orm.Model
	orm.SoftDeletes
	UUID      uuid.UUID       ` + "`json:\"uuid\"`" + `
	Email     string          ` + "`json:\"email\"`" + `
	Bio       *string         ` + "`json:\"bio,omitempty\"`" + `
	Password  string          ` + "`json:\"-\"`" + `
	Tags      pq.StringArray  ` + "`json:\"tags\"`" + `
	Meta      JSONB           ` + "`json:\"meta,omitempty\"`" + `
	Status    Status          ` + "`json:\"status\"`" + `
	LastLogin *carbon.DateTime ` + "`json:\"last_login,omitempty\"`" + `
	secret    string
}
`
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "models", "user.go"), modelCode))

	// 2. Request file with form + json tags and cross-package reference to models.Status.
	requestCode := `package requests

import "github.com/acme/app/app/models"

type CreateUserRequest struct {
	Email  string        ` + "`form:\"email\" json:\"email\"`" + `
	Status models.Status ` + "`form:\"status\" json:\"status,omitempty\"`" + `
	Age    int           ` + "`form:\"age\"`" + `
}
`
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "http", "requests", "create_user_request.go"), requestCode))

	// 3. Response file with generics, time.Time, and cross-package model reference.
	responseCode := `package responses

import (
	"time"
	"github.com/acme/app/app/models"
)

type APIResponse[T any] struct {
	Status    string    ` + "`json:\"status\"`" + `
	Data      T         ` + "`json:\"data,omitempty\"`" + `
	Timestamp time.Time ` + "`json:\"timestamp\"`" + `
}

type UserResponse struct {
	User *models.User ` + "`json:\"user\"`" + `
}
`
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "http", "responses", "api_response.go"), responseCode))

	// 4. Module model with same name "User" to ensure namespace barrel avoids collisions.
	moduleModelCode := `package models

type User struct {
	ID   string ` + "`json:\"id\"`" + `
	Role string ` + "`json:\"role\"`" + `
}
`
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "modules", "chat", "models", "user.go"), moduleModelCode))

	files, count, _, err := generateTypes(projectRoot, typesOutDir, "github.com/acme/app", ir.DefaultTypePaths)
	require.NoError(t, err)
	assert.Equal(t, 7, count) // Status, JSONB, User, CreateUserRequest, APIResponse, UserResponse, chat.User
	assert.NotEmpty(t, files)

	// Verify app/models/index.ts
	modelsTS, err := os.ReadFile(filepath.Join(typesOutDir, "app", "models", "index.ts"))
	require.NoError(t, err)
	ms := string(modelsTS)
	assert.Contains(t, ms, "export type Status = 'draft' | 'published'")
	assert.Contains(t, ms, "export const StatusDraft = 'draft' as const")
	assert.Contains(t, ms, "export const StatusPublished = 'published' as const")
	assert.Contains(t, ms, "export type JSONB = Record<string, unknown>")
	assert.Contains(t, ms, "export interface User {")
	assert.Contains(t, ms, "id: number")
	assert.Contains(t, ms, "deleted_at?: string | null")
	assert.Contains(t, ms, "uuid: string")
	assert.Contains(t, ms, "bio?: string | null")
	assert.Contains(t, ms, "tags: string[]")
	assert.Contains(t, ms, "last_login?: string | null")
	assert.NotContains(t, ms, "Password")
	assert.NotContains(t, ms, "secret")

	// Verify cross-package imports in responses/index.ts
	respTS, err := os.ReadFile(filepath.Join(typesOutDir, "app", "http", "responses", "index.ts"))
	require.NoError(t, err)
	rs := string(respTS)
	assert.Contains(t, rs, "import type { User } from '../../models'")
	assert.Contains(t, rs, "export interface APIResponse<T = unknown> {")
	assert.Contains(t, rs, "user: User | null")

	// Verify strict TypeScript compilation across all generated type files.
	if tscPath, err := exec.LookPath("tsc"); err == nil {
		cmd := exec.Command(
			tscPath,
			"--noEmit",
			"--strict",
			"--target", "ES2022",
			"--module", "ESNext",
			"--moduleResolution", "bundler",
			filepath.Join(typesOutDir, "index.ts"),
		)
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "tsc strict typecheck failed on generated types:\n%s", string(output))
	}
}

func TestGenerateTypesExportsConstants(t *testing.T) {
	projectRoot := t.TempDir()
	typesOutDir := filepath.Join(projectRoot, "resources", "js", "types")

	// 1. Package with typed enums, untyped constants, iota, type conversions, and unexported helper const.
	constantsCode := `package models

const internalPrefix = "app_"

const (
	TenantGlobal = "01a093f4-0000-7000-0000-000000000000"
	AppCodePusat = internalPrefix + "pusat"
	DefaultLimit = 25
	DefaultRate  = 1.5
	FeatureOn    = true
	NegativeNum  = -10
)

type ApprovalStatus int

const (
	StatusNew ApprovalStatus = (iota + 1) * 100
	StatusDraft
	StatusSubmitted
)

type OriginalTableName string

const (
	OrganizationOriginalTableName OriginalTableName = "organizations"
	RoleOriginalTableName         OriginalTableName = "sys_roles"
)

type ApproverType string

const (
	ApproverType__Organization ApproverType = ApproverType(OrganizationOriginalTableName)
	ApproverType__Role         ApproverType = ApproverType(RoleOriginalTableName)
)
`
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "models", "constants.go"), constantsCode))

	// 2. Package with ONLY constants and no type declarations.
	onlyConstsCode := `package constants

const (
	FlagRead  = 1 << iota
	FlagWrite
	FlagAdmin
)

const AppName = "Goravel"
`
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "constants", "flags.go"), onlyConstsCode))

	typePaths := []string{"app/models", "app/constants"}
	files, count, _, err := generateTypes(projectRoot, typesOutDir, "github.com/acme/app", typePaths)
	require.NoError(t, err)
	assert.Equal(t, 3, count) // ApprovalStatus, OriginalTableName, ApproverType
	assert.NotEmpty(t, files)

	modelsTSBytes, err := os.ReadFile(filepath.Join(typesOutDir, "app", "models", "index.ts"))
	require.NoError(t, err)
	ms := string(modelsTSBytes)

	// Enum union types including resolved type-conversion constants.
	assert.Contains(t, ms, "export type ApprovalStatus = 100 | 200 | 300")
	assert.Contains(t, ms, "export type ApproverType = 'organizations' | 'sys_roles'")
	assert.Contains(t, ms, "export type OriginalTableName = 'organizations' | 'sys_roles'")

	// Exported constants.
	assert.Contains(t, ms, "export const TenantGlobal = '01a093f4-0000-7000-0000-000000000000' as const")
	assert.Contains(t, ms, "export const AppCodePusat = 'app_pusat' as const")
	assert.Contains(t, ms, "export const DefaultLimit = 25 as const")
	assert.Contains(t, ms, "export const DefaultRate = 1.5 as const")
	assert.Contains(t, ms, "export const FeatureOn = true as const")
	assert.Contains(t, ms, "export const NegativeNum = -10 as const")
	assert.Contains(t, ms, "export const StatusNew = 100 as const")
	assert.Contains(t, ms, "export const StatusDraft = 200 as const")
	assert.Contains(t, ms, "export const StatusSubmitted = 300 as const")
	assert.Contains(t, ms, "export const ApproverType__Organization = 'organizations' as const")
	assert.Contains(t, ms, "export const ApproverType__Role = 'sys_roles' as const")
	assert.NotContains(t, ms, "internalPrefix")

	// Constants-only package is also emitted.
	constsTSBytes, err := os.ReadFile(filepath.Join(typesOutDir, "app", "constants", "index.ts"))
	require.NoError(t, err)
	cs := string(constsTSBytes)
	assert.Contains(t, cs, "export const AppName = 'Goravel' as const")
	assert.Contains(t, cs, "export const FlagRead = 1 as const")
	assert.Contains(t, cs, "export const FlagWrite = 2 as const")
	assert.Contains(t, cs, "export const FlagAdmin = 4 as const")

	// Barrel index re-exports both packages.
	barrelBytes, err := os.ReadFile(filepath.Join(typesOutDir, "app", "index.ts"))
	require.NoError(t, err)
	bs := string(barrelBytes)
	assert.Contains(t, bs, "export * as constants from './constants'")
	assert.Contains(t, bs, "export * as models from './models'")

	if tscPath, err := exec.LookPath("tsc"); err == nil {
		cmd := exec.Command(
			tscPath,
			"--noEmit",
			"--strict",
			"--target", "ES2022",
			"--module", "ESNext",
			"--moduleResolution", "bundler",
			filepath.Join(typesOutDir, "index.ts"),
		)
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "tsc strict typecheck failed on generated constants:\n%s", string(output))
	}
}

func TestGenerateTypesExportsVarsAndPureFunctions(t *testing.T) {
	projectRoot := t.TempDir()
	typesOutDir := filepath.Join(projectRoot, "resources", "js", "types")

	code := `package models

import (
	"context"
	"os"
	"slices"
	"strings"
)

type DbSchemaType string

const (
	DbSchemaPusat      DbSchemaType = "pusat"
	DbSchemaIamApp     DbSchemaType = "iam_app"
	DbSchemaStorageApp DbSchemaType = "storage_app"
)

type OriginalTableName string

const (
	OrganizationOriginalTableName OriginalTableName = "organizations"
	SysRoleOriginalTableName      OriginalTableName = "sys_roles"
)

var AVAILABLE_SCHEMAS = []DbSchemaType{
	DbSchemaPusat,
	DbSchemaIamApp,
	DbSchemaStorageApp,
}

var ORIGINAL_TABLE_NAMES = map[string]OriginalTableName{
	"Organization": OrganizationOriginalTableName,
	"SysRole":      SysRoleOriginalTableName,
}

var VALID_MODEL_TYPES = []string{
	string(OrganizationOriginalTableName),
	string(SysRoleOriginalTableName),
}

// Impure var should be skipped.
var RuntimeEnv = os.Getenv("APP_ENV")

func GetSchemaWithTenant(schema DbSchemaType, tenantId *string) string {
	if schema == DbSchemaPusat {
		return string(schema)
	}
	if tenantId == nil {
		return string(schema)
	}
	id := strings.TrimSpace(*tenantId)
	if id == "" {
		return string(schema)
	}
	sanitized := strings.ReplaceAll(id, "-", "_")
	return string(schema) + "__" + sanitized
}

func GetStorageBucketWithTenant(schema string, tenantId *string) string {
	if tenantId == nil {
		return schema
	}
	id := strings.TrimSpace(*tenantId)
	if id == "" {
		return schema
	}
	sanitized := strings.ReplaceAll(id, "-", "_")
	return schema + "__" + sanitized
}

func IsValidModelType(value any) bool {
	s, ok := value.(string)
	if !ok {
		return false
	}
	return slices.Contains(VALID_MODEL_TYPES, s)
}

func GetValidDbSchemas() []string {
	return []string{
		string(DbSchemaPusat),
		string(DbSchemaIamApp),
		string(DbSchemaStorageApp),
	}
}

func IsValidDbSchema(schema string) bool {
	return slices.Contains(GetValidDbSchemas(), schema)
}

// wayfinder:ignore
func IgnoredHelper(s string) string {
	return s
}

// Impure function using context.Context should be skipped.
func ImpureFunc(ctx context.Context) string {
	return os.Getenv("TENANT_ID")
}
`
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "models", "constants.go"), code))

	files, _, _, err := generateTypes(projectRoot, typesOutDir, "github.com/acme/app", []string{"app/models"})
	require.NoError(t, err)
	assert.NotEmpty(t, files)

	modelsTSBytes, err := os.ReadFile(filepath.Join(typesOutDir, "app", "models", "index.ts"))
	require.NoError(t, err)
	ms := string(modelsTSBytes)

	// Exported vars (slices & maps)
	assert.Contains(t, ms, "export const AVAILABLE_SCHEMAS = [\n    'pusat',\n    'iam_app',\n    'storage_app',\n] as const")
	assert.Contains(t, ms, "export const ORIGINAL_TABLE_NAMES = {\n    Organization: 'organizations',\n    SysRole: 'sys_roles',\n} as const")
	assert.Contains(t, ms, "export const VALID_MODEL_TYPES = [\n    'organizations',\n    'sys_roles',\n] as const")
	assert.NotContains(t, ms, "RuntimeEnv")

	// Exported pure functions
	assert.Contains(t, ms, "export function GetSchemaWithTenant(schema: DbSchemaType, tenantId?: string | null): string {")
	assert.Contains(t, ms, "if (schema === DbSchemaPusat) {")
	assert.Contains(t, ms, "if (tenantId == null) {")
	assert.Contains(t, ms, "const id = tenantId.trim()")
	assert.Contains(t, ms, "const sanitized = id.replaceAll('-', '_')")
	assert.Contains(t, ms, "return schema + '__' + sanitized")

	assert.Contains(t, ms, "export function GetStorageBucketWithTenant(schema: string, tenantId?: string | null): string {")
	assert.Contains(t, ms, "export function IsValidModelType(value: unknown): boolean {")
	assert.Contains(t, ms, "if (typeof value !== 'string') {")
	assert.Contains(t, ms, "return (VALID_MODEL_TYPES as readonly unknown[]).includes(s)")

	assert.Contains(t, ms, "export function GetValidDbSchemas(): string[] {")
	assert.Contains(t, ms, "export function IsValidDbSchema(schema: string): boolean {")
	assert.Contains(t, ms, "return (GetValidDbSchemas() as readonly unknown[]).includes(schema)")

	// Ignored and impure functions are skipped
	assert.NotContains(t, ms, "IgnoredHelper")
	assert.NotContains(t, ms, "ImpureFunc")

	if tscPath, err := exec.LookPath("tsc"); err == nil {
		cmd := exec.Command(
			tscPath,
			"--noEmit",
			"--strict",
			"--target", "ES2022",
			"--module", "ESNext",
			"--moduleResolution", "bundler",
			filepath.Join(typesOutDir, "index.ts"),
		)
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "tsc strict typecheck failed on generated vars & functions:\n%s", string(output))
	}
}
