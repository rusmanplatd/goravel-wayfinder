package ir

import "go/ast"

// StructFieldInfo is a language-agnostic flattened representation of a struct field,
// including fields expanded from embedded structs (orm.Model, gorm.Model, local/cross-package structs).
type StructFieldInfo struct {
	GoName   string
	JSONName string
	Type     *TypeExpr
	Optional bool
	AsString bool
}

// ExtractTypeParamNames returns the ordered generic type parameter names from an AST FieldList.
func ExtractTypeParamNames(fl *ast.FieldList) []string {
	if fl == nil || len(fl.List) == 0 {
		return nil
	}
	var names []string
	for _, f := range fl.List {
		for _, ident := range f.Names {
			names = append(names, ident.Name)
		}
	}
	return names
}

// ExtractEmbeddedTypeKey returns "pkg.Type" for selector expressions or "Type" for local identifiers.
func ExtractEmbeddedTypeKey(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return ExtractEmbeddedTypeKey(t.X)
	case *ast.SelectorExpr:
		if ident, ok := t.X.(*ast.Ident); ok {
			return ident.Name + "." + t.Sel.Name
		}
	case *ast.Ident:
		return t.Name
	}
	return ""
}

// ResolveEmbeddedScannedStruct resolves an embedded struct expression to its ScannedPackage and ScannedType.
func ResolveEmbeddedScannedStruct(
	expr ast.Expr,
	pkg *ScannedPackage,
	st *ScannedType,
	pkgsByImport map[string]*ScannedPackage,
) (*ScannedPackage, *ScannedType) {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return ResolveEmbeddedScannedStruct(t.X, pkg, st, pkgsByImport)
	case *ast.Ident:
		if embedded, ok := pkg.Types[t.Name]; ok && embedded.IsStruct {
			return pkg, embedded
		}
	case *ast.SelectorExpr:
		if pkgIdent, ok := t.X.(*ast.Ident); ok {
			if impPath, ok := st.Imports[pkgIdent.Name]; ok {
				if targetPkg, ok := pkgsByImport[impPath]; ok {
					if embedded, ok := targetPkg.Types[t.Sel.Name]; ok && embedded.IsStruct {
						return targetPkg, embedded
					}
				}
			}
		}
	}
	return nil, nil
}

// CollectStructFields flattens a Go struct's fields (expanding well-known ORM/GORM embeds
// and local/cross-package embedded structs) into language-agnostic StructFieldInfo entries.
func CollectStructFields(
	stExpr *ast.StructType,
	pkg *ScannedPackage,
	st *ScannedType,
	pkgsByImport map[string]*ScannedPackage,
	visited map[string]bool,
) []StructFieldInfo {
	if stExpr == nil || stExpr.Fields == nil {
		return nil
	}
	if visited == nil {
		visited = make(map[string]bool)
	}
	visitKey := pkg.ImportPath + "#" + st.Name
	if visited[visitKey] {
		return nil
	}
	visited[visitKey] = true

	var fields []StructFieldInfo
	seen := make(map[string]int)

	addOrReplace := func(f StructFieldInfo) {
		if idx, exists := seen[f.JSONName]; exists {
			fields[idx] = f
			return
		}
		seen[f.JSONName] = len(fields)
		fields = append(fields, f)
	}

	for _, f := range stExpr.Fields.List {
		// Embedded field (no explicit field names).
		if len(f.Names) == 0 {
			_, _, _, skip := ParseStructFieldTag("", f.Tag)
			if skip {
				continue
			}

			key := ExtractEmbeddedTypeKey(f.Type)
			switch key {
			case "orm.Model":
				addOrReplace(StructFieldInfo{GoName: "ID", JSONName: "id", Type: &TypeExpr{Kind: TypeKindInt}})
				addOrReplace(StructFieldInfo{GoName: "CreatedAt", JSONName: "created_at", Type: NullableTypeExpr(&TypeExpr{Kind: TypeKindDateTime}), Optional: true})
				addOrReplace(StructFieldInfo{GoName: "UpdatedAt", JSONName: "updated_at", Type: NullableTypeExpr(&TypeExpr{Kind: TypeKindDateTime}), Optional: true})
				continue
			case "orm.Timestamps":
				addOrReplace(StructFieldInfo{GoName: "CreatedAt", JSONName: "created_at", Type: NullableTypeExpr(&TypeExpr{Kind: TypeKindDateTime}), Optional: true})
				addOrReplace(StructFieldInfo{GoName: "UpdatedAt", JSONName: "updated_at", Type: NullableTypeExpr(&TypeExpr{Kind: TypeKindDateTime}), Optional: true})
				continue
			case "orm.SoftDeletes", "gorm.DeletedAt":
				addOrReplace(StructFieldInfo{GoName: "DeletedAt", JSONName: "deleted_at", Type: NullableTypeExpr(&TypeExpr{Kind: TypeKindDateTime}), Optional: true})
				continue
			case "gorm.Model":
				addOrReplace(StructFieldInfo{GoName: "ID", JSONName: "id", Type: &TypeExpr{Kind: TypeKindInt}})
				addOrReplace(StructFieldInfo{GoName: "CreatedAt", JSONName: "created_at", Type: NullableTypeExpr(&TypeExpr{Kind: TypeKindDateTime}), Optional: true})
				addOrReplace(StructFieldInfo{GoName: "UpdatedAt", JSONName: "updated_at", Type: NullableTypeExpr(&TypeExpr{Kind: TypeKindDateTime}), Optional: true})
				addOrReplace(StructFieldInfo{GoName: "DeletedAt", JSONName: "deleted_at", Type: NullableTypeExpr(&TypeExpr{Kind: TypeKindDateTime}), Optional: true})
				continue
			}

			if embeddedPkg, embeddedType := ResolveEmbeddedScannedStruct(f.Type, pkg, st, pkgsByImport); embeddedType != nil {
				if embStruct, ok := embeddedType.Spec.Type.(*ast.StructType); ok {
					for _, ef := range CollectStructFields(embStruct, embeddedPkg, embeddedType, pkgsByImport, visited) {
						addOrReplace(ef)
					}
				}
			}
			continue
		}

		for _, nameIdent := range f.Names {
			if !ast.IsExported(nameIdent.Name) {
				continue
			}
			propName, optional, asString, skip := ParseStructFieldTag(nameIdent.Name, f.Tag)
			if skip {
				continue
			}

			te := ResolveGoTypeExpr(f.Type, st.Imports, pkgsByImport, pkg, st.TypeParams)
			if asString {
				te = &TypeExpr{Kind: TypeKindString}
			}
			if optional {
				te = NullableTypeExpr(te)
			}

			addOrReplace(StructFieldInfo{
				GoName:   nameIdent.Name,
				JSONName: propName,
				Type:     te,
				Optional: optional,
				AsString: asString,
			})
		}
	}

	return fields
}
