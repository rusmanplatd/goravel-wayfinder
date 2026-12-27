package dart

import (
	"fmt"
	"go/ast"
	"go/constant"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

type dartEmbeddedFieldDef struct {
	jsonKey  string
	dartName string
	typeExpr *ir.TypeExpr
}

var knownDartEmbeddedStructs = map[string][]dartEmbeddedFieldDef{
	"orm.Model": {
		{jsonKey: "id", dartName: "id", typeExpr: &ir.TypeExpr{Kind: ir.TypeKindInt}},
		{jsonKey: "created_at", dartName: "createdAt", typeExpr: ir.NullableTypeExpr(&ir.TypeExpr{Kind: ir.TypeKindDateTime})},
		{jsonKey: "updated_at", dartName: "updatedAt", typeExpr: ir.NullableTypeExpr(&ir.TypeExpr{Kind: ir.TypeKindDateTime})},
	},
	"orm.Timestamps": {
		{jsonKey: "created_at", dartName: "createdAt", typeExpr: ir.NullableTypeExpr(&ir.TypeExpr{Kind: ir.TypeKindDateTime})},
		{jsonKey: "updated_at", dartName: "updatedAt", typeExpr: ir.NullableTypeExpr(&ir.TypeExpr{Kind: ir.TypeKindDateTime})},
	},
	"orm.SoftDeletes": {
		{jsonKey: "deleted_at", dartName: "deletedAt", typeExpr: ir.NullableTypeExpr(&ir.TypeExpr{Kind: ir.TypeKindDateTime})},
	},
	"gorm.Model": {
		{jsonKey: "id", dartName: "id", typeExpr: &ir.TypeExpr{Kind: ir.TypeKindInt}},
		{jsonKey: "created_at", dartName: "createdAt", typeExpr: ir.NullableTypeExpr(&ir.TypeExpr{Kind: ir.TypeKindDateTime})},
		{jsonKey: "updated_at", dartName: "updatedAt", typeExpr: ir.NullableTypeExpr(&ir.TypeExpr{Kind: ir.TypeKindDateTime})},
		{jsonKey: "deleted_at", dartName: "deletedAt", typeExpr: ir.NullableTypeExpr(&ir.TypeExpr{Kind: ir.TypeKindDateTime})},
	},
	"gorm.DeletedAt": {
		{jsonKey: "deleted_at", dartName: "deletedAt", typeExpr: ir.NullableTypeExpr(&ir.TypeExpr{Kind: ir.TypeKindDateTime})},
	},
}

type dartStructField struct {
	jsonKey  string
	dartName string
	typeExpr *ir.TypeExpr
}

type dartTypeFileMap map[string]string // Go importPath -> absolute .dart file path

type dartImportRegistry struct {
	currentFile  string
	pkgsByImport map[string]*ir.ScannedPackage
	fileByImport dartTypeFileMap
	prefixByPath map[string]string // target .dart path -> "_t0", "_t1", ...
	importOrder  []string
	needDio      bool
}

func newDartImportRegistry(currentFile string, pkgsByImport map[string]*ir.ScannedPackage, fileByImport dartTypeFileMap) *dartImportRegistry {
	return &dartImportRegistry{
		currentFile:  currentFile,
		pkgsByImport: pkgsByImport,
		fileByImport: fileByImport,
		prefixByPath: make(map[string]string),
	}
}

func (r *dartImportRegistry) resolveNamedRef(pkgImportPath, typeName string) string {
	dartName := toDartPascalCase(typeName)
	targetFile := r.fileByImport[pkgImportPath]
	if targetFile == "" || targetFile == r.currentFile {
		return dartName
	}
	prefix, ok := r.prefixByPath[targetFile]
	if !ok {
		prefix = fmt.Sprintf("_t%d", len(r.importOrder))
		r.prefixByPath[targetFile] = prefix
		r.importOrder = append(r.importOrder, targetFile)
	}
	return prefix + "." + dartName
}

func (r *dartImportRegistry) renderImports() string {
	var b strings.Builder
	if r.needDio {
		b.WriteString("import 'package:dio/dio.dart';\n")
	}
	if len(r.importOrder) > 0 {
		type impEntry struct {
			rel    string
			prefix string
		}
		entries := make([]impEntry, 0, len(r.importOrder))
		for _, targetFile := range r.importOrder {
			entries = append(entries, impEntry{
				rel:    relativeDartImport(r.currentFile, targetFile),
				prefix: r.prefixByPath[targetFile],
			})
		}
		sort.Slice(entries, func(i, j int) bool {
			return entries[i].rel < entries[j].rel
		})
		for _, e := range entries {
			b.WriteString(fmt.Sprintf("import '%s' as %s;\n", e.rel, e.prefix))
		}
	}
	return b.String()
}

func dartFilePathForPackage(typesDir string, relDir string) string {
	parts := strings.Split(filepath.ToSlash(relDir), "/")
	clean := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || p == "." {
			continue
		}
		clean = append(clean, toDartSnakeCase(p))
	}
	if len(clean) == 0 {
		return filepath.Join(typesDir, "models.dart")
	}
	last := clean[len(clean)-1] + ".dart"
	if len(clean) == 1 {
		return filepath.Join(typesDir, last)
	}
	return filepath.Join(append([]string{typesDir}, append(clean[:len(clean)-1], last)...)...)
}

func buildDartTypeFileMap(typesDir string, pkgs []*ir.ScannedPackage) dartTypeFileMap {
	m := make(dartTypeFileMap, len(pkgs))
	for _, pkg := range pkgs {
		if pkg.ImportPath != "" {
			m[pkg.ImportPath] = dartFilePathForPackage(typesDir, pkg.RelDir)
		}
	}
	return m
}

func generateDartTypes(
	typesDir string,
	pkgs []*ir.ScannedPackage,
	pkgsByImport map[string]*ir.ScannedPackage,
) ([]string, int, dartTypeFileMap, error) {
	if len(pkgs) == 0 {
		return nil, 0, nil, nil
	}

	fileByImport := buildDartTypeFileMap(typesDir, pkgs)
	var generatedFiles []string
	totalTypes := 0

	type barrelEntry struct {
		filePath string
		relPath  string
		symbols  []string
	}
	var barrelEntries []barrelEntry

	// Sort packages deterministically by relDir.
	sortedPkgs := append([]*ir.ScannedPackage(nil), pkgs...)
	sort.Slice(sortedPkgs, func(i, j int) bool {
		return sortedPkgs[i].RelDir < sortedPkgs[j].RelDir
	})

	for _, pkg := range sortedPkgs {
		dartFile := dartFilePathForPackage(typesDir, pkg.RelDir)
		content, exportedSymbols := renderDartScannedPackage(pkg, dartFile, pkgsByImport, fileByImport)
		if content == "" {
			continue
		}
		if err := target.WriteFileWithDirs(dartFile, content); err != nil {
			return nil, 0, nil, err
		}
		generatedFiles = append(generatedFiles, dartFile)
		totalTypes += len(pkg.Types)

		rel, err := filepath.Rel(typesDir, dartFile)
		if err != nil {
			rel = filepath.Base(dartFile)
		}
		barrelEntries = append(barrelEntries, barrelEntry{
			filePath: dartFile,
			relPath:  filepath.ToSlash(rel),
			symbols:  exportedSymbols,
		})
	}

	if len(barrelEntries) == 0 {
		return nil, 0, fileByImport, nil
	}

	// Build lib/src/types/types.dart barrel with collision-safe `hide` clauses.
	var barrel strings.Builder
	barrel.WriteString(generatedFileHeader)
	seenSymbols := make(map[string]bool)
	for _, entry := range barrelEntries {
		var hidden []string
		for _, sym := range entry.symbols {
			if seenSymbols[sym] {
				hidden = append(hidden, sym)
			} else {
				seenSymbols[sym] = true
			}
		}
		if len(hidden) > 0 {
			sort.Strings(hidden)
			barrel.WriteString(fmt.Sprintf("export '%s' hide %s;\n", entry.relPath, strings.Join(hidden, ", ")))
		} else {
			barrel.WriteString(fmt.Sprintf("export '%s';\n", entry.relPath))
		}
	}

	barrelPath := filepath.Join(typesDir, "types.dart")
	if err := target.WriteFileWithDirs(barrelPath, barrel.String()); err != nil {
		return nil, 0, nil, err
	}
	generatedFiles = append(generatedFiles, barrelPath)

	sort.Strings(generatedFiles)
	return generatedFiles, totalTypes, fileByImport, nil
}

func renderDartScannedPackage(
	pkg *ir.ScannedPackage,
	dartFile string,
	pkgsByImport map[string]*ir.ScannedPackage,
	fileByImport dartTypeFileMap,
) (string, []string) {
	reg := newDartImportRegistry(dartFile, pkgsByImport, fileByImport)
	var body strings.Builder
	var exportedSymbols []string
	needUnsetSentinel := false

	// Track which constants belong to an enum so we don't emit duplicates as top-level consts.
	enumConstNames := make(map[string]bool)

	for _, typeName := range pkg.TypeOrder {
		st := pkg.Types[typeName]
		dartTypeName := toDartPascalCase(typeName)

		if len(pkg.EnumValues[typeName]) > 0 {
			enumSrc, usedConsts := renderDartEnum(pkg, typeName, dartTypeName)
			if enumSrc != "" {
				for _, cn := range usedConsts {
					enumConstNames[cn] = true
				}
				if body.Len() > 0 {
					body.WriteString("\n")
				}
				body.WriteString(enumSrc)
				exportedSymbols = append(exportedSymbols, dartTypeName)
				continue
			}
		}

		if st.IsStruct {
			structType, ok := st.Spec.Type.(*ast.StructType)
			if ok {
				src, hasFields := renderDartStruct(pkg, st, structType, dartTypeName, reg)
				if hasFields {
					needUnsetSentinel = true
				}
				if body.Len() > 0 {
					body.WriteString("\n")
				}
				body.WriteString(src)
				exportedSymbols = append(exportedSymbols, dartTypeName)
				continue
			}
		}

		// Non-struct, non-enum type alias -> typedef.
		te := ir.ResolveGoTypeExpr(st.Spec.Type, st.Imports, pkgsByImport, pkg, st.TypeParams)
		dartAlias := formatDartType(te, reg)
		tpDecl := formatDartTypeParams(st.Spec.TypeParams)
		if body.Len() > 0 {
			body.WriteString("\n")
		}
		body.WriteString(fmt.Sprintf("typedef %s%s = %s;\n", dartTypeName, tpDecl, dartAlias))
		exportedSymbols = append(exportedSymbols, dartTypeName)
	}

	// Emit standalone exported scalar constants.
	var constLines []string
	for _, constName := range pkg.ExportedConstOrder {
		if enumConstNames[constName] {
			continue
		}
		sc := pkg.Consts[constName]
		if sc == nil || !sc.Resolved || sc.Val == nil {
			continue
		}
		dartConstName := toDartCamelCase(constName)
		dartType, dartLit, ok := formatDartConstValue(sc.Val)
		if !ok {
			continue
		}
		constLines = append(constLines, fmt.Sprintf("const %s %s = %s;", dartType, dartConstName, dartLit))
		exportedSymbols = append(exportedSymbols, dartConstName)
	}
	if len(constLines) > 0 {
		if body.Len() > 0 {
			body.WriteString("\n")
		}
		for _, line := range constLines {
			body.WriteString(line + "\n")
		}
	}

	if body.Len() == 0 {
		return "", nil
	}

	var out strings.Builder
	out.WriteString(generatedFileHeader)
	importsStr := reg.renderImports()
	if importsStr != "" {
		out.WriteString("\n")
		out.WriteString(importsStr)
	}
	if needUnsetSentinel {
		out.WriteString("\nconst Object _unset = Object();\n")
	}
	out.WriteString("\n")
	out.WriteString(body.String())

	return out.String(), exportedSymbols
}

func renderDartStruct(
	pkg *ir.ScannedPackage,
	st *ir.ScannedType,
	structType *ast.StructType,
	className string,
	reg *dartImportRegistry,
) (string, bool) {
	fields := collectDartStructFields(pkg, st, structType, reg.pkgsByImport, make(map[string]bool))
	typeParams := extractTypeParamNames(st.Spec.TypeParams)
	tpDecl := formatDartTypeParams(st.Spec.TypeParams)

	var b strings.Builder
	b.WriteString(fmt.Sprintf("class %s%s {\n", className, tpDecl))

	// Constructor.
	if len(fields) == 0 {
		b.WriteString(fmt.Sprintf("  const %s();\n", className))
	} else {
		b.WriteString(fmt.Sprintf("  const %s({\n", className))
		for _, f := range fields {
			if isDartNullable(f.typeExpr) {
				b.WriteString(fmt.Sprintf("    this.%s,\n", f.dartName))
			} else {
				b.WriteString(fmt.Sprintf("    required this.%s,\n", f.dartName))
			}
		}
		b.WriteString("  });\n")
	}

	// factory fromJson.
	b.WriteString("\n")
	fromJsonSig := "Map<String, dynamic> json"
	for _, tp := range typeParams {
		fromJsonSig += fmt.Sprintf(", %s Function(Object? json) fromJson%s", tp, tp)
	}
	if len(fields) == 0 {
		b.WriteString(fmt.Sprintf("  factory %s.fromJson(%s) => const %s();\n", className, fromJsonSig, className))
	} else {
		b.WriteString(fmt.Sprintf("  factory %s.fromJson(%s) {\n", className, fromJsonSig))
		b.WriteString(fmt.Sprintf("    return %s(\n", className))
		for _, f := range fields {
			rawExpr := fmt.Sprintf("json['%s']", escapeDartString(f.jsonKey))
			decodeExpr := dartFromJsonExpr(f.typeExpr, rawExpr, reg)
			b.WriteString(fmt.Sprintf("      %s: %s,\n", f.dartName, decodeExpr))
		}
		b.WriteString("    );\n")
		b.WriteString("  }\n")
	}

	// Field declarations.
	if len(fields) > 0 {
		b.WriteString("\n")
		for _, f := range fields {
			b.WriteString(fmt.Sprintf("  final %s %s;\n", formatDartType(f.typeExpr, reg), f.dartName))
		}
	}

	// toJson.
	b.WriteString("\n")
	toJsonParams := ""
	for i, tp := range typeParams {
		if i > 0 {
			toJsonParams += ", "
		}
		toJsonParams += fmt.Sprintf("Object? Function(%s value) toJson%s", tp, tp)
	}
	b.WriteString(fmt.Sprintf("  Map<String, dynamic> toJson(%s) {\n", toJsonParams))
	b.WriteString("    return <String, dynamic>{\n")
	for _, f := range fields {
		encodeExpr := dartToJsonExpr(f.typeExpr, f.dartName, reg)
		if isDartNullable(f.typeExpr) {
			b.WriteString(fmt.Sprintf("      if (%s != null) '%s': %s,\n", f.dartName, escapeDartString(f.jsonKey), encodeExpr))
		} else {
			b.WriteString(fmt.Sprintf("      '%s': %s,\n", escapeDartString(f.jsonKey), encodeExpr))
		}
	}
	b.WriteString("    };\n")
	b.WriteString("  }\n")

	// copyWith.
	if len(fields) > 0 {
		b.WriteString("\n")
		b.WriteString(fmt.Sprintf("  %s%s copyWith({\n", className, tpDecl))
		for _, f := range fields {
			if isDartNullable(f.typeExpr) {
				b.WriteString(fmt.Sprintf("    Object? %s = _unset,\n", f.dartName))
			} else {
				dt := formatDartType(f.typeExpr, reg)
				if dt == "dynamic" {
					b.WriteString(fmt.Sprintf("    Object? %s = _unset,\n", f.dartName))
				} else {
					b.WriteString(fmt.Sprintf("    %s? %s,\n", dt, f.dartName))
				}
			}
		}
		b.WriteString("  }) {\n")
		b.WriteString(fmt.Sprintf("    return %s%s(\n", className, tpDecl))
		for _, f := range fields {
			dt := formatDartType(f.typeExpr, reg)
			if isDartNullable(f.typeExpr) || dt == "dynamic" {
				b.WriteString(fmt.Sprintf("      %s: identical(%s, _unset) ? this.%s : %s as %s,\n", f.dartName, f.dartName, f.dartName, f.dartName, dt))
			} else {
				b.WriteString(fmt.Sprintf("      %s: %s ?? this.%s,\n", f.dartName, f.dartName, f.dartName))
			}
		}
		b.WriteString("    );\n")
		b.WriteString("  }\n")
	}

	b.WriteString("}\n")
	return b.String(), len(fields) > 0
}

func collectDartStructFields(
	pkg *ir.ScannedPackage,
	st *ir.ScannedType,
	structType *ast.StructType,
	pkgsByImport map[string]*ir.ScannedPackage,
	visited map[string]bool,
) []dartStructField {
	if structType == nil || structType.Fields == nil {
		return nil
	}

	var fields []dartStructField
	seenJSON := make(map[string]bool)
	seenDart := make(map[string]bool)

	addField := func(jsonKey, dartName string, te *ir.TypeExpr) {
		if seenJSON[jsonKey] {
			return
		}
		seenJSON[jsonKey] = true
		uniqueDart := dartName
		if seenDart[uniqueDart] {
			for i := 2; ; i++ {
				cand := fmt.Sprintf("%s%d", dartName, i)
				if !seenDart[cand] {
					uniqueDart = cand
					break
				}
			}
		}
		seenDart[uniqueDart] = true
		fields = append(fields, dartStructField{
			jsonKey:  jsonKey,
			dartName: uniqueDart,
			typeExpr: te,
		})
	}

	for _, f := range structType.Fields.List {
		// Embedded field.
		if len(f.Names) == 0 {
			if f.Tag != nil {
				_, _, _, skip := ir.ParseStructFieldTag("", f.Tag)
				if skip {
					continue
				}
			}
			embeddedKey := extractEmbeddedTypeKey(f.Type)
			if defs, ok := knownDartEmbeddedStructs[embeddedKey]; ok {
				for _, def := range defs {
					addField(def.jsonKey, def.dartName, def.typeExpr)
				}
				continue
			}

			// Inline embedded scanned struct if present.
			targetPkg, targetST := resolveEmbeddedScannedStruct(f.Type, pkg, st, pkgsByImport)
			if targetPkg != nil && targetST != nil && targetST.IsStruct {
				visitKey := targetPkg.ImportPath + "#" + targetST.Name
				if !visited[visitKey] {
					visited[visitKey] = true
					if embStruct, ok := targetST.Spec.Type.(*ast.StructType); ok {
						for _, ef := range collectDartStructFields(targetPkg, targetST, embStruct, pkgsByImport, visited) {
							addField(ef.jsonKey, ef.dartName, ef.typeExpr)
						}
					}
				}
			}
			continue
		}

		for _, nameIdent := range f.Names {
			if !ast.IsExported(nameIdent.Name) {
				continue
			}
			propName, optional, asString, skip := ir.ParseStructFieldTag(nameIdent.Name, f.Tag)
			if skip {
				continue
			}
			var te *ir.TypeExpr
			if asString {
				te = &ir.TypeExpr{Kind: ir.TypeKindString}
			} else {
				te = ir.ResolveGoTypeExpr(f.Type, st.Imports, pkgsByImport, pkg, st.TypeParams)
			}
			if optional {
				te = ir.NullableTypeExpr(te)
			}
			addField(propName, toDartCamelCase(propName), te)
		}
	}

	return fields
}

func extractEmbeddedTypeKey(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return extractEmbeddedTypeKey(t.X)
	case *ast.SelectorExpr:
		if pkgIdent, ok := t.X.(*ast.Ident); ok {
			return pkgIdent.Name + "." + t.Sel.Name
		}
	}
	return ""
}

func resolveEmbeddedScannedStruct(
	expr ast.Expr,
	pkg *ir.ScannedPackage,
	st *ir.ScannedType,
	pkgsByImport map[string]*ir.ScannedPackage,
) (*ir.ScannedPackage, *ir.ScannedType) {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return resolveEmbeddedScannedStruct(t.X, pkg, st, pkgsByImport)
	case *ast.Ident:
		if target, ok := pkg.Types[t.Name]; ok {
			return pkg, target
		}
	case *ast.SelectorExpr:
		if pkgIdent, ok := t.X.(*ast.Ident); ok {
			if impPath, ok := st.Imports[pkgIdent.Name]; ok {
				if targetPkg, ok := pkgsByImport[impPath]; ok {
					if target, ok := targetPkg.Types[t.Sel.Name]; ok {
						return targetPkg, target
					}
				}
			}
		}
	}
	return nil, nil
}

func renderDartEnum(pkg *ir.ScannedPackage, goTypeName, dartEnumName string) (string, []string) {
	type enumItem struct {
		constName  string
		memberName string
		dartLit    string
		dartType   string
	}

	var items []enumItem
	usedMembers := make(map[string]bool)
	var valueType string

	// Collect constants declared for this enum type in deterministic order.
	constNames := make([]string, 0, len(pkg.Consts))
	for name, sc := range pkg.Consts {
		if sc.Resolved && sc.TypeName == goTypeName && sc.Val != nil {
			constNames = append(constNames, name)
		}
	}
	sort.Strings(constNames)

	for _, name := range constNames {
		sc := pkg.Consts[name]
		dt, lit, ok := formatDartConstValue(sc.Val)
		if !ok {
			continue
		}
		if valueType == "" {
			valueType = dt
		} else if valueType != dt {
			valueType = "Object"
		}

		rawMember := strings.TrimPrefix(name, goTypeName)
		rawMember = strings.TrimLeft(rawMember, "_")
		if rawMember == "" {
			rawMember = name
		}
		memberName := toDartCamelCase(rawMember)
		if memberName == "values" || memberName == "value" || memberName == "toJson" || memberName == "fromJson" || memberName == "tryFromJson" {
			memberName += "Value"
		}
		if usedMembers[memberName] {
			for i := 2; ; i++ {
				cand := fmt.Sprintf("%s%d", memberName, i)
				if !usedMembers[cand] {
					memberName = cand
					break
				}
			}
		}
		usedMembers[memberName] = true
		items = append(items, enumItem{
			constName:  name,
			memberName: memberName,
			dartLit:    lit,
			dartType:   dt,
		})
	}

	if len(items) == 0 {
		return "", nil
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("enum %s {\n", dartEnumName))
	for i, item := range items {
		sep := ","
		if i == len(items)-1 {
			sep = ";"
		}
		b.WriteString(fmt.Sprintf("  %s(%s)%s\n", item.memberName, item.dartLit, sep))
	}
	b.WriteString("\n")
	b.WriteString(fmt.Sprintf("  const %s(this.value);\n\n", dartEnumName))
	b.WriteString(fmt.Sprintf("  final %s value;\n\n", valueType))
	b.WriteString(fmt.Sprintf("  %s toJson() => value;\n\n", valueType))
	b.WriteString(fmt.Sprintf("  static %s fromJson(dynamic value) {\n", dartEnumName))
	b.WriteString("    return tryFromJson(value) ??\n")
	b.WriteString(fmt.Sprintf("        (throw ArgumentError('Unknown %s value: $value'));\n", dartEnumName))
	b.WriteString("  }\n\n")
	b.WriteString(fmt.Sprintf("  static %s? tryFromJson(dynamic value) {\n", dartEnumName))
	b.WriteString("    if (value == null) return null;\n")
	b.WriteString("    for (final item in values) {\n")
	b.WriteString("      if (item.value == value || item.value.toString() == value.toString()) {\n")
	b.WriteString("        return item;\n")
	b.WriteString("      }\n")
	b.WriteString("    }\n")
	b.WriteString("    return null;\n")
	b.WriteString("  }\n")
	b.WriteString("}\n")

	usedConsts := make([]string, 0, len(items))
	for _, item := range items {
		usedConsts = append(usedConsts, item.constName)
	}
	return b.String(), usedConsts
}

func isDartNullable(te *ir.TypeExpr) bool {
	return te != nil && te.Kind == ir.TypeKindNullable
}

func formatDartType(te *ir.TypeExpr, reg *dartImportRegistry) string {
	if te == nil {
		return "dynamic"
	}
	switch te.Kind {
	case ir.TypeKindAny:
		return "dynamic"
	case ir.TypeKindString:
		return "String"
	case ir.TypeKindInt:
		return "int"
	case ir.TypeKindDouble:
		return "double"
	case ir.TypeKindBool:
		return "bool"
	case ir.TypeKindDateTime:
		return "DateTime"
	case ir.TypeKindFile:
		reg.needDio = true
		return "MultipartFile"
	case ir.TypeKindNullable:
		inner := formatDartType(te.Elem, reg)
		if inner == "dynamic" || strings.HasSuffix(inner, "?") {
			return inner
		}
		return inner + "?"
	case ir.TypeKindList:
		return fmt.Sprintf("List<%s>", formatDartType(te.Elem, reg))
	case ir.TypeKindMap:
		return fmt.Sprintf("Map<%s, %s>", formatDartType(te.Key, reg), formatDartType(te.Value, reg))
	case ir.TypeKindTypeParam:
		return te.TypeName
	case ir.TypeKindNamed:
		name := reg.resolveNamedRef(te.PkgImportPath, te.TypeName)
		if len(te.TypeArgs) > 0 {
			args := make([]string, len(te.TypeArgs))
			for i, a := range te.TypeArgs {
				args[i] = formatDartType(a, reg)
			}
			return fmt.Sprintf("%s<%s>", name, strings.Join(args, ", "))
		}
		return name
	default:
		return "dynamic"
	}
}

func dartFromJsonExpr(te *ir.TypeExpr, expr string, reg *dartImportRegistry) string {
	if te == nil || te.Kind == ir.TypeKindAny {
		return expr
	}
	switch te.Kind {
	case ir.TypeKindNullable:
		inner := te.Elem
		if inner == nil || inner.Kind == ir.TypeKindAny {
			return expr
		}
		switch inner.Kind {
		case ir.TypeKindString:
			return fmt.Sprintf("%s as String?", expr)
		case ir.TypeKindBool:
			return fmt.Sprintf("%s as bool?", expr)
		case ir.TypeKindInt:
			return fmt.Sprintf("(%s as num?)?.toInt()", expr)
		case ir.TypeKindDouble:
			return fmt.Sprintf("(%s as num?)?.toDouble()", expr)
		case ir.TypeKindDateTime:
			return fmt.Sprintf("%s == null ? null : DateTime.tryParse(%s.toString())", expr, expr)
		case ir.TypeKindNamed:
			if inner.IsEnum {
				name := reg.resolveNamedRef(inner.PkgImportPath, inner.TypeName)
				return fmt.Sprintf("%s == null ? null : %s.tryFromJson(%s)", expr, name, expr)
			}
			return fmt.Sprintf("%s == null ? null : %s", expr, dartFromJsonExpr(inner, expr, reg))
		default:
			return fmt.Sprintf("%s == null ? null : %s", expr, dartFromJsonExpr(inner, expr, reg))
		}
	case ir.TypeKindString:
		return fmt.Sprintf("%s as String", expr)
	case ir.TypeKindBool:
		return fmt.Sprintf("%s as bool", expr)
	case ir.TypeKindInt:
		return fmt.Sprintf("(%s as num).toInt()", expr)
	case ir.TypeKindDouble:
		return fmt.Sprintf("(%s as num).toDouble()", expr)
	case ir.TypeKindDateTime:
		return fmt.Sprintf("DateTime.parse(%s as String)", expr)
	case ir.TypeKindFile:
		reg.needDio = true
		return fmt.Sprintf("%s as MultipartFile", expr)
	case ir.TypeKindTypeParam:
		return fmt.Sprintf("fromJson%s(%s)", te.TypeName, expr)
	case ir.TypeKindList:
		elemDecode := dartFromJsonExpr(te.Elem, "e", reg)
		return fmt.Sprintf("(%s as List<dynamic>).map((e) => %s).toList()", expr, elemDecode)
	case ir.TypeKindMap:
		if te.Key != nil && te.Key.Kind == ir.TypeKindString && (te.Value == nil || te.Value.Kind == ir.TypeKindAny) {
			return fmt.Sprintf("Map<String, dynamic>.from(%s as Map)", expr)
		}
		valDecode := dartFromJsonExpr(te.Value, "v", reg)
		keyDecode := "k.toString()"
		if te.Key != nil && te.Key.Kind == ir.TypeKindInt {
			keyDecode = "int.parse(k.toString())"
		}
		return fmt.Sprintf("(%s as Map<dynamic, dynamic>).map((k, v) => MapEntry(%s, %s))", expr, keyDecode, valDecode)
	case ir.TypeKindNamed:
		name := reg.resolveNamedRef(te.PkgImportPath, te.TypeName)
		if te.IsEnum {
			return fmt.Sprintf("%s.fromJson(%s)", name, expr)
		}
		args := []string{fmt.Sprintf("%s as Map<String, dynamic>", expr)}
		for _, ta := range te.TypeArgs {
			args = append(args, fmt.Sprintf("(e) => %s", dartFromJsonExpr(ta, "e", reg)))
		}
		return fmt.Sprintf("%s.fromJson(%s)", name, strings.Join(args, ", "))
	default:
		return expr
	}
}

func dartToJsonExpr(te *ir.TypeExpr, expr string, reg *dartImportRegistry) string {
	if te == nil || te.Kind == ir.TypeKindAny {
		return expr
	}
	switch te.Kind {
	case ir.TypeKindNullable:
		inner := te.Elem
		if inner == nil {
			return expr
		}
		// Inside `if (field != null)` or standalone: use null-aware operators safely.
		switch inner.Kind {
		case ir.TypeKindDateTime:
			return expr + "?.toIso8601String()"
		case ir.TypeKindNamed:
			if inner.IsEnum {
				return expr + "?.toJson()"
			}
			return dartToJsonNamed(inner, expr+"?", reg)
		case ir.TypeKindList:
			if needsDartToJsonTransform(inner.Elem) {
				return fmt.Sprintf("%s?.map((e) => %s).toList()", expr, dartToJsonExpr(inner.Elem, "e", reg))
			}
			return expr
		case ir.TypeKindMap:
			if needsDartToJsonTransform(inner.Value) {
				return fmt.Sprintf("%s?.map((k, v) => MapEntry(k, %s))", expr, dartToJsonExpr(inner.Value, "v", reg))
			}
			return expr
		case ir.TypeKindTypeParam:
			return fmt.Sprintf("%s == null ? null : toJson%s(%s as %s)", expr, inner.TypeName, expr, inner.TypeName)
		default:
			return expr
		}
	case ir.TypeKindDateTime:
		return expr + ".toIso8601String()"
	case ir.TypeKindTypeParam:
		return fmt.Sprintf("toJson%s(%s)", te.TypeName, expr)
	case ir.TypeKindList:
		if needsDartToJsonTransform(te.Elem) {
			return fmt.Sprintf("%s.map((e) => %s).toList()", expr, dartToJsonExpr(te.Elem, "e", reg))
		}
		return expr
	case ir.TypeKindMap:
		if needsDartToJsonTransform(te.Value) {
			return fmt.Sprintf("%s.map((k, v) => MapEntry(k, %s))", expr, dartToJsonExpr(te.Value, "v", reg))
		}
		return expr
	case ir.TypeKindNamed:
		if te.IsEnum {
			return expr + ".toJson()"
		}
		return dartToJsonNamed(te, expr, reg)
	default:
		return expr
	}
}

func dartToJsonNamed(te *ir.TypeExpr, expr string, reg *dartImportRegistry) string {
	if len(te.TypeArgs) == 0 {
		return expr + ".toJson()"
	}
	args := make([]string, len(te.TypeArgs))
	for i, ta := range te.TypeArgs {
		args[i] = fmt.Sprintf("(v) => %s", dartToJsonExpr(ta, "v", reg))
	}
	return fmt.Sprintf("%s.toJson(%s)", expr, strings.Join(args, ", "))
}

func needsDartToJsonTransform(te *ir.TypeExpr) bool {
	if te == nil {
		return false
	}
	switch te.Kind {
	case ir.TypeKindDateTime, ir.TypeKindNamed, ir.TypeKindTypeParam:
		return true
	case ir.TypeKindNullable, ir.TypeKindList:
		return needsDartToJsonTransform(te.Elem)
	case ir.TypeKindMap:
		return needsDartToJsonTransform(te.Value)
	default:
		return false
	}
}

func extractTypeParamNames(fl *ast.FieldList) []string {
	if fl == nil || len(fl.List) == 0 {
		return nil
	}
	var params []string
	for _, f := range fl.List {
		for _, ident := range f.Names {
			params = append(params, ident.Name)
		}
	}
	return params
}

func formatDartTypeParams(fl *ast.FieldList) string {
	params := extractTypeParamNames(fl)
	if len(params) == 0 {
		return ""
	}
	return "<" + strings.Join(params, ", ") + ">"
}

func formatDartConstValue(v constant.Value) (dartType, dartLit string, ok bool) {
	switch v.Kind() {
	case constant.String:
		return "String", fmt.Sprintf("'%s'", escapeDartString(constant.StringVal(v))), true
	case constant.Bool:
		return "bool", strconv.FormatBool(constant.BoolVal(v)), true
	case constant.Int:
		return "int", v.ExactString(), true
	case constant.Float:
		f, _ := constant.Float64Val(v)
		s := strconv.FormatFloat(f, 'f', -1, 64)
		if !strings.Contains(s, ".") {
			s += ".0"
		}
		return "double", s, true
	default:
		return "", "", false
	}
}
