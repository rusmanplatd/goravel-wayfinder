package swift

import (
	"os"
	"path/filepath"
	"testing"

	contractshttp "github.com/goravel/framework/contracts/http"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
	"github.com/rusmanplatd/goravel-wayfinder/internal/targets/swiftshared"
)

func TestSwiftIdentifiersAndPackageManifest(t *testing.T) {
	assert.Equal(t, "authorName", swiftshared.ToCamelCase("author_name"))
	assert.Equal(t, "`default`", swiftshared.ToCamelCase("default"))
	assert.Equal(t, "`class`", swiftshared.ToCamelCase("class"))
	assert.Equal(t, "AcmeClient", swiftshared.DerivePackageName(target.TargetOptions{PackageName: "acme_client"}, "", ""))

	manifest := renderPackageSwift("AcmeClient", target.TargetOptions{
		Options: map[string]any{
			"swift_tools_version": "5.10",
			"ios_version":         ".v16",
			"macos_version":       ".v13",
		},
	})
	assert.Contains(t, manifest, "// swift-tools-version: 5.10")
	assert.Contains(t, manifest, `.iOS(.v16)`)
	assert.Contains(t, manifest, `.macOS(.v13)`)
	assert.Contains(t, manifest, `name: "AcmeClient"`)
}

func TestSwiftGenerateEndToEndAndCollisionDisambiguation(t *testing.T) {
	projectRoot := t.TempDir()

	// Two packages both defining User -> must be disambiguated in single Swift module.
	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "models", "post.go"), `package models

import "time"

type PostStatus string

const (
	PostStatusDraft     PostStatus = "draft"
	PostStatusPublished PostStatus = "published"
)

type User struct {
	ID   uint64 `+"`json:\"id\"`"+`
	Name string `+"`json:\"name\"`"+`
}

type Post struct {
	ID         uint64     `+"`json:\"id\"`"+`
	AuthorName string     `+"`json:\"author_name\"`"+`
	Status     PostStatus `+"`json:\"status\"`"+`
	CreatedAt  *time.Time `+"`json:\"created_at,omitempty\"`"+`
}
`))

	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "modules", "iam", "models", "user.go"), `package models

type User struct {
	ID    uint64 `+"`json:\"id\"`"+`
	Email string `+"`json:\"email\"`"+`
}
`))

	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "http", "requests", "store_post.go"), `package requests

type StorePostRequest struct {
	AuthorName string `+"`json:\"author_name\"`"+`
}
`))

	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "http", "responses", "page.go"), `package responses

type Page[T any] struct {
	Items []T `+"`json:\"items\"`"+`
	Total int `+"`json:\"total\"`"+`
}
`))

	require.NoError(t, target.WriteFileWithDirs(filepath.Join(projectRoot, "app", "http", "controllers", "post_controller.go"), `package controllers

import (
	"github.com/acme/app/app/http/requests"
	"github.com/acme/app/app/http/responses"
	"github.com/acme/app/app/models"
)

type PostController struct{}

func (c *PostController) Index(ctx any) any {
	var page responses.Page[models.Post]
	return ctx.Response().Success().Json(page)
}

func (c *PostController) Show(ctx any) any {
	var post models.Post
	return ctx.Response().Success().Json(post)
}

func (c *PostController) Store(ctx any) any {
	var req requests.StorePostRequest
	_ = ctx.Request().ValidateRequest(&req)
	var post models.Post
	return ctx.Response().Json(201, post)
}
`))

	infos := []contractshttp.Info{
		{Method: "GET|HEAD", Path: "/posts", Name: "posts.index", Handler: "github.com/acme/app/app/http/controllers.(*PostController).Index-fm"},
		{Method: "GET|HEAD", Path: "/posts/{id}", Name: "posts.show", Handler: "github.com/acme/app/app/http/controllers.(*PostController).Show-fm"},
		{Method: "POST", Path: "/posts", Name: "posts.store", Handler: "github.com/acme/app/app/http/controllers.(*PostController).Store-fm"},
	}

	routes := ir.NormalizeRoutes(infos, "github.com/acme/app", nil, nil)
	pkgs, byImport, err := ir.ScanGoPackages(projectRoot, "github.com/acme/app", nil)
	require.NoError(t, err)
	ir.ResolveEndpointTypes(projectRoot, routes, byImport)

	outDir := filepath.Join(projectRoot, "resources", "wayfinder", "swift")
	res, err := New().Generate(&target.SharedContext{
		RootDir:      projectRoot,
		ModulePrefix: "github.com/acme/app",
		Routes:       routes,
		ScannedPkgs:  pkgs,
		PkgsByImport: byImport,
	}, target.TargetOptions{
		Target:      contracts.TargetSwift,
		Path:        outDir,
		PackageName: "AcmeClient",
	})
	require.NoError(t, err)
	assert.Equal(t, contracts.TargetSwift, res.Target)
	assert.Equal(t, 3, res.ActionsCount)
	assert.Equal(t, 3, res.RoutesCount)
	assert.Equal(t, 6, res.TypesCount)

	// Manifest & Runtimes
	assert.FileExists(t, filepath.Join(outDir, "Package.swift"))
	wfBytes, err := os.ReadFile(filepath.Join(outDir, "Sources", "AcmeClient", "Wayfinder", "Wayfinder.swift"))
	require.NoError(t, err)
	assert.Contains(t, string(wfBytes), "public struct WayfinderHTTPError: Error, Sendable, Equatable")
	assert.Contains(t, string(wfBytes), "public enum AnyCodable: Codable, Sendable, Equatable")

	clientBytes, err := os.ReadFile(filepath.Join(outDir, "Sources", "AcmeClient", "Wayfinder", "WayfinderClient.swift"))
	require.NoError(t, err)
	assert.Contains(t, string(clientBytes), "public final class WayfinderClient: @unchecked Sendable")
	assert.Contains(t, string(clientBytes), "ISO8601DateFormatter")

	// Models & Disambiguated User
	modelsBytes, err := os.ReadFile(filepath.Join(outDir, "Sources", "AcmeClient", "Types", "App", "Models", "ModelsTypes.swift"))
	require.NoError(t, err)
	modelsSrc := string(modelsBytes)
	assert.Contains(t, modelsSrc, "public struct ModelsUser: Codable, Sendable, Equatable {")
	assert.Contains(t, modelsSrc, "public struct Post: Codable, Sendable, Equatable {")
	assert.Contains(t, modelsSrc, "public let authorName: String")
	assert.Contains(t, modelsSrc, "public let createdAt: Date?")
	assert.Contains(t, modelsSrc, `case authorName = "author_name"`)
	assert.Contains(t, modelsSrc, `case createdAt = "created_at"`)
	assert.Contains(t, modelsSrc, "public enum PostStatus: String, Codable, Sendable, Equatable, CaseIterable {")

	iamBytes, err := os.ReadFile(filepath.Join(outDir, "Sources", "AcmeClient", "Types", "Modules", "Iam", "Models", "ModelsTypes.swift"))
	require.NoError(t, err)
	assert.Contains(t, string(iamBytes), "public struct ModulesIamModelsUser: Codable, Sendable, Equatable {")

	// Generic struct
	respBytes, err := os.ReadFile(filepath.Join(outDir, "Sources", "AcmeClient", "Types", "App", "Http", "Responses", "ResponsesTypes.swift"))
	require.NoError(t, err)
	assert.Contains(t, string(respBytes), "public struct Page<T: Codable & Sendable & Equatable>: Codable, Sendable, Equatable {")

	// Controller action namespace
	ctrlBytes, err := os.ReadFile(filepath.Join(outDir, "Sources", "AcmeClient", "Actions", "App", "Http", "Controllers", "PostController.swift"))
	require.NoError(t, err)
	ctrlSrc := string(ctrlBytes)
	assert.Contains(t, ctrlSrc, "public enum PostController {")
	assert.Contains(t, ctrlSrc, "public static let show = ShowEndpoint()")
	assert.Contains(t, ctrlSrc, ") async throws -> Post {")
	assert.Contains(t, ctrlSrc, "body: StorePostRequest,")
	assert.Contains(t, ctrlSrc, ") async throws -> Page<Post> {")

	// Named routes
	assert.FileExists(t, filepath.Join(outDir, "Sources", "AcmeClient", "Routes", "Posts", "PostsRoutes.swift"))
}
