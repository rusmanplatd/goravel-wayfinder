package wayfinder

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveModuleDirAndExpandPattern(t *testing.T) {
	extModDir := t.TempDir()
	require.NoError(t, writeFileWithDirs(filepath.Join(extModDir, "models", "invoice.go"), "package models\ntype Invoice struct{}\n"))
	require.NoError(t, writeFileWithDirs(filepath.Join(extModDir, "http", "requests", "create.go"), "package requests\ntype CreateInvoice struct{}\n"))
	require.NoError(t, writeFileWithDirs(filepath.Join(extModDir, "testdata", "ignored.go"), "package testdata\ntype Ignored struct{}\n"))

	modules := map[string]string{
		"github.com/acme/billing":    extModDir,
		"github.com/acme/billing/v2": filepath.Join(extModDir, "v2"),
	}

	// Longest-prefix match
	mp, md, sub, ok := resolveModuleDir("github.com/acme/billing/v2/models", modules)
	assert.True(t, ok)
	assert.Equal(t, "github.com/acme/billing/v2", mp)
	assert.Equal(t, filepath.Join(extModDir, "v2"), md)
	assert.Equal(t, "models", sub)

	// Exact module package path
	exact := expandModulePattern("github.com/acme/billing/models", modules)
	require.Len(t, exact, 1)
	assert.Equal(t, "github.com/acme/billing/models", exact[0].importPath)
	assert.Equal(t, filepath.Join(extModDir, "models"), exact[0].absDir)

	// Glob pattern
	globbed := expandModulePattern("github.com/acme/billing/http/*", modules)
	require.Len(t, globbed, 1)
	assert.Equal(t, "github.com/acme/billing/http/requests", globbed[0].importPath)

	// Recursive "/..." skips testdata
	rec := expandModulePattern("github.com/acme/billing/...", modules)
	var paths []string
	for _, d := range rec {
		paths = append(paths, d.importPath)
	}
	assert.Contains(t, paths, "github.com/acme/billing/models")
	assert.Contains(t, paths, "github.com/acme/billing/http/requests")
	assert.NotContains(t, paths, "github.com/acme/billing/testdata")
}

func TestGenerateTypesAndSchemasFromExternalGoravelPackage(t *testing.T) {
	baseDir := t.TempDir()
	appDir := filepath.Join(baseDir, "app")
	extDir := filepath.Join(baseDir, "goravel-billing")

	// External Goravel package module
	require.NoError(t, writeFileWithDirs(filepath.Join(extDir, "go.mod"), "module github.com/acme/goravel-billing\n\ngo 1.24\n"))
	require.NoError(t, writeFileWithDirs(filepath.Join(extDir, "models", "invoice.go"), `package models

type Invoice struct {
	ID     uint   `+"`json:\"id\"`"+`
	Amount int    `+"`json:\"amount\"`"+`
}
`))
	require.NoError(t, writeFileWithDirs(filepath.Join(extDir, "http", "requests", "create_invoice.go"), `package requests

type CreateInvoice struct {
	Amount int `+"`form:\"amount\" json:\"amount\"`"+`
}

func (r *CreateInvoice) Rules(ctx any) map[string]any {
	return map[string]any{
		"amount": "required|int|min:1",
	}
}
`))
	require.NoError(t, writeFileWithDirs(filepath.Join(extDir, "http", "controllers", "invoice_controller.go"), `package controllers

import (
	"github.com/acme/goravel-billing/http/requests"
	"github.com/acme/goravel-billing/models"
)

type InvoiceController struct{}

func (c *InvoiceController) Store(ctx any) any {
	var req requests.CreateInvoice
	_ = ctx
	var inv models.Invoice
	_ = req
	return inv
}
`))

	// Main app module requiring the external package via replace directive
	require.NoError(t, writeFileWithDirs(filepath.Join(appDir, "go.mod"), `module github.com/acme/mainapp

go 1.24

require github.com/acme/goravel-billing v0.0.0

replace github.com/acme/goravel-billing => ../goravel-billing
`))
	require.NoError(t, writeFileWithDirs(filepath.Join(appDir, "app", "http", "requests", "checkout.go"), `package requests

import "github.com/acme/goravel-billing/models"

type CheckoutRequest struct {
	Invoice models.Invoice `+"`form:\"invoice\" json:\"invoice\"`"+`
}

func (r *CheckoutRequest) Rules(ctx any) map[string]any {
	return map[string]any{
		"invoice": "required",
	}
}
`))

	typesDir := filepath.Join(appDir, "resources", "js", "types")
	schemasDir := filepath.Join(appDir, "resources", "js", "schemas")
	typePaths := []string{
		"app/http/requests",
		"github.com/acme/goravel-billing/models",
		"github.com/acme/goravel-billing/http/requests",
	}

	_, typesCount, pkgsByImport, err := generateTypes(appDir, typesDir, "github.com/acme/mainapp", typePaths)
	require.NoError(t, err)
	assert.Equal(t, 3, typesCount)

	// Cross-package import from app request to external package model in types/
	checkoutTS, err := os.ReadFile(filepath.Join(typesDir, "app", "http", "requests", "index.ts"))
	require.NoError(t, err)
	assert.Contains(t, string(checkoutTS), "import type { Invoice } from '../../../github.com/acme/goravel-billing/models'")

	_, schemasCount, err := generateSchemas(appDir, schemasDir, typesDir, "github.com/acme/mainapp", typePaths, pkgsByImport)
	require.NoError(t, err)
	assert.Equal(t, 3, schemasCount)

	// External FormRequest schema generated with rules
	extReqSchema, err := os.ReadFile(filepath.Join(schemasDir, "github.com", "acme", "goravel-billing", "http", "requests", "index.ts"))
	require.NoError(t, err)
	assert.Contains(t, string(extReqSchema), "export const CreateInvoiceSchema = /*#__PURE__*/ z.object({")
	assert.Contains(t, string(extReqSchema), "amount: z.number().int().min(1),")

	// Cross-package schema import from app request to external package model
	checkoutSchema, err := os.ReadFile(filepath.Join(schemasDir, "app", "http", "requests", "index.ts"))
	require.NoError(t, err)
	assert.Contains(t, string(checkoutSchema), "import { InvoiceSchema } from '../../../github.com/acme/goravel-billing/models'")

	// External controller request type inference
	routes := []*Route{
		{
			Methods: []string{"post"},
			Handler: &ParsedHandler{
				PackagePath:    "github.com/acme/goravel-billing/http/controllers",
				Controller:     "InvoiceController",
				OriginalMethod: "Store",
				Method:         "store",
			},
		},
	}
	resolveEndpointTypes(appDir, routes, pkgsByImport)
	require.NotNil(t, routes[0].RequestType)
	require.Len(t, routes[0].RequestType.Parts, 1)
	assert.Equal(t, "CreateInvoice", routes[0].RequestType.Parts[0].TypeName)
}
