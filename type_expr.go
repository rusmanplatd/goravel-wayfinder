package wayfinder

import "go/ast"

// TypeExprKind identifies the category of a language-agnostic resolved Go type.
type TypeExprKind int

const (
	TypeKindAny TypeExprKind = iota
	TypeKindString
	TypeKindInt
	TypeKindDouble
	TypeKindBool
	TypeKindDateTime
	TypeKindFile
	TypeKindList
	TypeKindMap
	TypeKindNamed
	TypeKindTypeParam
	TypeKindNullable
)

// TypeExpr is a language-agnostic intermediate representation of a resolved Go type
// shared by TypeScript and Dart code generators.
type TypeExpr struct {
	Kind          TypeExprKind
	PkgImportPath string      // Go package import path for TypeKindNamed
	TypeName      string      // Type or type-parameter name
	IsEnum        bool        // True when TypeKindNamed refers to a scanned enum
	Elem          *TypeExpr   // Element type for TypeKindList or inner type for TypeKindNullable
	Key           *TypeExpr   // Key type for TypeKindMap
	Value         *TypeExpr   // Value type for TypeKindMap
	TypeArgs      []*TypeExpr // Generic type arguments for TypeKindNamed
}

// Nullable wraps inner in TypeKindNullable unless it is already nullable or Any.
func nullableTypeExpr(inner *TypeExpr) *TypeExpr {
	if inner == nil {
		return &TypeExpr{Kind: TypeKindAny}
	}
	if inner.Kind == TypeKindNullable || inner.Kind == TypeKindAny {
		return inner
	}
	return &TypeExpr{Kind: TypeKindNullable, Elem: inner}
}

// resolveGoTypeExpr converts a Go AST type expression into a language-agnostic TypeExpr.
// When localPkg is non-nil, unqualified identifiers matching localPkg.types resolve to TypeKindNamed.
func resolveGoTypeExpr(
	expr ast.Expr,
	fileImports map[string]string,
	pkgsByImport map[string]*scannedPackage,
	localPkg *scannedPackage,
	typeParams map[string]bool,
) *TypeExpr {
	if expr == nil {
		return &TypeExpr{Kind: TypeKindAny}
	}

	switch t := expr.(type) {
	case *ast.ParenExpr:
		return resolveGoTypeExpr(t.X, fileImports, pkgsByImport, localPkg, typeParams)

	case *ast.StarExpr:
		return nullableTypeExpr(resolveGoTypeExpr(t.X, fileImports, pkgsByImport, localPkg, typeParams))

	case *ast.Ident:
		return resolveGoIdentTypeExpr(t.Name, localPkg, typeParams)

	case *ast.ArrayType:
		// []byte serializes as base64 string in Go encoding/json.
		if ident, ok := t.Elt.(*ast.Ident); ok && ident.Name == "byte" && t.Len == nil {
			return &TypeExpr{Kind: TypeKindString}
		}
		return &TypeExpr{
			Kind: TypeKindList,
			Elem: resolveGoTypeExpr(t.Elt, fileImports, pkgsByImport, localPkg, typeParams),
		}

	case *ast.MapType:
		k := resolveGoTypeExpr(t.Key, fileImports, pkgsByImport, localPkg, typeParams)
		if k.Kind != TypeKindString && k.Kind != TypeKindInt {
			k = &TypeExpr{Kind: TypeKindString}
		}
		return &TypeExpr{
			Kind:  TypeKindMap,
			Key:   k,
			Value: resolveGoTypeExpr(t.Value, fileImports, pkgsByImport, localPkg, typeParams),
		}

	case *ast.SelectorExpr:
		return resolveGoSelectorTypeExpr(t, fileImports, pkgsByImport)

	case *ast.InterfaceType:
		return &TypeExpr{Kind: TypeKindAny}

	case *ast.StructType:
		return &TypeExpr{
			Kind:  TypeKindMap,
			Key:   &TypeExpr{Kind: TypeKindString},
			Value: &TypeExpr{Kind: TypeKindAny},
		}

	case *ast.IndexExpr:
		base := resolveGoTypeExpr(t.X, fileImports, pkgsByImport, localPkg, typeParams)
		if base.Kind != TypeKindNamed {
			return base
		}
		arg := resolveGoTypeExpr(t.Index, fileImports, pkgsByImport, localPkg, typeParams)
		cloned := *base
		cloned.TypeArgs = []*TypeExpr{arg}
		return &cloned

	case *ast.IndexListExpr:
		base := resolveGoTypeExpr(t.X, fileImports, pkgsByImport, localPkg, typeParams)
		if base.Kind != TypeKindNamed {
			return base
		}
		args := make([]*TypeExpr, len(t.Indices))
		for i, idx := range t.Indices {
			args[i] = resolveGoTypeExpr(idx, fileImports, pkgsByImport, localPkg, typeParams)
		}
		cloned := *base
		cloned.TypeArgs = args
		return &cloned

	default:
		return &TypeExpr{Kind: TypeKindAny}
	}
}

func resolveGoIdentTypeExpr(name string, localPkg *scannedPackage, typeParams map[string]bool) *TypeExpr {
	switch name {
	case "string":
		return &TypeExpr{Kind: TypeKindString}
	case "bool":
		return &TypeExpr{Kind: TypeKindBool}
	case "int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
		"byte", "rune":
		return &TypeExpr{Kind: TypeKindInt}
	case "float32", "float64":
		return &TypeExpr{Kind: TypeKindDouble}
	case "any":
		return &TypeExpr{Kind: TypeKindAny}
	}

	if typeParams != nil && typeParams[name] {
		return &TypeExpr{Kind: TypeKindTypeParam, TypeName: name}
	}

	if localPkg != nil {
		if _, ok := localPkg.types[name]; ok {
			return &TypeExpr{
				Kind:          TypeKindNamed,
				PkgImportPath: localPkg.importPath,
				TypeName:      name,
				IsEnum:        len(localPkg.enumValues[name]) > 0,
			}
		}
	}

	return &TypeExpr{Kind: TypeKindAny}
}

func resolveGoSelectorTypeExpr(
	sel *ast.SelectorExpr,
	fileImports map[string]string,
	pkgsByImport map[string]*scannedPackage,
) *TypeExpr {
	pkgIdent, ok := sel.X.(*ast.Ident)
	if !ok {
		return &TypeExpr{Kind: TypeKindAny}
	}
	pkgName := pkgIdent.Name
	typeName := sel.Sel.Name
	qualified := pkgName + "." + typeName

	switch qualified {
	case "time.Time",
		"carbon.DateTime", "carbon.Date", "carbon.Timestamp", "carbon.Carbon",
		"carbon.DateMilli", "carbon.DateMicro", "carbon.DateNano",
		"carbon.TimestampMilli", "carbon.TimestampMicro", "carbon.TimestampNano":
		return &TypeExpr{Kind: TypeKindDateTime}
	case "uuid.UUID", "ulid.ULID":
		return &TypeExpr{Kind: TypeKindString}
	case "time.Duration":
		return &TypeExpr{Kind: TypeKindInt}
	case "sql.NullString":
		return nullableTypeExpr(&TypeExpr{Kind: TypeKindString})
	case "sql.NullTime", "gorm.DeletedAt":
		return nullableTypeExpr(&TypeExpr{Kind: TypeKindDateTime})
	case "sql.NullInt64", "sql.NullInt32", "sql.NullInt16", "sql.NullByte":
		return nullableTypeExpr(&TypeExpr{Kind: TypeKindInt})
	case "sql.NullFloat64":
		return nullableTypeExpr(&TypeExpr{Kind: TypeKindDouble})
	case "sql.NullBool":
		return nullableTypeExpr(&TypeExpr{Kind: TypeKindBool})
	case "json.RawMessage", "datatypes.JSON":
		return &TypeExpr{Kind: TypeKindAny}
	case "datatypes.JSONMap":
		return &TypeExpr{
			Kind:  TypeKindMap,
			Key:   &TypeExpr{Kind: TypeKindString},
			Value: &TypeExpr{Kind: TypeKindAny},
		}
	case "pq.StringArray":
		return &TypeExpr{Kind: TypeKindList, Elem: &TypeExpr{Kind: TypeKindString}}
	case "pq.Int64Array", "pq.Int32Array":
		return &TypeExpr{Kind: TypeKindList, Elem: &TypeExpr{Kind: TypeKindInt}}
	case "pq.Float64Array":
		return &TypeExpr{Kind: TypeKindList, Elem: &TypeExpr{Kind: TypeKindDouble}}
	case "pq.BoolArray":
		return &TypeExpr{Kind: TypeKindList, Elem: &TypeExpr{Kind: TypeKindBool}}
	case "decimal.Decimal":
		return &TypeExpr{Kind: TypeKindString}
	case "multipart.FileHeader":
		return &TypeExpr{Kind: TypeKindFile}
	}

	if impPath, ok := fileImports[pkgName]; ok {
		if targetPkg, ok := pkgsByImport[impPath]; ok {
			if _, exists := targetPkg.types[typeName]; exists {
				return &TypeExpr{
					Kind:          TypeKindNamed,
					PkgImportPath: targetPkg.importPath,
					TypeName:      typeName,
					IsEnum:        len(targetPkg.enumValues[typeName]) > 0,
				}
			}
		}
	}

	return &TypeExpr{
		Kind:  TypeKindMap,
		Key:   &TypeExpr{Kind: TypeKindString},
		Value: &TypeExpr{Kind: TypeKindAny},
	}
}

// resolveEndpointGoTypeExpr resolves a controller request/response Go AST type expression
// to a *TypeExpr only when it references at least one scanned package type (matching
// resolveTypeExprToRef semantics, and stripping outer pointer indirection).
func resolveEndpointGoTypeExpr(
	expr ast.Expr,
	fileImports map[string]string,
	pkgsByImport map[string]*scannedPackage,
) *TypeExpr {
	if expr == nil {
		return nil
	}
	switch t := expr.(type) {
	case *ast.ParenExpr:
		return resolveEndpointGoTypeExpr(t.X, fileImports, pkgsByImport)
	case *ast.StarExpr:
		return resolveEndpointGoTypeExpr(t.X, fileImports, pkgsByImport)
	case *ast.SelectorExpr:
		te := resolveGoSelectorTypeExpr(t, fileImports, pkgsByImport)
		if te.Kind == TypeKindNamed {
			return te
		}
		return nil
	case *ast.ArrayType:
		elem := resolveEndpointGoTypeExpr(t.Elt, fileImports, pkgsByImport)
		if elem == nil {
			return nil
		}
		return &TypeExpr{Kind: TypeKindList, Elem: elem}
	case *ast.IndexExpr:
		base := resolveEndpointGoTypeExpr(t.X, fileImports, pkgsByImport)
		if base == nil {
			return nil
		}
		arg := resolveGoTypeExpr(t.Index, fileImports, pkgsByImport, nil, nil)
		cloned := *base
		cloned.TypeArgs = []*TypeExpr{arg}
		return &cloned
	case *ast.IndexListExpr:
		base := resolveEndpointGoTypeExpr(t.X, fileImports, pkgsByImport)
		if base == nil {
			return nil
		}
		args := make([]*TypeExpr, len(t.Indices))
		for i, idx := range t.Indices {
			args[i] = resolveGoTypeExpr(idx, fileImports, pkgsByImport, nil, nil)
		}
		cloned := *base
		cloned.TypeArgs = args
		return &cloned
	default:
		return nil
	}
}
