package typescript

import (
	"fmt"
	"go/ast"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

// generateTypes scans Go source directories matching typePaths and writes TypeScript
// interfaces and type aliases under typesDir. It also returns the map of scanned
// Go packages keyed by full import path so endpoint rendering can reference them.
func generateTypes(rootDir, typesDir, modulePrefix string, typePaths []string) ([]string, int, map[string]*ir.ScannedPackage, error) {
	pkgs, pkgsByImport, err := ir.ScanGoPackages(rootDir, modulePrefix, typePaths)
	if err != nil || len(pkgs) == 0 {
		return nil, 0, nil, err
	}
	ir.AssignTSFilePaths(pkgs, typesDir)
	resolveTSVarsAndFuncs(pkgs)
	generatedFiles, totalTypes, err := writeTSTypes(typesDir, pkgs, pkgsByImport)
	if err != nil {
		return nil, 0, nil, err
	}
	return generatedFiles, totalTypes, pkgsByImport, nil
}

func writeTSTypes(typesDir string, pkgs []*ir.ScannedPackage, pkgsByImport map[string]*ir.ScannedPackage) ([]string, int, error) {
	// Pass 2: render TypeScript files for each package.
	var generatedFiles []string
	totalTypes := 0
	pkgContentByRelDir := make(map[string]string, len(pkgs))

	for _, pkg := range pkgs {
		content := renderScannedPackage(pkg, pkgsByImport)
		pkgContentByRelDir[pkg.RelDir] = content
		totalTypes += len(pkg.Types)
	}

	// Build directory tree so intermediate directories get barrel index.ts files.
	type typeDirNode struct {
		relDir   string
		content  string
		children map[string]*typeDirNode
	}

	root := &typeDirNode{children: make(map[string]*typeDirNode)}
	for relDir, content := range pkgContentByRelDir {
		node := root
		parts := strings.Split(filepath.ToSlash(relDir), "/")
		var curParts []string
		for _, part := range parts {
			if part == "" || part == "." {
				continue
			}
			curParts = append(curParts, part)
			child, ok := node.children[part]
			if !ok {
				child = &typeDirNode{
					relDir:   strings.Join(curParts, "/"),
					children: make(map[string]*typeDirNode),
				}
				node.children[part] = child
			}
			node = child
		}
		node.content = content
	}

	var writeNode func(dirPath string, n *typeDirNode) error
	writeNode = func(dirPath string, n *typeDirNode) error {
		childNames := make([]string, 0, len(n.children))
		for name := range n.children {
			childNames = append(childNames, name)
		}
		sort.Strings(childNames)

		for _, name := range childNames {
			if err := writeNode(filepath.Join(dirPath, name), n.children[name]); err != nil {
				return err
			}
		}

		var b strings.Builder
		if n.content != "" {
			b.WriteString(n.content)
		} else {
			b.WriteString(generatedFileHeader)
		}

		if len(childNames) > 0 {
			if n.content != "" {
				b.WriteString("\n")
			}
			for _, name := range childNames {
				alias := ir.SanitizeIdentifier(name)
				importPath := "./" + name
				if name == "index" {
					importPath = "./index/index"
				}
				b.WriteString(fmt.Sprintf("export * as %s from '%s'\n", alias, importPath))
			}
		}

		if n.content != "" || len(childNames) > 0 {
			indexPath := filepath.Join(dirPath, "index.ts")
			if err := target.WriteFileWithDirs(indexPath, b.String()); err != nil {
				return err
			}
			generatedFiles = append(generatedFiles, indexPath)
		}
		return nil
	}

	if err := writeNode(typesDir, root); err != nil {
		return nil, 0, err
	}

	sort.Strings(generatedFiles)
	return generatedFiles, totalTypes, nil
}

type crossPkgImport struct {
	sourcePath string
	origName   string
	alias      string
}

type tsRenderContext struct {
	pkg          *ir.ScannedPackage
	pkgsByImport map[string]*ir.ScannedPackage
	imports      map[string]crossPkgImport // key: sourcePath + "#" + origName
	usedAliases  map[string]bool
}

func (c *tsRenderContext) registerImport(targetPkg *ir.ScannedPackage, typeName string) string {
	key := targetPkg.TSFilePath + "#" + typeName
	if existing, ok := c.imports[key]; ok {
		return existing.alias
	}

	alias := typeName
	// Disambiguate if alias collides with a locally declared type or another imported alias.
	if _, localExists := c.pkg.Types[alias]; localExists || c.usedAliases[alias] {
		base := ir.SanitizeIdentifier(filepath.Base(targetPkg.RelDir))
		if base != "" {
			alias = strings.ToUpper(base[:1]) + base[1:] + typeName
		}
		for i := 2; ; i++ {
			if _, exists := c.pkg.Types[alias]; !exists && !c.usedAliases[alias] {
				break
			}
			alias = fmt.Sprintf("%s%d", typeName, i)
		}
	}

	c.usedAliases[alias] = true
	c.imports[key] = crossPkgImport{
		sourcePath: targetPkg.TSFilePath,
		origName:   typeName,
		alias:      alias,
	}
	return alias
}

func renderScannedPackage(pkg *ir.ScannedPackage, pkgsByImport map[string]*ir.ScannedPackage) string {
	ctx := &tsRenderContext{
		pkg:          pkg,
		pkgsByImport: pkgsByImport,
		imports:      make(map[string]crossPkgImport),
		usedAliases:  make(map[string]bool),
	}

	var body strings.Builder
	for _, name := range pkg.TypeOrder {
		st := pkg.Types[name]
		body.WriteString("\n")
		body.WriteString(ctx.renderType(st))
	}

	if len(pkg.ExportedConstOrder) > 0 {
		body.WriteString("\n")
		for _, name := range pkg.ExportedConstOrder {
			sc := pkg.Consts[name]
			body.WriteString(fmt.Sprintf("export const %s = %s as const\n", sc.Name, sc.TSValue))
		}
	}

	if len(pkg.ExportedVarOrder) > 0 {
		for _, name := range pkg.ExportedVarOrder {
			sv := pkg.Vars[name]
			body.WriteString(fmt.Sprintf("\nexport const %s = %s as const\n", sv.Name, sv.TSValue))
		}
	}

	if len(pkg.ExportedFuncOrder) > 0 {
		for _, name := range pkg.ExportedFuncOrder {
			sf := pkg.Funcs[name]
			body.WriteString("\n")
			body.WriteString(sf.TSCode)
		}
	}

	var header strings.Builder
	header.WriteString(generatedFileHeader)

	if len(ctx.imports) > 0 {
		// Group imports by sourcePath for clean output.
		bySource := make(map[string][]crossPkgImport)
		for _, imp := range ctx.imports {
			bySource[imp.sourcePath] = append(bySource[imp.sourcePath], imp)
		}

		sources := make([]string, 0, len(bySource))
		for src := range bySource {
			sources = append(sources, src)
		}
		sort.Strings(sources)

		for _, src := range sources {
			imps := bySource[src]
			sort.Slice(imps, func(i, j int) bool {
				return imps[i].origName < imps[j].origName
			})
			var specifiers []string
			for _, imp := range imps {
				if imp.alias != imp.origName {
					specifiers = append(specifiers, fmt.Sprintf("%s as %s", imp.origName, imp.alias))
				} else {
					specifiers = append(specifiers, imp.origName)
				}
			}
			rel := relativeTSImport(pkg.TSFilePath, src)
			header.WriteString(fmt.Sprintf("import type { %s } from '%s'\n", strings.Join(specifiers, ", "), rel))
		}
	}

	return header.String() + body.String()
}

func (c *tsRenderContext) renderType(st *ir.ScannedType) string {
	typeParamsDecl := renderTypeParams(st.Spec.TypeParams)

	// Struct -> export interface Name<...> [extends ...] { ... }
	if structType, ok := st.Spec.Type.(*ast.StructType); ok {
		return c.renderStruct(st, structType, typeParamsDecl)
	}

	// Enum-like defined type with collected const literal values.
	if vals := ir.DedupeSorted(c.pkg.EnumValues[st.Name]); len(vals) > 0 {
		return fmt.Sprintf("export type %s%s = %s\n", st.Name, typeParamsDecl, strings.Join(vals, " | "))
	}

	// Alias or defined non-struct type.
	mapped := c.mapExpr(st.Spec.Type, st)
	return fmt.Sprintf("export type %s%s = %s\n", st.Name, typeParamsDecl, mapped)
}

func (c *tsRenderContext) renderStruct(st *ir.ScannedType, structType *ast.StructType, typeParamsDecl string) string {
	var (
		extendsList    []string
		extendsSeen    = make(map[string]bool)
		inlinedEmbeds  []ir.EmbeddedFieldDef
		explicitFields []ir.EmbeddedFieldDef
		explicitNames  = make(map[string]bool)
	)

	if structType.Fields != nil {
		for _, field := range structType.Fields.List {
			// Embedded (anonymous) field.
			if len(field.Names) == 0 {
				c.handleEmbeddedField(field.Type, st, &extendsList, extendsSeen, &inlinedEmbeds)
				continue
			}

			for _, nameIdent := range field.Names {
				if !ast.IsExported(nameIdent.Name) {
					continue
				}

				propName, optional, asString, skip := ir.ParseStructFieldTag(nameIdent.Name, field.Tag)
				if skip {
					continue
				}
				if explicitNames[propName] {
					continue
				}
				explicitNames[propName] = true

				tsType := c.mapExpr(field.Type, st)
				if asString {
					if strings.HasSuffix(tsType, " | null") {
						tsType = "string | null"
					} else {
						tsType = "string"
					}
				}

				explicitFields = append(explicitFields, ir.EmbeddedFieldDef{
					Name: propName,
					TSType: tsType,
					Optional: optional,
				})
			}
		}
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("export interface %s%s", st.Name, typeParamsDecl))
	if len(extendsList) > 0 {
		b.WriteString(" extends " + strings.Join(extendsList, ", "))
	}
	b.WriteString(" {\n")

	// Emit inlined embedded fields first (unless overridden by an explicit field).
	emitted := make(map[string]bool)
	for _, ef := range inlinedEmbeds {
		if explicitNames[ef.Name] || emitted[ef.Name] {
			continue
		}
		emitted[ef.Name] = true
		writeTSField(&b, ef)
	}
	for _, ef := range explicitFields {
		writeTSField(&b, ef)
	}

	b.WriteString("}\n")
	return b.String()
}

func (c *tsRenderContext) handleEmbeddedField(
	expr ast.Expr,
	st *ir.ScannedType,
	extendsList *[]string,
	extendsSeen map[string]bool,
	inlined *[]ir.EmbeddedFieldDef,
) {
	// Unwrap pointer embeds (e.g. *BaseModel).
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}

	switch t := expr.(type) {
	case *ast.Ident:
		if t.Name == st.Name {
			return
		}
		if localType, ok := c.pkg.Types[t.Name]; ok && localType.IsStruct {
			if !extendsSeen[t.Name] {
				extendsSeen[t.Name] = true
				*extendsList = append(*extendsList, t.Name)
			}
		}
	case *ast.SelectorExpr:
		pkgIdent, ok := t.X.(*ast.Ident)
		if !ok {
			return
		}
		qualified := pkgIdent.Name + "." + t.Sel.Name
		if defs, ok := ir.KnownEmbeddedStructs[qualified]; ok {
			*inlined = append(*inlined, defs...)
			return
		}
		if impPath, ok := st.Imports[pkgIdent.Name]; ok {
			if targetPkg, ok := c.pkgsByImport[impPath]; ok {
				if targetType, ok := targetPkg.Types[t.Sel.Name]; ok && targetType.IsStruct {
					alias := c.registerImport(targetPkg, t.Sel.Name)
					if !extendsSeen[alias] {
						extendsSeen[alias] = true
						*extendsList = append(*extendsList, alias)
					}
				}
			}
		}
	}
}

func writeTSField(b *strings.Builder, f ir.EmbeddedFieldDef) {
	key := formatTSPropertyName(f.Name)
	opt := ""
	if f.Optional {
		opt = "?"
	}
	b.WriteString(fmt.Sprintf("    %s%s: %s\n", key, opt, f.TSType))
}

func formatTSPropertyName(name string) string {
	if isValidTSPropertyIdent(name) {
		return name
	}
	return fmt.Sprintf("'%s'", ir.EscapeTSString(name))
}

func isValidTSPropertyIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if i == 0 {
			if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_' || r == '$') {
				return false
			}
		} else {
			if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '$') {
				return false
			}
		}
	}
	return true
}

func renderTypeParams(fl *ast.FieldList) string {
	if fl == nil || len(fl.List) == 0 {
		return ""
	}
	var params []string
	for _, f := range fl.List {
		for _, ident := range f.Names {
			params = append(params, ident.Name+" = unknown")
		}
	}
	if len(params) == 0 {
		return ""
	}
	return "<" + strings.Join(params, ", ") + ">"
}

func (c *tsRenderContext) mapExpr(expr ast.Expr, st *ir.ScannedType) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return c.mapIdent(t.Name, st)

	case *ast.StarExpr:
		inner := c.mapExpr(t.X, st)
		if inner == "unknown" || strings.HasSuffix(inner, "| null") {
			return inner
		}
		return inner + " | null"

	case *ast.ArrayType:
		// []byte serializes as base64 string in Go encoding/json.
		if ident, ok := t.Elt.(*ast.Ident); ok && ident.Name == "byte" && t.Len == nil {
			return "string"
		}
		elem := c.mapExpr(t.Elt, st)
		if strings.Contains(elem, " | ") {
			return fmt.Sprintf("(%s)[]", elem)
		}
		return elem + "[]"

	case *ast.MapType:
		key := c.mapExpr(t.Key, st)
		if key != "string" && key != "number" {
			key = "string"
		}
		val := c.mapExpr(t.Value, st)
		return fmt.Sprintf("Record<%s, %s>", key, val)

	case *ast.SelectorExpr:
		return c.mapSelector(t, st)

	case *ast.InterfaceType:
		return "unknown"

	case *ast.StructType:
		return c.mapInlineStruct(t, st)

	case *ast.IndexExpr:
		base := c.mapExpr(t.X, st)
		if base == "unknown" || base == "Record<string, unknown>" {
			return base
		}
		arg := c.mapExpr(t.Index, st)
		return fmt.Sprintf("%s<%s>", base, arg)

	case *ast.IndexListExpr:
		base := c.mapExpr(t.X, st)
		if base == "unknown" || base == "Record<string, unknown>" {
			return base
		}
		args := make([]string, len(t.Indices))
		for i, idx := range t.Indices {
			args[i] = c.mapExpr(idx, st)
		}
		return fmt.Sprintf("%s<%s>", base, strings.Join(args, ", "))

	default:
		return "unknown"
	}
}

func (c *tsRenderContext) mapIdent(name string, st *ir.ScannedType) string {
	switch name {
	case "string":
		return "string"
	case "bool":
		return "boolean"
	case "int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
		"float32", "float64", "byte", "rune":
		return "number"
	case "any":
		return "unknown"
	}

	if st.TypeParams[name] {
		return name
	}
	if _, ok := c.pkg.Types[name]; ok {
		return name
	}
	return "unknown"
}

func (c *tsRenderContext) mapSelector(sel *ast.SelectorExpr, st *ir.ScannedType) string {
	pkgIdent, ok := sel.X.(*ast.Ident)
	if !ok {
		return "unknown"
	}
	pkgName := pkgIdent.Name
	typeName := sel.Sel.Name
	qualified := pkgName + "." + typeName

	// Well-known stdlib, Goravel, GORM, PostgreSQL, and ecosystem types.
	switch qualified {
	case "time.Time",
		"carbon.DateTime", "carbon.Date", "carbon.Timestamp", "carbon.Carbon",
		"carbon.DateMilli", "carbon.DateMicro", "carbon.DateNano",
		"carbon.TimestampMilli", "carbon.TimestampMicro", "carbon.TimestampNano",
		"uuid.UUID", "ulid.ULID":
		return "string"
	case "time.Duration":
		return "number"
	case "sql.NullString", "sql.NullTime", "gorm.DeletedAt":
		return "string | null"
	case "sql.NullInt64", "sql.NullInt32", "sql.NullInt16", "sql.NullFloat64", "sql.NullByte":
		return "number | null"
	case "sql.NullBool":
		return "boolean | null"
	case "json.RawMessage", "datatypes.JSON":
		return "unknown"
	case "datatypes.JSONMap":
		return "Record<string, unknown>"
	case "pq.StringArray":
		return "string[]"
	case "pq.Int64Array", "pq.Int32Array", "pq.Float64Array":
		return "number[]"
	case "pq.BoolArray":
		return "boolean[]"
	case "decimal.Decimal":
		return "string | number"
	case "multipart.FileHeader":
		return "File"
	}

	// Cross-package reference to another scanned package.
	if impPath, ok := st.Imports[pkgName]; ok {
		if targetPkg, ok := c.pkgsByImport[impPath]; ok {
			if _, exists := targetPkg.Types[typeName]; exists {
				return c.registerImport(targetPkg, typeName)
			}
		}
	}

	return "Record<string, unknown>"
}

func (c *tsRenderContext) mapInlineStruct(stExpr *ast.StructType, st *ir.ScannedType) string {
	if stExpr.Fields == nil || len(stExpr.Fields.List) == 0 {
		return "Record<string, unknown>"
	}
	var fields []string
	for _, f := range stExpr.Fields.List {
		for _, nameIdent := range f.Names {
			if !ast.IsExported(nameIdent.Name) {
				continue
			}
			propName, optional, _, skip := ir.ParseStructFieldTag(nameIdent.Name, f.Tag)
			if skip {
				continue
			}
			opt := ""
			if optional {
				opt = "?"
			}
			fields = append(fields, fmt.Sprintf("%s%s: %s", formatTSPropertyName(propName), opt, c.mapExpr(f.Type, st)))
		}
	}
	if len(fields) == 0 {
		return "Record<string, unknown>"
	}
	return "{ " + strings.Join(fields, "; ") + " }"
}

