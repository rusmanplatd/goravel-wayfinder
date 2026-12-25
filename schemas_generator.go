package wayfinder

import (
	"fmt"
	"go/ast"
	"go/token"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// extractFormRequestRules inspects a Go method declaration and returns the receiver
// type name and parsed validation rules map if it matches Goravel's FormRequest.Rules signature.
func extractFormRequestRules(fn *ast.FuncDecl) (string, map[string][]string, bool) {
	if fn == nil || fn.Name == nil || fn.Name.Name != "Rules" {
		return "", nil, false
	}
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return "", nil, false
	}
	if fn.Type == nil || fn.Type.Results == nil || len(fn.Type.Results.List) != 1 {
		return "", nil, false
	}
	if !isStringAnyMapExpr(fn.Type.Results.List[0].Type) {
		return "", nil, false
	}

	recvName := extractReceiverTypeName(fn.Recv.List[0].Type)
	if recvName == "" {
		return "", nil, false
	}
	if fn.Body == nil {
		return recvName, nil, true
	}

	localMaps := make(map[string]*ast.CompositeLit)
	localVars := make(map[string][]string)
	extraMapRules := make(map[string]map[string][]string)
	var returnLit *ast.CompositeLit
	var returnMapVar string

	for _, stmt := range fn.Body.List {
		switch s := stmt.(type) {
		case *ast.AssignStmt:
			if len(s.Lhs) == 1 && len(s.Rhs) == 1 {
				switch lhs := s.Lhs[0].(type) {
				case *ast.Ident:
					if cl, ok := unwrapCompositeLit(s.Rhs[0]); ok && isStringAnyMapExpr(cl.Type) {
						localMaps[lhs.Name] = cl
					} else if tokens := extractRuleTokens(s.Rhs[0], localVars); len(tokens) > 0 {
						localVars[lhs.Name] = tokens
					}
				case *ast.IndexExpr:
					if mapIdent, ok := lhs.X.(*ast.Ident); ok {
						if key, ok := extractStringLiteral(lhs.Index); ok && key != "" {
							if tokens := extractRuleTokens(s.Rhs[0], localVars); len(tokens) > 0 {
								if extraMapRules[mapIdent.Name] == nil {
									extraMapRules[mapIdent.Name] = make(map[string][]string)
								}
								extraMapRules[mapIdent.Name][key] = tokens
							}
						}
					}
				}
			}
		case *ast.ReturnStmt:
			if len(s.Results) == 1 {
				if cl, ok := unwrapCompositeLit(s.Results[0]); ok {
					returnLit = cl
				} else if ident, ok := s.Results[0].(*ast.Ident); ok {
					if cl, exists := localMaps[ident.Name]; exists {
						returnLit = cl
						returnMapVar = ident.Name
					}
				}
			}
		}
	}

	if returnLit == nil {
		return recvName, nil, true
	}

	rules := make(map[string][]string, len(returnLit.Elts))
	for _, elt := range returnLit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := extractStringLiteral(kv.Key)
		if !ok || key == "" {
			continue
		}
		if tokens := extractRuleTokens(kv.Value, localVars); len(tokens) > 0 {
			rules[key] = tokens
		}
	}
	if returnMapVar != "" {
		for k, toks := range extraMapRules[returnMapVar] {
			rules[k] = toks
		}
	}

	return recvName, rules, true
}

func isStringAnyMapExpr(expr ast.Expr) bool {
	mt, ok := expr.(*ast.MapType)
	if !ok {
		return false
	}
	keyIdent, ok := mt.Key.(*ast.Ident)
	if !ok || keyIdent.Name != "string" {
		return false
	}
	if valIdent, ok := mt.Value.(*ast.Ident); ok && valIdent.Name == "any" {
		return true
	}
	if iface, ok := mt.Value.(*ast.InterfaceType); ok && (iface.Methods == nil || len(iface.Methods.List) == 0) {
		return true
	}
	return false
}

func unwrapCompositeLit(expr ast.Expr) (*ast.CompositeLit, bool) {
	if p, ok := expr.(*ast.ParenExpr); ok {
		return unwrapCompositeLit(p.X)
	}
	cl, ok := expr.(*ast.CompositeLit)
	return cl, ok
}

func extractStringLiteral(expr ast.Expr) (string, bool) {
	bl, ok := expr.(*ast.BasicLit)
	if !ok || bl.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(bl.Value)
	if err != nil {
		return "", false
	}
	return s, true
}

func extractRuleTokens(expr ast.Expr, localVars map[string][]string) []string {
	if p, ok := expr.(*ast.ParenExpr); ok {
		return extractRuleTokens(p.X, localVars)
	}
	if s, ok := extractRuleStringExpr(expr); ok {
		return splitRuleString(s)
	}
	if ident, ok := expr.(*ast.Ident); ok && localVars != nil {
		if toks, exists := localVars[ident.Name]; exists {
			return toks
		}
	}
	if call, ok := expr.(*ast.CallExpr); ok {
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
			if pkgIdent, ok := sel.X.(*ast.Ident); ok {
				if pkgIdent.Name == "fmt" && sel.Sel.Name == "Sprintf" && len(call.Args) >= 1 {
					if s, ok := extractRuleStringExpr(call.Args[0]); ok {
						return splitRuleString(s)
					}
				}
				if pkgIdent.Name == "strings" && sel.Sel.Name == "Join" && len(call.Args) == 2 {
					return extractRuleTokens(call.Args[0], localVars)
				}
			}
		}
	}
	if cl, ok := unwrapCompositeLit(expr); ok {
		var tokens []string
		for _, elt := range cl.Elts {
			tokens = append(tokens, extractRuleTokens(elt, localVars)...)
		}
		return tokens
	}
	return nil
}

// extractRuleStringExpr evaluates a string literal or string concatenation (`+`)
// containing dynamic expressions (such as table names or IDs), substituting "_"
// for non-literal operands so static rule tokens (e.g. "required|uuid|exists:...")
// are preserved.
func extractRuleStringExpr(expr ast.Expr) (string, bool) {
	if p, ok := expr.(*ast.ParenExpr); ok {
		return extractRuleStringExpr(p.X)
	}
	if s, ok := extractStringLiteral(expr); ok {
		return s, true
	}
	if bin, ok := expr.(*ast.BinaryExpr); ok && bin.Op == token.ADD {
		ls, lok := extractRuleStringExpr(bin.X)
		rs, rok := extractRuleStringExpr(bin.Y)
		if !lok && !rok {
			return "", false
		}
		if !lok {
			ls = "_"
		}
		if !rok {
			rs = "_"
		}
		return ls + rs, true
	}
	return "", false
}

func splitRuleString(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, "|")
	tokens := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			tokens = append(tokens, p)
		}
	}
	return tokens
}

// generateSchemas scans Go models and FormRequest structs and emits Zod validation schemas
// under schemasDir mirroring the package directory layout of types/.
func generateSchemas(
	rootDir, schemasDir, typesDir, modulePrefix string,
	typePaths []string,
	pkgsByImport map[string]*scannedPackage,
) ([]string, int, error) {
	if rootDir == "" {
		rootDir = "."
	}
	if len(typePaths) == 0 {
		typePaths = DefaultTypePaths
	}

	// Reuse already-scanned packages when types/ ran first; otherwise scan independently.
	if len(pkgsByImport) == 0 {
		dirs := discoverTypeDirs(rootDir, typePaths)
		if len(dirs) == 0 {
			return nil, 0, nil
		}
		pkgsByImport = make(map[string]*scannedPackage, len(dirs))
		for _, dir := range dirs {
			pkg, err := parseGoPackageDir(dir, typesDir, modulePrefix)
			if err != nil {
				return nil, 0, err
			}
			if pkg == nil || len(pkg.types) == 0 {
				continue
			}
			if pkg.importPath != "" {
				pkgsByImport[pkg.importPath] = pkg
			}
		}
	}
	if len(pkgsByImport) == 0 {
		return nil, 0, nil
	}

	// Determine eligible packages: all models packages, all packages containing a FormRequest,
	// and any scanned package referenced by them.
	eligible := make(map[string]*scannedPackage)
	var queue []*scannedPackage
	for _, pkg := range pkgsByImport {
		if packageHasDirSegment(pkg, "models") || packageHasFormRequest(pkg) {
			if _, ok := eligible[pkg.relDir]; !ok {
				eligible[pkg.relDir] = pkg
				queue = append(queue, pkg)
			}
		}
	}

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, st := range cur.types {
			for _, refPkg := range referencedScannedPackages(st, pkgsByImport) {
				if _, ok := eligible[refPkg.relDir]; !ok {
					eligible[refPkg.relDir] = refPkg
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
				alias := SanitizeIdentifier(name)
				importPath := "./" + name
				if name == "index" {
					importPath = "./index/index"
				}
				b.WriteString(fmt.Sprintf("export * as %s from '%s'\n", alias, importPath))
			}
		}

		if n.content != "" || len(childNames) > 0 {
			indexPath := filepath.Join(dirPath, "index.ts")
			if err := writeFileWithDirs(indexPath, b.String()); err != nil {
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

func packageHasDirSegment(pkg *scannedPackage, segment string) bool {
	for _, seg := range strings.Split(filepath.ToSlash(pkg.relDir), "/") {
		if seg == segment {
			return true
		}
	}
	return false
}

func packageHasFormRequest(pkg *scannedPackage) bool {
	for _, st := range pkg.types {
		if st.isFormRequest {
			return true
		}
	}
	return false
}

func referencedScannedPackages(st *scannedType, pkgsByImport map[string]*scannedPackage) []*scannedPackage {
	seen := make(map[string]bool)
	var out []*scannedPackage
	ast.Inspect(st.spec.Type, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		pkgIdent, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		impPath, ok := st.imports[pkgIdent.Name]
		if !ok {
			return true
		}
		targetPkg, ok := pkgsByImport[impPath]
		if !ok || seen[targetPkg.relDir] {
			return true
		}
		if _, exists := targetPkg.types[sel.Sel.Name]; exists {
			seen[targetPkg.relDir] = true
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

func localSchemaIdent(st *scannedType) string {
	if len(st.typeParams) > 0 {
		return genericSchemaFactoryName(st.name)
	}
	return schemaName(st.name)
}

func typeParamSchemaArg(paramName string) string {
	return strings.ToLower(paramName[:1]) + paramName[1:] + "Schema"
}

type zodRenderContext struct {
	pkg                *scannedPackage
	pkgsByImport       map[string]*scannedPackage
	eligible           map[string]*scannedPackage
	schemaPathByRelDir map[string]string
	currentSchemaPath  string
	imports            map[string]crossPkgImport
	usedAliases        map[string]bool
	declaredOrder      map[string]int
	currentIndex       int
}

func (c *zodRenderContext) registerImport(targetPkg *scannedPackage, st *scannedType) string {
	origName := localSchemaIdent(st)
	srcPath := c.schemaPathByRelDir[targetPkg.relDir]
	key := srcPath + "#" + origName
	if existing, ok := c.imports[key]; ok {
		return existing.alias
	}

	alias := origName
	if c.localSchemaNameExists(alias) || c.usedAliases[alias] {
		base := SanitizeIdentifier(filepath.Base(targetPkg.relDir))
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
	for _, st := range c.pkg.types {
		if localSchemaIdent(st) == name {
			return true
		}
	}
	return false
}

// topologicalTypeOrder ensures local schemas are declared before types that reference them.
func topologicalTypeOrder(pkg *scannedPackage) []string {
	deps := make(map[string][]string, len(pkg.types))
	for name, st := range pkg.types {
		seen := make(map[string]bool)
		ast.Inspect(st.spec.Type, func(n ast.Node) bool {
			ident, ok := n.(*ast.Ident)
			if !ok || ident.Name == name || seen[ident.Name] {
				return true
			}
			if _, exists := pkg.types[ident.Name]; exists && !st.typeParams[ident.Name] {
				seen[ident.Name] = true
				deps[name] = append(deps[name], ident.Name)
			}
			return true
		})
		sort.Strings(deps[name])
	}

	state := make(map[string]int, len(pkg.types)) // 0=unvisited, 1=visiting, 2=done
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

	for _, name := range pkg.typeOrder {
		visit(name)
	}
	return order
}

func renderSchemaPackage(
	pkg *scannedPackage,
	pkgsByImport map[string]*scannedPackage,
	eligible map[string]*scannedPackage,
	schemaPathByRelDir map[string]string,
) (string, int) {
	ctx := &zodRenderContext{
		pkg:                pkg,
		pkgsByImport:       pkgsByImport,
		eligible:           eligible,
		schemaPathByRelDir: schemaPathByRelDir,
		currentSchemaPath:  schemaPathByRelDir[pkg.relDir],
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
		st := pkg.types[name]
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

func (c *zodRenderContext) renderSchema(st *scannedType) string {
	// Generic type -> factory function: export const createFooSchema = <T extends z.ZodTypeAny>(tSchema: T) => ...
	if st.spec.TypeParams != nil && len(st.spec.TypeParams.List) > 0 {
		var tsParams []string
		var fnArgs []string
		for _, f := range st.spec.TypeParams.List {
			for _, ident := range f.Names {
				tsParams = append(tsParams, fmt.Sprintf("%s extends z.ZodTypeAny", ident.Name))
				fnArgs = append(fnArgs, fmt.Sprintf("%s: %s", typeParamSchemaArg(ident.Name), ident.Name))
			}
		}
		expr := c.renderTypeExpr(st)
		return fmt.Sprintf(
			"export const %s = <%s>(%s) => %s\n",
			genericSchemaFactoryName(st.name),
			strings.Join(tsParams, ", "),
			strings.Join(fnArgs, ", "),
			expr,
		)
	}

	expr := c.renderTypeExpr(st)
	pureExpr := wrapPureSchemaExpr(expr)
	if strings.Contains(expr, "z.lazy(") || (!st.isFormRequest && strings.Count(expr, "Schema") >= 4) {
		return fmt.Sprintf("export const %s: z.ZodTypeAny = %s\n", schemaName(st.name), pureExpr)
	}
	return fmt.Sprintf("export const %s = %s\n", schemaName(st.name), pureExpr)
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

func (c *zodRenderContext) renderTypeExpr(st *scannedType) string {
	if structType, ok := st.spec.Type.(*ast.StructType); ok {
		return c.renderStructSchema(st, structType)
	}

	if vals := dedupeSorted(c.pkg.enumValues[st.name]); len(vals) > 0 {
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

	return c.mapExpr(st.spec.Type, st)
}

type zodFieldDef struct {
	name     string
	zodExpr  string
	optional bool
}

func (c *zodRenderContext) renderStructSchema(st *scannedType, structType *ast.StructType) string {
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

				propName, optional, asString, skip := parseStructFieldTag(nameIdent.Name, field.Tag)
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

				if st.isFormRequest {
					zodExpr, optional = applyFormRequestRules(propName, field.Type, zodExpr, st.rules)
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
	if st.isFormRequest && len(st.rules) > 0 {
		var extraKeys []string
		for key := range st.rules {
			if strings.Contains(key, ".") || explicitNames[key] {
				continue
			}
			extraKeys = append(extraKeys, key)
		}
		sort.Strings(extraKeys)
		for _, key := range extraKeys {
			explicitNames[key] = true
			zodExpr, optional := buildRuleOnlyZodExpr(st.rules[key])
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
		expr = fmt.Sprintf("%s.extend(%s.shape)", expr, base)
	}
	if len(allFields) > 0 {
		return fmt.Sprintf("%s.extend({\n%s})", expr, renderZodFields(allFields))
	}
	return expr
}

func (c *zodRenderContext) handleEmbeddedField(
	expr ast.Expr,
	st *scannedType,
	baseSchemas *[]string,
	baseSeen map[string]bool,
	inlined *[]zodFieldDef,
) {
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}

	switch t := expr.(type) {
	case *ast.Ident:
		if t.Name == st.name {
			return
		}
		if localType, ok := c.pkg.types[t.Name]; ok && localType.isStruct && len(localType.typeParams) == 0 {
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
		if defs, ok := knownEmbeddedStructs[qualified]; ok {
			for _, d := range defs {
				*inlined = append(*inlined, zodFieldDef{
					name:     d.name,
					zodExpr:  tsLiteralTypeToZod(d.tsType),
					optional: d.optional,
				})
			}
			return
		}
		if impPath, ok := st.imports[pkgIdent.Name]; ok {
			if targetPkg, ok := c.pkgsByImport[impPath]; ok {
				if targetType, ok := targetPkg.types[t.Sel.Name]; ok && targetType.isStruct && len(targetType.typeParams) == 0 {
					if _, ok := c.eligible[targetPkg.relDir]; ok {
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

func (c *zodRenderContext) mapExpr(expr ast.Expr, st *scannedType) string {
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

func (c *zodRenderContext) mapIdent(name string, st *scannedType) string {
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

	if st.typeParams[name] {
		return typeParamSchemaArg(name)
	}
	if localType, ok := c.pkg.types[name]; ok {
		ident := localSchemaIdent(localType)
		if idx, exists := c.declaredOrder[localType.name]; exists && idx >= c.currentIndex && len(localType.typeParams) == 0 {
			return fmt.Sprintf("z.lazy((): z.ZodTypeAny => %s)", ident)
		}
		return ident
	}
	return "z.unknown()"
}

func (c *zodRenderContext) mapSelector(sel *ast.SelectorExpr, st *scannedType) string {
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

	if impPath, ok := st.imports[pkgName]; ok {
		if targetPkg, ok := c.pkgsByImport[impPath]; ok {
			if targetType, exists := targetPkg.types[typeName]; exists {
				if _, ok := c.eligible[targetPkg.relDir]; ok {
					return c.registerImport(targetPkg, targetType)
				}
			}
		}
	}

	return "z.record(z.string(), z.unknown())"
}

func (c *zodRenderContext) mapInlineStruct(stExpr *ast.StructType, st *scannedType) string {
	if stExpr.Fields == nil || len(stExpr.Fields.List) == 0 {
		return "z.record(z.string(), z.unknown())"
	}
	var fields []zodFieldDef
	for _, f := range stExpr.Fields.List {
		for _, nameIdent := range f.Names {
			if !ast.IsExported(nameIdent.Name) {
				continue
			}
			propName, optional, _, skip := parseStructFieldTag(nameIdent.Name, f.Tag)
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
			inner = fmt.Sprintf("%s.extend({\n%s})", inner, renderZodFields(extFields))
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
				constraints = append(constraints, fmt.Sprintf(".startsWith('%s')", escapeTSString(arg)))
			}
		case "ends_with":
			if hasArg && isString {
				constraints = append(constraints, fmt.Sprintf(".endsWith('%s')", escapeTSString(arg)))
			}
		case "regex":
			if hasArg && isString {
				constraints = append(constraints, fmt.Sprintf(".regex(new RegExp('%s'))", escapeTSString(arg)))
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
						quoted[i] = fmt.Sprintf("'%s'", escapeTSString(v))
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
							quoted[i] = fmt.Sprintf("'%s'", escapeTSString(v))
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
