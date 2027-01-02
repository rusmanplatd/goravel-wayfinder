package typescript

import (
	"fmt"
	"go/ast"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

// generateSchemas scans Go models and FormRequest structs and emits Zod validation schemas
// under schemasDir mirroring the package directory layout of types/.
func generateSchemas(
	rootDir, schemasDir, typesDir, modulePrefix string,
	typePaths []string,
	pkgsByImport map[string]*ir.ScannedPackage,
) ([]string, int, error) {
	if rootDir == "" {
		rootDir = "."
	}
	if len(typePaths) == 0 {
		typePaths = ir.DefaultTypePaths
	}

	// Reuse already-scanned packages when types/ ran first; otherwise scan independently.
	if len(pkgsByImport) == 0 {
		dirs := ir.DiscoverTypeDirs(rootDir, typePaths)
		if len(dirs) == 0 {
			return nil, 0, nil
		}
		pkgsByImport = make(map[string]*ir.ScannedPackage, len(dirs))
		for _, dir := range dirs {
			pkg, err := ir.ParseGoPackageDir(dir, typesDir, modulePrefix)
			if err != nil {
				return nil, 0, err
			}
			if pkg == nil || len(pkg.Types) == 0 {
				continue
			}
			if pkg.ImportPath != "" {
				pkgsByImport[pkg.ImportPath] = pkg
			}
		}
	}
	if len(pkgsByImport) == 0 {
		return nil, 0, nil
	}

	// Determine eligible packages: all models packages, all packages containing a FormRequest,
	// and any scanned package referenced by them.
	eligible := make(map[string]*ir.ScannedPackage)
	var queue []*ir.ScannedPackage
	for _, pkg := range pkgsByImport {
		if packageHasDirSegment(pkg, "models") || packageHasFormRequest(pkg) {
			if _, ok := eligible[pkg.RelDir]; !ok {
				eligible[pkg.RelDir] = pkg
				queue = append(queue, pkg)
			}
		}
	}

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, st := range cur.Types {
			for _, refPkg := range referencedScannedPackages(st, pkgsByImport) {
				if _, ok := eligible[refPkg.RelDir]; !ok {
					eligible[refPkg.RelDir] = refPkg
					queue = append(queue, refPkg)
				}
			}
		}
	}

	if len(eligible) == 0 {
		return nil, 0, nil
	}

	schemaPathByRelDir := make(map[string]string, len(eligible))
	for relDir := range eligible {
		schemaPathByRelDir[relDir] = filepath.Join(schemasDir, filepath.FromSlash(relDir), "index.ts")
	}

	relDirs := make([]string, 0, len(eligible))
	for relDir := range eligible {
		relDirs = append(relDirs, relDir)
	}
	sort.Strings(relDirs)

	contentByRelDir := make(map[string]string, len(relDirs))
	totalSchemas := 0
	for _, relDir := range relDirs {
		pkg := eligible[relDir]
		content, count := renderSchemaPackage(pkg, pkgsByImport, eligible, schemaPathByRelDir)
		if count == 0 {
			continue
		}
		contentByRelDir[relDir] = content
		totalSchemas += count
	}

	if len(contentByRelDir) == 0 {
		return nil, 0, nil
	}

	// Build directory tree so intermediate directories get barrel index.ts files.
	type schemaDirNode struct {
		relDir   string
		content  string
		children map[string]*schemaDirNode
	}

	root := &schemaDirNode{children: make(map[string]*schemaDirNode)}
	for relDir, content := range contentByRelDir {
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
				child = &schemaDirNode{
					relDir:   strings.Join(curParts, "/"),
					children: make(map[string]*schemaDirNode),
				}
				node.children[part] = child
			}
			node = child
		}
		node.content = content
	}

	var generatedFiles []string
	var writeNode func(dirPath string, n *schemaDirNode) error
	writeNode = func(dirPath string, n *schemaDirNode) error {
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

	if err := writeNode(schemasDir, root); err != nil {
		return nil, 0, err
	}

	sort.Strings(generatedFiles)
	return generatedFiles, totalSchemas, nil
}

func packageHasDirSegment(pkg *ir.ScannedPackage, segment string) bool {
	for _, seg := range strings.Split(filepath.ToSlash(pkg.RelDir), "/") {
		if seg == segment {
			return true
		}
	}
	return false
}

func packageHasFormRequest(pkg *ir.ScannedPackage) bool {
	for _, st := range pkg.Types {
		if st.IsFormRequest {
			return true
		}
	}
	return false
}

func referencedScannedPackages(st *ir.ScannedType, pkgsByImport map[string]*ir.ScannedPackage) []*ir.ScannedPackage {
	seen := make(map[string]bool)
	var out []*ir.ScannedPackage
	ast.Inspect(st.Spec.Type, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		pkgIdent, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		impPath, ok := st.Imports[pkgIdent.Name]
		if !ok {
			return true
		}
		targetPkg, ok := pkgsByImport[impPath]
		if !ok || seen[targetPkg.RelDir] {
			return true
		}
		if _, exists := targetPkg.Types[sel.Sel.Name]; exists {
			seen[targetPkg.RelDir] = true
			out = append(out, targetPkg)
		}
		return true
	})
	return out
}

func schemaName(typeName string) string {
	return typeName + "Schema"
}

func genericSchemaFactoryName(typeName string) string {
	return "create" + typeName + "Schema"
}

func localSchemaIdent(st *ir.ScannedType) string {
	if len(st.TypeParams) > 0 {
		return genericSchemaFactoryName(st.Name)
	}
	return schemaName(st.Name)
}

func typeParamSchemaArg(paramName string) string {
	return strings.ToLower(paramName[:1]) + paramName[1:] + "Schema"
}

type zodRenderContext struct {
	pkg                *ir.ScannedPackage
	pkgsByImport       map[string]*ir.ScannedPackage
	eligible           map[string]*ir.ScannedPackage
	schemaPathByRelDir map[string]string
	currentSchemaPath  string
	imports            map[string]crossPkgImport
	usedAliases        map[string]bool
	declaredOrder      map[string]int
	currentIndex       int
}

func (c *zodRenderContext) registerImport(targetPkg *ir.ScannedPackage, st *ir.ScannedType) string {
	origName := localSchemaIdent(st)
	srcPath := c.schemaPathByRelDir[targetPkg.RelDir]
	key := srcPath + "#" + origName
	if existing, ok := c.imports[key]; ok {
		return existing.alias
	}

	alias := origName
	if c.localSchemaNameExists(alias) || c.usedAliases[alias] {
		base := ir.SanitizeIdentifier(filepath.Base(targetPkg.RelDir))
		if base != "" {
			alias = strings.ToUpper(base[:1]) + base[1:] + origName
		}
		for i := 2; ; i++ {
			if !c.localSchemaNameExists(alias) && !c.usedAliases[alias] {
				break
			}
			alias = fmt.Sprintf("%s%d", origName, i)
		}
	}

	c.usedAliases[alias] = true
	c.imports[key] = crossPkgImport{
		sourcePath: srcPath,
		origName:   origName,
		alias:      alias,
	}
	return alias
}

func (c *zodRenderContext) localSchemaNameExists(name string) bool {
	for _, st := range c.pkg.Types {
		if localSchemaIdent(st) == name {
			return true
		}
	}
	return false
}

// topologicalTypeOrder ensures local schemas are declared before types that reference them.
func topologicalTypeOrder(pkg *ir.ScannedPackage) []string {
	deps := make(map[string][]string, len(pkg.Types))
	for name, st := range pkg.Types {
		seen := make(map[string]bool)
		ast.Inspect(st.Spec.Type, func(n ast.Node) bool {
			ident, ok := n.(*ast.Ident)
			if !ok || ident.Name == name || seen[ident.Name] {
				return true
			}
			if _, exists := pkg.Types[ident.Name]; exists && !st.TypeParams[ident.Name] {
				seen[ident.Name] = true
				deps[name] = append(deps[name], ident.Name)
			}
			return true
		})
		sort.Strings(deps[name])
	}

	state := make(map[string]int, len(pkg.Types)) // 0=unvisited, 1=visiting, 2=done
	var order []string
	var visit func(name string)
	visit = func(name string) {
		if state[name] != 0 {
			return
		}
		state[name] = 1
		for _, d := range deps[name] {
			visit(d)
		}
		state[name] = 2
		order = append(order, name)
	}

	for _, name := range pkg.TypeOrder {
		visit(name)
	}
	return order
}

func renderSchemaPackage(
	pkg *ir.ScannedPackage,
	pkgsByImport map[string]*ir.ScannedPackage,
	eligible map[string]*ir.ScannedPackage,
	schemaPathByRelDir map[string]string,
) (string, int) {
	ctx := &zodRenderContext{
		pkg:                pkg,
		pkgsByImport:       pkgsByImport,
		eligible:           eligible,
		schemaPathByRelDir: schemaPathByRelDir,
		currentSchemaPath:  schemaPathByRelDir[pkg.RelDir],
		imports:            make(map[string]crossPkgImport),
		usedAliases:        make(map[string]bool),
	}

	order := topologicalTypeOrder(pkg)
	declaredOrder := make(map[string]int, len(order))
	for i, name := range order {
		declaredOrder[name] = i
	}
	ctx.declaredOrder = declaredOrder
	var body strings.Builder
	count := 0
	for i, name := range order {
		st := pkg.Types[name]
		if st == nil {
			continue
		}
		ctx.currentIndex = i
		body.WriteString("\n")
		body.WriteString(ctx.renderSchema(st))
		count++
	}

	var header strings.Builder
	header.WriteString(generatedFileHeader)
	header.WriteString("import { z } from 'zod'\n")

	if len(ctx.imports) > 0 {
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
			rel := relativeTSImport(ctx.currentSchemaPath, src)
			header.WriteString(fmt.Sprintf("import { %s } from '%s'\n", strings.Join(specifiers, ", "), rel))
		}
	}

	return header.String() + body.String(), count
}

func (c *zodRenderContext) renderSchema(st *ir.ScannedType) string {
	// Generic type -> factory function: export const createFooSchema = <T extends z.ZodTypeAny>(tSchema: T) => ...
	if st.Spec.TypeParams != nil && len(st.Spec.TypeParams.List) > 0 {
		var tsParams []string
		var fnArgs []string
		for _, f := range st.Spec.TypeParams.List {
			for _, ident := range f.Names {
				tsParams = append(tsParams, fmt.Sprintf("%s extends z.ZodTypeAny", ident.Name))
				fnArgs = append(fnArgs, fmt.Sprintf("%s: %s", typeParamSchemaArg(ident.Name), ident.Name))
			}
		}
		expr := c.renderTypeExpr(st)
		return fmt.Sprintf(
			"export const %s = <%s>(%s) => %s\n",
			genericSchemaFactoryName(st.Name),
			strings.Join(tsParams, ", "),
			strings.Join(fnArgs, ", "),
			expr,
		)
	}

	expr := c.renderTypeExpr(st)
	pureExpr := wrapPureSchemaExpr(expr)
	if strings.Contains(expr, "z.lazy(") || (!st.IsFormRequest && strings.Count(expr, "Schema") >= 4) {
		return fmt.Sprintf("export const %s: z.ZodTypeAny = %s\n", schemaName(st.Name), pureExpr)
	}
	return fmt.Sprintf("export const %s = %s\n", schemaName(st.Name), pureExpr)
}

// wrapPureSchemaExpr annotates top-level Zod schema call expressions with /*#__PURE__*/
// so bundlers (Vite/Rolldown/Rollup/esbuild) can tree-shake unused schemas.
func wrapPureSchemaExpr(expr string) string {
	trimmed := strings.TrimSpace(expr)
	openIdx := strings.IndexByte(trimmed, '(')
	if openIdx == -1 {
		return trimmed
	}

	// Check if the expression is a single top-level call (matching ')' is at the very end)
	// vs a chained call (e.g. z.string().min(1) where ')' closes before the end).
	depth := 0
	inSingle := false
	inDouble := false
	escaped := false
	closedAtEnd := false
	for i := openIdx; i < len(trimmed); i++ {
		ch := trimmed[i]
		if escaped {
			escaped = false
			continue
		}
		if inSingle {
			if ch == '\\' {
				escaped = true
			} else if ch == '\'' {
				inSingle = false
			}
			continue
		}
		if inDouble {
			if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inDouble = false
			}
			continue
		}
		switch ch {
		case '\'':
			inSingle = true
		case '"':
			inDouble = true
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				closedAtEnd = i == len(trimmed)-1
				i = len(trimmed) // break
			}
		}
	}

	if closedAtEnd {
		return "/*#__PURE__*/ " + trimmed
	}
	return "/*#__PURE__*/ (() => " + trimmed + ")()"
}

func (c *zodRenderContext) renderTypeExpr(st *ir.ScannedType) string {
	if structType, ok := st.Spec.Type.(*ast.StructType); ok {
		return c.renderStructSchema(st, structType)
	}

	if vals := ir.DedupeSorted(c.pkg.EnumValues[st.Name]); len(vals) > 0 {
		allStrings := true
		for _, v := range vals {
			if !strings.HasPrefix(v, "'") {
				allStrings = false
				break
			}
		}
		if allStrings {
			return fmt.Sprintf("z.enum([%s])", strings.Join(vals, ", "))
		}
		if len(vals) == 1 {
			return fmt.Sprintf("z.literal(%s)", vals[0])
		}
		lits := make([]string, len(vals))
		for i, v := range vals {
			lits[i] = fmt.Sprintf("z.literal(%s)", v)
		}
		return fmt.Sprintf("z.union([%s])", strings.Join(lits, ", "))
	}

	return c.mapExpr(st.Spec.Type, st)
}

type zodFieldDef struct {
	name     string
	zodExpr  string
	optional bool
}

func (c *zodRenderContext) renderStructSchema(st *ir.ScannedType, structType *ast.StructType) string {
	var (
		baseSchemas    []string
		baseSeen       = make(map[string]bool)
		inlinedEmbeds  []zodFieldDef
		explicitFields []zodFieldDef
		explicitNames  = make(map[string]bool)
	)

	if structType.Fields != nil {
		for _, field := range structType.Fields.List {
			if len(field.Names) == 0 {
				c.handleEmbeddedField(field.Type, st, &baseSchemas, baseSeen, &inlinedEmbeds)
				continue
			}

			for _, nameIdent := range field.Names {
				if !ast.IsExported(nameIdent.Name) {
					continue
				}

				propName, optional, asString, skip := ir.ParseStructFieldTag(nameIdent.Name, field.Tag)
				if skip || explicitNames[propName] {
					continue
				}
				explicitNames[propName] = true

				zodExpr := c.mapExpr(field.Type, st)
				if asString {
					if strings.HasSuffix(zodExpr, ".nullable()") {
						zodExpr = "z.string().nullable()"
					} else {
						zodExpr = "z.string()"
					}
				}

				if st.IsFormRequest {
					zodExpr, optional = applyFormRequestRules(propName, field.Type, zodExpr, st.Rules)
				}

				explicitFields = append(explicitFields, zodFieldDef{
					name:     propName,
					zodExpr:  zodExpr,
					optional: optional,
				})
			}
		}
	}

	// For FormRequest structs, also emit top-level rule keys not present as struct fields.
	if st.IsFormRequest && len(st.Rules) > 0 {
		var extraKeys []string
		for key := range st.Rules {
			if strings.Contains(key, ".") || explicitNames[key] {
				continue
			}
			extraKeys = append(extraKeys, key)
		}
		sort.Strings(extraKeys)
		for _, key := range extraKeys {
			explicitNames[key] = true
			zodExpr, optional := buildRuleOnlyZodExpr(st.Rules[key])
			explicitFields = append(explicitFields, zodFieldDef{
				name:     key,
				zodExpr:  zodExpr,
				optional: optional,
			})
		}
	}

	var allFields []zodFieldDef
	emitted := make(map[string]bool)
	for _, ef := range inlinedEmbeds {
		if explicitNames[ef.name] || emitted[ef.name] {
			continue
		}
		emitted[ef.name] = true
		allFields = append(allFields, ef)
	}
	allFields = append(allFields, explicitFields...)

	objExpr := renderZodObject(allFields)
	if len(baseSchemas) == 0 {
		return objExpr
	}

	expr := baseSchemas[0]
	for _, base := range baseSchemas[1:] {
		expr = fmt.Sprintf("(%s as z.ZodObject<any>).extend((%s as z.ZodObject<any>).shape)", expr, base)
	}
	if len(allFields) > 0 {
		return fmt.Sprintf("(%s as z.ZodObject<any>).extend({\n%s})", expr, renderZodFields(allFields))
	}
	return expr
}

func (c *zodRenderContext) handleEmbeddedField(
	expr ast.Expr,
	st *ir.ScannedType,
	baseSchemas *[]string,
	baseSeen map[string]bool,
	inlined *[]zodFieldDef,
) {
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}

	switch t := expr.(type) {
	case *ast.Ident:
		if t.Name == st.Name {
			return
		}
		if localType, ok := c.pkg.Types[t.Name]; ok && localType.IsStruct && len(localType.TypeParams) == 0 {
			name := schemaName(t.Name)
			if !baseSeen[name] {
				baseSeen[name] = true
				*baseSchemas = append(*baseSchemas, name)
			}
		}
	case *ast.SelectorExpr:
		pkgIdent, ok := t.X.(*ast.Ident)
		if !ok {
			return
		}
		qualified := pkgIdent.Name + "." + t.Sel.Name
		if defs, ok := ir.KnownEmbeddedStructs[qualified]; ok {
			for _, d := range defs {
				*inlined = append(*inlined, zodFieldDef{
					name:     d.Name,
					zodExpr:  tsLiteralTypeToZod(d.TSType),
					optional: d.Optional,
				})
			}
			return
		}
		if impPath, ok := st.Imports[pkgIdent.Name]; ok {
			if targetPkg, ok := c.pkgsByImport[impPath]; ok {
				if targetType, ok := targetPkg.Types[t.Sel.Name]; ok && targetType.IsStruct && len(targetType.TypeParams) == 0 {
					if _, ok := c.eligible[targetPkg.RelDir]; ok {
						alias := c.registerImport(targetPkg, targetType)
						if !baseSeen[alias] {
							baseSeen[alias] = true
							*baseSchemas = append(*baseSchemas, alias)
						}
					}
				}
			}
		}
	}
}

func tsLiteralTypeToZod(tsType string) string {
	switch tsType {
	case "number":
		return "z.number()"
	case "string":
		return "z.string()"
	case "string | null":
		return "z.string().nullable()"
	case "boolean":
		return "z.boolean()"
	default:
		return "z.unknown()"
	}
}

func renderZodObject(fields []zodFieldDef) string {
	if len(fields) == 0 {
		return "z.object({})"
	}
	return fmt.Sprintf("z.object({\n%s})", renderZodFields(fields))
}

func renderZodFields(fields []zodFieldDef) string {
	var b strings.Builder
	for _, f := range fields {
		expr := f.zodExpr
		if f.optional && !strings.HasSuffix(expr, ".optional()") {
			expr += ".optional()"
		}
		b.WriteString(fmt.Sprintf("    %s: %s,\n", formatTSPropertyName(f.name), expr))
	}
	return b.String()
}

func (c *zodRenderContext) mapExpr(expr ast.Expr, st *ir.ScannedType) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return c.mapIdent(t.Name, st)

	case *ast.StarExpr:
		inner := c.mapExpr(t.X, st)
		if inner == "z.unknown()" || strings.HasSuffix(inner, ".nullable()") {
			return inner
		}
		return inner + ".nullable()"

	case *ast.ArrayType:
		if ident, ok := t.Elt.(*ast.Ident); ok && ident.Name == "byte" && t.Len == nil {
			return "z.string()"
		}
		elem := c.mapExpr(t.Elt, st)
		return fmt.Sprintf("z.array(%s)", elem)

	case *ast.MapType:
		val := c.mapExpr(t.Value, st)
		return fmt.Sprintf("z.record(z.string(), %s)", val)

	case *ast.SelectorExpr:
		return c.mapSelector(t, st)

	case *ast.InterfaceType:
		return "z.unknown()"

	case *ast.StructType:
		return c.mapInlineStruct(t, st)

	case *ast.IndexExpr:
		base := c.mapExpr(t.X, st)
		if strings.HasPrefix(base, "create") && strings.HasSuffix(base, "Schema") {
			return fmt.Sprintf("%s(%s)", base, c.mapExpr(t.Index, st))
		}
		return "z.unknown()"

	case *ast.IndexListExpr:
		base := c.mapExpr(t.X, st)
		if strings.HasPrefix(base, "create") && strings.HasSuffix(base, "Schema") {
			args := make([]string, len(t.Indices))
			for i, idx := range t.Indices {
				args[i] = c.mapExpr(idx, st)
			}
			return fmt.Sprintf("%s(%s)", base, strings.Join(args, ", "))
		}
		return "z.unknown()"

	default:
		return "z.unknown()"
	}
}

func (c *zodRenderContext) mapIdent(name string, st *ir.ScannedType) string {
	switch name {
	case "string":
		return "z.string()"
	case "bool":
		return "z.boolean()"
	case "int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
		"float32", "float64", "byte", "rune":
		return "z.number()"
	case "any":
		return "z.unknown()"
	}

	if st.TypeParams[name] {
		return typeParamSchemaArg(name)
	}
	if localType, ok := c.pkg.Types[name]; ok {
		ident := localSchemaIdent(localType)
		if idx, exists := c.declaredOrder[localType.Name]; exists && idx >= c.currentIndex && len(localType.TypeParams) == 0 {
			return fmt.Sprintf("z.lazy((): z.ZodTypeAny => %s)", ident)
		}
		return ident
	}
	return "z.unknown()"
}

func (c *zodRenderContext) mapSelector(sel *ast.SelectorExpr, st *ir.ScannedType) string {
	pkgIdent, ok := sel.X.(*ast.Ident)
	if !ok {
		return "z.unknown()"
	}
	pkgName := pkgIdent.Name
	typeName := sel.Sel.Name
	qualified := pkgName + "." + typeName

	switch qualified {
	case "time.Time",
		"carbon.DateTime", "carbon.Date", "carbon.Timestamp", "carbon.Carbon",
		"carbon.DateMilli", "carbon.DateMicro", "carbon.DateNano",
		"carbon.TimestampMilli", "carbon.TimestampMicro", "carbon.TimestampNano",
		"uuid.UUID", "ulid.ULID":
		return "z.string()"
	case "time.Duration":
		return "z.number()"
	case "sql.NullString", "sql.NullTime", "gorm.DeletedAt":
		return "z.string().nullable()"
	case "sql.NullInt64", "sql.NullInt32", "sql.NullInt16", "sql.NullFloat64", "sql.NullByte":
		return "z.number().nullable()"
	case "sql.NullBool":
		return "z.boolean().nullable()"
	case "json.RawMessage", "datatypes.JSON":
		return "z.unknown()"
	case "datatypes.JSONMap":
		return "z.record(z.string(), z.unknown())"
	case "pq.StringArray":
		return "z.array(z.string())"
	case "pq.Int64Array", "pq.Int32Array", "pq.Float64Array":
		return "z.array(z.number())"
	case "pq.BoolArray":
		return "z.array(z.boolean())"
	case "decimal.Decimal":
		return "z.union([z.string(), z.number()])"
	case "multipart.FileHeader":
		return "z.instanceof(File)"
	}

	if impPath, ok := st.Imports[pkgName]; ok {
		if targetPkg, ok := c.pkgsByImport[impPath]; ok {
			if targetType, exists := targetPkg.Types[typeName]; exists {
				if _, ok := c.eligible[targetPkg.RelDir]; ok {
					return c.registerImport(targetPkg, targetType)
				}
			}
		}
	}

	return "z.record(z.string(), z.unknown())"
}

func (c *zodRenderContext) mapInlineStruct(stExpr *ast.StructType, st *ir.ScannedType) string {
	if stExpr.Fields == nil || len(stExpr.Fields.List) == 0 {
		return "z.record(z.string(), z.unknown())"
	}
	var fields []zodFieldDef
	for _, f := range stExpr.Fields.List {
		for _, nameIdent := range f.Names {
			if !ast.IsExported(nameIdent.Name) {
				continue
			}
			propName, optional, _, skip := ir.ParseStructFieldTag(nameIdent.Name, f.Tag)
			if skip {
				continue
			}
			fields = append(fields, zodFieldDef{
				name:     propName,
				zodExpr:  c.mapExpr(f.Type, st),
				optional: optional,
			})
		}
	}
	if len(fields) == 0 {
		return "z.record(z.string(), z.unknown())"
	}
	return renderZodObject(fields)
}

func applyFormRequestRules(propName string, fieldType ast.Expr, baseZod string, rules map[string][]string) (string, bool) {
	fieldRules := rules[propName]
	wildcardRules := rules[propName+".*"]
	nestedPrefix := propName + ".*."

	var nestedRules []struct {
		key    string
		tokens []string
	}
	for k, toks := range rules {
		if strings.HasPrefix(k, nestedPrefix) {
			sub := strings.TrimPrefix(k, nestedPrefix)
			if sub != "" && !strings.Contains(sub, ".") {
				nestedRules = append(nestedRules, struct {
					key    string
					tokens []string
				}{key: sub, tokens: toks})
			}
		}
	}
	sort.Slice(nestedRules, func(i, j int) bool {
		return nestedRules[i].key < nestedRules[j].key
	})

	// Apply wildcard element rules (e.g. "tags.*": "required|string") onto z.array(...)
	expr := baseZod
	if _, isArray := fieldType.(*ast.ArrayType); isArray && strings.HasPrefix(expr, "z.array(") && strings.HasSuffix(expr, ")") {
		inner := strings.TrimSuffix(strings.TrimPrefix(expr, "z.array("), ")")
		if len(wildcardRules) > 0 {
			inner, _ = applyRuleTokens(inner, wildcardRules, true)
		}
		if len(nestedRules) > 0 && strings.HasSuffix(inner, "Schema") {
			var extFields []zodFieldDef
			for _, nr := range nestedRules {
				subExpr, subOpt := buildRuleOnlyZodExpr(nr.tokens)
				extFields = append(extFields, zodFieldDef{
					name:     nr.key,
					zodExpr:  subExpr,
					optional: subOpt,
				})
			}
			inner = fmt.Sprintf("(%s as z.ZodObject<any>).extend({\n%s})", inner, renderZodFields(extFields))
		}
		expr = fmt.Sprintf("z.array(%s)", inner)
	}

	if len(fieldRules) == 0 {
		return expr, true
	}

	return applyRuleTokens(expr, fieldRules, false)
}

func buildRuleOnlyZodExpr(tokens []string) (string, bool) {
	base := inferBaseZodFromRules(tokens)
	return applyRuleTokens(base, tokens, false)
}

func inferBaseZodFromRules(tokens []string) string {
	for _, tok := range tokens {
		name, _, _ := strings.Cut(tok, ":")
		switch name {
		case "int", "integer", "uint", "numeric", "float", "number":
			return "z.number()"
		case "bool", "boolean":
			return "z.boolean()"
		case "array", "slice":
			return "z.array(z.unknown())"
		case "map":
			return "z.record(z.string(), z.unknown())"
		case "string", "email", "url", "uuid", "date", "json", "trim", "alpha", "alpha_num", "alpha_dash", "ip", "ipv4", "ipv6", "regex", "starts_with", "ends_with":
			return "z.string()"
		}
	}
	return "z.unknown()"
}

func applyRuleTokens(baseExpr string, tokens []string, isElement bool) (string, bool) {
	expr := baseExpr
	required := false
	sometimes := false
	nullable := false

	isNullable := strings.HasSuffix(expr, ".nullable()")
	if isNullable {
		expr = strings.TrimSuffix(expr, ".nullable()")
		nullable = true
	}

	isString := strings.HasPrefix(expr, "z.string(")
	isNumber := strings.HasPrefix(expr, "z.number(")
	isArray := strings.HasPrefix(expr, "z.array(")

	var constraints []string

	for _, tok := range tokens {
		name, arg, hasArg := strings.Cut(tok, ":")
		name = strings.ToLower(strings.TrimSpace(name))
		arg = strings.TrimSpace(arg)

		switch name {
		case "required":
			required = true
		case "sometimes", "optional":
			sometimes = true
		case "nullable":
			nullable = true
		case "string":
			if !isString && expr == "z.unknown()" {
				expr = "z.string()"
				isString = true
			}
		case "int", "integer":
			if isNumber {
				constraints = append(constraints, ".int()")
			} else if expr == "z.unknown()" {
				expr = "z.number().int()"
				isNumber = true
			}
		case "uint":
			if isNumber {
				constraints = append(constraints, ".int().nonnegative()")
			} else if expr == "z.unknown()" {
				expr = "z.number().int().nonnegative()"
				isNumber = true
			}
		case "numeric", "float", "number":
			if !isNumber && expr == "z.unknown()" {
				expr = "z.number()"
				isNumber = true
			}
		case "bool", "boolean":
			if expr == "z.unknown()" {
				expr = "z.boolean()"
			}
		case "map":
			if expr == "z.unknown()" {
				expr = "z.record(z.string(), z.unknown())"
			}
		case "trim":
			if isString {
				constraints = append(constraints, ".trim()")
			}
		case "date":
			if isString {
				constraints = append(constraints, ".refine((v) => !Number.isNaN(Date.parse(v)), { message: 'Invalid date' })")
			}
		case "json":
			if isString {
				constraints = append(constraints, ".refine((v) => { try { JSON.parse(v); return true } catch { return false } }, { message: 'Invalid JSON' })")
			}
		case "email":
			if isString {
				constraints = append(constraints, ".email()")
			}
		case "url":
			if isString {
				constraints = append(constraints, ".url()")
			}
		case "uuid":
			if isString {
				constraints = append(constraints, ".uuid()")
			}
		case "ip":
			if isString {
				expr = "z.union([z.ipv4(), z.ipv6()])"
				isString = false
				constraints = nil
			}
		case "ipv4":
			if isString {
				expr = "z.ipv4()"
				isString = false
				constraints = nil
			}
		case "ipv6":
			if isString {
				expr = "z.ipv6()"
				isString = false
				constraints = nil
			}
		case "alpha":
			if isString {
				constraints = append(constraints, ".regex(/^[A-Za-z]+$/)")
			}
		case "alpha_num":
			if isString {
				constraints = append(constraints, ".regex(/^[A-Za-z0-9]+$/)")
			}
		case "alpha_dash":
			if isString {
				constraints = append(constraints, ".regex(/^[A-Za-z0-9_-]+$/)")
			}
		case "min", "min_len":
			if hasArg && isNumericArg(arg) && (isString || isNumber || isArray) {
				constraints = append(constraints, fmt.Sprintf(".min(%s)", arg))
			}
		case "max", "max_len":
			if hasArg && isNumericArg(arg) && (isString || isNumber || isArray) {
				constraints = append(constraints, fmt.Sprintf(".max(%s)", arg))
			}
		case "size", "len", "str_len":
			if hasArg && isNumericArg(arg) {
				if isString || isArray {
					constraints = append(constraints, fmt.Sprintf(".length(%s)", arg))
				} else if isNumber {
					constraints = append(constraints, fmt.Sprintf(".min(%s).max(%s)", arg, arg))
				}
			}
		case "between":
			if hasArg {
				parts := strings.SplitN(arg, ",", 2)
				if len(parts) == 2 && isNumericArg(parts[0]) && isNumericArg(parts[1]) && (isString || isNumber || isArray) {
					constraints = append(constraints, fmt.Sprintf(".min(%s).max(%s)", strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])))
				}
			}
		case "gt":
			if hasArg && isNumericArg(arg) && isNumber {
				constraints = append(constraints, fmt.Sprintf(".gt(%s)", arg))
			}
		case "gte":
			if hasArg && isNumericArg(arg) && isNumber {
				constraints = append(constraints, fmt.Sprintf(".gte(%s)", arg))
			}
		case "lt":
			if hasArg && isNumericArg(arg) && isNumber {
				constraints = append(constraints, fmt.Sprintf(".lt(%s)", arg))
			}
		case "lte":
			if hasArg && isNumericArg(arg) && isNumber {
				constraints = append(constraints, fmt.Sprintf(".lte(%s)", arg))
			}
		case "starts_with":
			if hasArg && isString {
				constraints = append(constraints, fmt.Sprintf(".startsWith('%s')", ir.EscapeTSString(arg)))
			}
		case "ends_with":
			if hasArg && isString {
				constraints = append(constraints, fmt.Sprintf(".endsWith('%s')", ir.EscapeTSString(arg)))
			}
		case "regex":
			if hasArg && isString {
				constraints = append(constraints, fmt.Sprintf(".regex(new RegExp('%s'))", ir.EscapeTSString(arg)))
			}
		case "in":
			if hasArg && isString {
				vals := splitCSVArgs(arg)
				hasDynamicPlaceholder := false
				for _, v := range vals {
					if v == "_" {
						hasDynamicPlaceholder = true
						break
					}
				}
				if len(vals) > 0 && !hasDynamicPlaceholder {
					quoted := make([]string, len(vals))
					for i, v := range vals {
						quoted[i] = fmt.Sprintf("'%s'", ir.EscapeTSString(v))
					}
					expr = fmt.Sprintf("z.enum([%s])", strings.Join(quoted, ", "))
					isString = false
					constraints = nil
				}
			}
		case "not_in":
			if hasArg && (isString || isNumber) {
				vals := splitCSVArgs(arg)
				hasDynamicPlaceholder := false
				for _, v := range vals {
					if v == "_" {
						hasDynamicPlaceholder = true
						break
					}
				}
				if len(vals) > 0 && !hasDynamicPlaceholder {
					quoted := make([]string, len(vals))
					for i, v := range vals {
						if isNumber && isNumericArg(v) {
							quoted[i] = v
						} else {
							quoted[i] = fmt.Sprintf("'%s'", ir.EscapeTSString(v))
						}
					}
					constraints = append(constraints, fmt.Sprintf(".refine((v) => ![%s].includes(v))", strings.Join(quoted, ", ")))
				}
			}
		}
	}

	// Required string fields must be non-empty unless an explicit min/length/regex/enum constraint is already present.
	if required && isString && !hasMinConstraint(constraints) {
		constraints = append([]string{".min(1)"}, constraints...)
	}

	expr += strings.Join(constraints, "")
	if nullable {
		expr += ".nullable()"
	}

	optional := false
	if !isElement {
		if sometimes || !required {
			optional = true
		}
	}
	return expr, optional
}

func hasMinConstraint(constraints []string) bool {
	for _, c := range constraints {
		if strings.HasPrefix(c, ".min(") || strings.HasPrefix(c, ".length(") || strings.HasPrefix(c, ".email(") || strings.HasPrefix(c, ".url(") || strings.HasPrefix(c, ".uuid(") || strings.HasPrefix(c, ".regex(") {
			return true
		}
	}
	return false
}

func isNumericArg(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}

func splitCSVArgs(arg string) []string {
	parts := strings.Split(arg, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
