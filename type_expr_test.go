package wayfinder

import (
	"go/parser"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveGoTypeExpr(t *testing.T) {
	modelsPkg := &scannedPackage{
		relDir:     "app/models",
		importPath: "example.com/app/app/models",
		types: map[string]*scannedType{
			"Post":   {name: "Post", isStruct: true},
			"Status": {name: "Status"},
		},
		enumValues: map[string][]string{
			"Status": {"'draft'", "'published'"},
		},
	}
	respPkg := &scannedPackage{
		relDir:     "app/http/responses",
		importPath: "example.com/app/app/http/responses",
		types: map[string]*scannedType{
			"Page": {name: "Page", isStruct: true},
		},
	}
	pkgsByImport := map[string]*scannedPackage{
		modelsPkg.importPath: modelsPkg,
		respPkg.importPath:   respPkg,
	}
	fileImports := map[string]string{
		"models":    modelsPkg.importPath,
		"responses": respPkg.importPath,
		"time":      "time",
		"carbon":    "github.com/goravel/framework/support/carbon",
	}

	parseExpr := func(src string) *TypeExpr {
		e, err := parser.ParseExpr(src)
		require.NoError(t, err)
		return resolveGoTypeExpr(e, fileImports, pkgsByImport, modelsPkg, map[string]bool{"T": true})
	}

	assert.Equal(t, TypeKindString, parseExpr("string").Kind)
	assert.Equal(t, TypeKindInt, parseExpr("uint64").Kind)
	assert.Equal(t, TypeKindDouble, parseExpr("float64").Kind)
	assert.Equal(t, TypeKindBool, parseExpr("bool").Kind)
	assert.Equal(t, TypeKindDateTime, parseExpr("time.Time").Kind)
	assert.Equal(t, TypeKindDateTime, parseExpr("carbon.DateTime").Kind)

	ptrTime := parseExpr("*time.Time")
	require.Equal(t, TypeKindNullable, ptrTime.Kind)
	require.NotNil(t, ptrTime.Elem)
	assert.Equal(t, TypeKindDateTime, ptrTime.Elem.Kind)

	enumExpr := parseExpr("Status")
	assert.Equal(t, TypeKindNamed, enumExpr.Kind)
	assert.Equal(t, "Status", enumExpr.TypeName)
	assert.True(t, enumExpr.IsEnum)

	genericExpr := parseExpr("responses.Page[models.Post]")
	assert.Equal(t, TypeKindNamed, genericExpr.Kind)
	assert.Equal(t, "Page", genericExpr.TypeName)
	require.Len(t, genericExpr.TypeArgs, 1)
	assert.Equal(t, TypeKindNamed, genericExpr.TypeArgs[0].Kind)
	assert.Equal(t, "Post", genericExpr.TypeArgs[0].TypeName)

	listExpr := parseExpr("[]models.Post")
	assert.Equal(t, TypeKindList, listExpr.Kind)
	require.NotNil(t, listExpr.Elem)
	assert.Equal(t, "Post", listExpr.Elem.TypeName)

	mapExpr := parseExpr("map[string]int")
	assert.Equal(t, TypeKindMap, mapExpr.Kind)
	assert.Equal(t, TypeKindString, mapExpr.Key.Kind)
	assert.Equal(t, TypeKindInt, mapExpr.Value.Kind)

	tpExpr := parseExpr("T")
	assert.Equal(t, TypeKindTypeParam, tpExpr.Kind)
	assert.Equal(t, "T", tpExpr.TypeName)
}
