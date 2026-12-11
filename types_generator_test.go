package wayfinder

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
	require.NoError(t, writeFileWithDirs(filepath.Join(projectRoot, "app", "models", "user.go"), modelCode))

	// 2. Request file with form + json tags and cross-package reference to models.Status.
	requestCode := `package requests

import "github.com/acme/app/app/models"

type CreateUserRequest struct {
	Email  string        ` + "`form:\"email\" json:\"email\"`" + `
	Status models.Status ` + "`form:\"status\" json:\"status,omitempty\"`" + `
	Age    int           ` + "`form:\"age\"`" + `
}
`
	require.NoError(t, writeFileWithDirs(filepath.Join(projectRoot, "app", "http", "requests", "create_user_request.go"), requestCode))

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
	require.NoError(t, writeFileWithDirs(filepath.Join(projectRoot, "app", "http", "responses", "api_response.go"), responseCode))

	// 4. Module model with same name "User" to ensure namespace barrel avoids collisions.
	moduleModelCode := `package models

type User struct {
	ID   string ` + "`json:\"id\"`" + `
	Role string ` + "`json:\"role\"`" + `
}
`
	require.NoError(t, writeFileWithDirs(filepath.Join(projectRoot, "modules", "chat", "models", "user.go"), moduleModelCode))

	files, count, _, err := generateTypes(projectRoot, typesOutDir, "github.com/acme/app", DefaultTypePaths)
	require.NoError(t, err)
	assert.Equal(t, 7, count) // Status, JSONB, User, CreateUserRequest, APIResponse, UserResponse, chat.User
	assert.NotEmpty(t, files)

	// Verify app/models/index.ts
	modelsTS, err := os.ReadFile(filepath.Join(typesOutDir, "app", "models", "index.ts"))
	require.NoError(t, err)
	ms := string(modelsTS)
	assert.Contains(t, ms, "export type Status = 'draft' | 'published'")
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
