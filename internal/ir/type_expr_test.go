package ir

import (
	"go/parser"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveGoTypeExpr(t *testing.T) {
	modelsPkg := &ScannedPackage{
		RelDir:     "app/models",
		ImportPath: "example.com/app/app/models",
		Types: map[string]*ScannedType{
			"Post":   {Name: "Post", IsStruct: true},
			"Status": {Name: "Status"},
		},
		EnumValues: map[string][]string{
			"Status": {"'draft'", "'published'"},
		},
	}
	respPkg := &ScannedPackage{
		RelDir:     "app/http/responses",
		ImportPath: "example.com/app/app/http/responses",
		Types: map[string]*ScannedType{
			"Page": {Name: "Page", IsStruct: true},
		},
	}
	pkgsByImport := map[string]*ScannedPackage{
		modelsPkg.ImportPath: modelsPkg,
		respPkg.ImportPath:   respPkg,
	}
	fileImports := map[string]string{
		"models":    modelsPkg.ImportPath,
		"responses": respPkg.ImportPath,
		"time":      "time",
		"carbon":    "github.com/goravel/framework/support/carbon",
	}

	parseExpr := func(src string) *TypeExpr {
		e, err := parser.ParseExpr(src)
		require.NoError(t, err)
		return ResolveGoTypeExpr(e, fileImports, pkgsByImport, modelsPkg, map[string]bool{"T": true})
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
