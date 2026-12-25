package wayfinder

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

// DefaultTypePaths are the default Go source directories/globs scanned for exported types.
var DefaultTypePaths = []string{
	"app/models",
	"app/http/requests",
	"app/http/responses",
	"modules/*/models",
	"modules/*/http/requests",
	"modules/*/http/responses",
}

type scannedPackage struct {
	relDir             string
	importPath         string
	tsFilePath         string
	types              map[string]*scannedType // exported type name -> spec
	typeOrder          []string                // deterministic order
	enumValues         map[string][]string     // type name -> TS literal values (e.g. "'active'", "1")
	consts             map[string]*scannedConst
	exportedConstOrder []string // deterministic order of exported resolved const names
	vars               map[string]*scannedVar
	exportedVarOrder   []string // deterministic order of exported resolved var names
	funcs              map[string]*scannedFunc
	exportedFuncOrder  []string // deterministic order of exported transpiled func names
}

type scannedConst struct {
	name     string
	typeName string
	expr     ast.Expr
	iotaVal  int
	val      constant.Value
	tsValue  string
	resolved bool
}

type scannedType struct {
	name          string
	spec          *ast.TypeSpec
	imports       map[string]string // file-level import alias/pkgName -> full import path
	isStruct      bool
	typeParams    map[string]bool
	isFormRequest bool
	rules         map[string][]string // FormRequest Rules() field -> rule tokens
}

type embeddedFieldDef struct {
	name     string
	tsType   string
	optional bool
}

var knownEmbeddedStructs = map[string][]embeddedFieldDef{
	"orm.Model": {
		{name: "id", tsType: "number"},
		{name: "created_at", tsType: "string", optional: true},
		{name: "updated_at", tsType: "string", optional: true},
	},
	"orm.Timestamps": {
		{name: "created_at", tsType: "string", optional: true},
		{name: "updated_at", tsType: "string", optional: true},
	},
	"orm.SoftDeletes": {
		{name: "deleted_at", tsType: "string | null", optional: true},
	},
	"gorm.Model": {
		{name: "id", tsType: "number"},
		{name: "created_at", tsType: "string", optional: true},
		{name: "updated_at", tsType: "string", optional: true},
		{name: "deleted_at", tsType: "string | null", optional: true},
	},
	"gorm.DeletedAt": {
		{name: "deleted_at", tsType: "string | null", optional: true},
	},
}

// scanGoPackages discovers and parses Go source packages matching typePaths once,
// returning both the ordered slice and import-path map so multiple targets can share them.
func scanGoPackages(rootDir, modulePrefix string, typePaths []string) ([]*scannedPackage, map[string]*scannedPackage, error) {
	if rootDir == "" {
		rootDir = "."
	}
	if len(typePaths) == 0 {
		typePaths = DefaultTypePaths
	}

	dirs := discoverTypeDirs(rootDir, typePaths)
	if len(dirs) == 0 {
		return nil, nil, nil
	}

	pkgsByImport := make(map[string]*scannedPackage, len(dirs))
	var pkgs []*scannedPackage

	for _, dir := range dirs {
		pkg, err := parseGoPackageDir(dir, "", modulePrefix)
		if err != nil {
			return nil, nil, err
		}
		if pkg == nil || (len(pkg.types) == 0 && len(pkg.exportedConstOrder) == 0 && len(pkg.exportedVarOrder) == 0 && len(pkg.exportedFuncOrder) == 0) {
			continue
		}
		pkgs = append(pkgs, pkg)
		if pkg.importPath != "" {
			pkgsByImport[pkg.importPath] = pkg
		}
	}

	if len(pkgs) == 0 {
		return nil, nil, nil
	}

	return pkgs, pkgsByImport, nil
}

func assignTSFilePaths(pkgs []*scannedPackage, typesDir string) {
	for _, pkg := range pkgs {
		pkg.tsFilePath = filepath.Join(typesDir, filepath.FromSlash(pkg.relDir), "index.ts")
	}
}

// generateTypes scans Go source directories matching typePaths and writes TypeScript
// interfaces and type aliases under typesDir. It also returns the map of scanned
// Go packages keyed by full import path so endpoint rendering can reference them.
func generateTypes(rootDir, typesDir, modulePrefix string, typePaths []string) ([]string, int, map[string]*scannedPackage, error) {
	pkgs, pkgsByImport, err := scanGoPackages(rootDir, modulePrefix, typePaths)
	if err != nil || len(pkgs) == 0 {
		return nil, 0, nil, err
	}
	assignTSFilePaths(pkgs, typesDir)
	generatedFiles, totalTypes, err := writeTSTypes(typesDir, pkgs, pkgsByImport)
	if err != nil {
		return nil, 0, nil, err
	}
	return generatedFiles, totalTypes, pkgsByImport, nil
}

func writeTSTypes(typesDir string, pkgs []*scannedPackage, pkgsByImport map[string]*scannedPackage) ([]string, int, error) {
	// Pass 2: render TypeScript files for each package.
	var generatedFiles []string
	totalTypes := 0
	pkgContentByRelDir := make(map[string]string, len(pkgs))

	for _, pkg := range pkgs {
		content := renderScannedPackage(pkg, pkgsByImport)
		pkgContentByRelDir[pkg.relDir] = content
		totalTypes += len(pkg.types)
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

	if err := writeNode(typesDir, root); err != nil {
		return nil, 0, err
	}

	sort.Strings(generatedFiles)
	return generatedFiles, totalTypes, nil
}

func discoverTypeDirs(rootDir string, patterns []string) []discoveredTypeDir {
	seen := make(map[string]bool)
	var result []discoveredTypeDir
	var modules map[string]string
	modulesLoaded := false

	add := func(d discoveredTypeDir) {
		key := filepath.Clean(d.absDir) + "|" + d.relDir
		if seen[key] {
			return
		}
		seen[key] = true
		result = append(result, d)
	}

	for _, rawPat := range patterns {
		pat := strings.TrimSpace(rawPat)
		if pat == "" {
			continue
		}

		// Try local filesystem glob first unless the pattern explicitly uses a Go "..." wildcard.
		matchedLocal := false
		if !strings.HasSuffix(filepath.ToSlash(pat), "/...") {
			fullPat := pat
			if !filepath.IsAbs(pat) {
				fullPat = filepath.Join(rootDir, pat)
			}
			if matches, err := filepath.Glob(fullPat); err == nil {
				for _, match := range matches {
					info, err := os.Stat(match)
					if err != nil || !info.IsDir() {
						continue
					}
					rel, err := filepath.Rel(rootDir, match)
					if err != nil {
						continue
					}
					rel = filepath.ToSlash(filepath.Clean(rel))
					if rel == "." || strings.HasPrefix(rel, "..") {
						continue
					}
					add(discoveredTypeDir{absDir: match, relDir: rel})
					matchedLocal = true
				}
			}
		}

		// Fallback: resolve external Go module package path (supports globs and "/...").
		if !matchedLocal && !filepath.IsAbs(pat) && !strings.HasPrefix(pat, ".") {
			if !modulesLoaded {
				modules = loadGoModules(rootDir)
				modulesLoaded = true
			}
			for _, d := range expandModulePattern(pat, modules) {
				add(d)
			}
		}
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].relDir < result[j].relDir
	})
	return result
}

func parseGoPackageDir(dir discoveredTypeDir, typesDir, modulePrefix string) (*scannedPackage, error) {
	absDir := dir.absDir
	relDir := dir.relDir
	entries, err := os.ReadDir(absDir)
	if err != nil {
		return nil, fmt.Errorf("wayfinder: failed to read type dir %s: %w", absDir, err)
	}

	var goFiles []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		goFiles = append(goFiles, filepath.Join(absDir, name))
	}
	if len(goFiles) == 0 {
		return nil, nil
	}
	sort.Strings(goFiles)

	importPath := dir.importPath
	if importPath == "" {
		importPath = relDir
		if prefix := strings.Trim(strings.TrimSpace(modulePrefix), "/"); prefix != "" {
			importPath = prefix + "/" + relDir
		}
	}

	pkg := &scannedPackage{
		relDir:     relDir,
		importPath: importPath,
		tsFilePath: filepath.Join(typesDir, filepath.FromSlash(relDir), "index.ts"),
		types:      make(map[string]*scannedType),
		enumValues: make(map[string][]string),
		consts:     make(map[string]*scannedConst),
		vars:       make(map[string]*scannedVar),
		funcs:      make(map[string]*scannedFunc),
	}

	fset := token.NewFileSet()
	formRules := make(map[string]map[string][]string) // receiver type name -> field rules
	formRequests := make(map[string]bool)
	for _, filePath := range goFiles {
		file, err := parser.ParseFile(fset, filePath, nil, parser.ParseComments)
		if err != nil {
			// Skip files that fail to parse (e.g. build-tagged/incomplete) rather than failing generation.
			continue
		}

		imports := extractFileImports(file)

		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok {
				if recvName, rules, ok := extractFormRequestRules(fn); ok {
					formRequests[recvName] = true
					if len(rules) > 0 {
						formRules[recvName] = rules
					}
				} else if fn.Recv == nil && ast.IsExported(fn.Name.Name) && fn.Body != nil {
					if _, exists := pkg.funcs[fn.Name.Name]; !exists {
						pkg.funcs[fn.Name.Name] = &scannedFunc{
							name:    fn.Name.Name,
							decl:    fn,
							imports: imports,
						}
					}
				}
				continue
			}

			genDecl, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}

			switch genDecl.Tok {
			case token.TYPE:
				for _, spec := range genDecl.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok || !ast.IsExported(ts.Name.Name) {
						continue
					}
					if _, exists := pkg.types[ts.Name.Name]; exists {
						continue
					}

					_, isStruct := ts.Type.(*ast.StructType)
					typeParams := make(map[string]bool)
					if ts.TypeParams != nil {
						for _, field := range ts.TypeParams.List {
							for _, ident := range field.Names {
								typeParams[ident.Name] = true
							}
						}
					}

					pkg.types[ts.Name.Name] = &scannedType{
						name:       ts.Name.Name,
						spec:       ts,
						imports:    imports,
						isStruct:   isStruct,
						typeParams: typeParams,
					}
					pkg.typeOrder = append(pkg.typeOrder, ts.Name.Name)
				}

			case token.CONST:
				var (
					lastTypeName string
					lastValues   []ast.Expr
				)
				for iotaVal, spec := range genDecl.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					values := vs.Values
					typeName := ""
					if len(values) > 0 {
						lastValues = values
						if vs.Type != nil {
							if ident, ok := vs.Type.(*ast.Ident); ok {
								typeName = ident.Name
							}
						}
						lastTypeName = typeName
					} else {
						// Go repeats the previous type and expressions when Values are omitted.
						values = lastValues
						typeName = lastTypeName
					}
					for i, nameIdent := range vs.Names {
						if nameIdent.Name == "_" || i >= len(values) {
							continue
						}
						if _, exists := pkg.consts[nameIdent.Name]; exists {
							continue
						}
						pkg.consts[nameIdent.Name] = &scannedConst{
							name:     nameIdent.Name,
							typeName: typeName,
							expr:     values[i],
							iotaVal:  iotaVal,
						}
					}
				}

			case token.VAR:
				for _, spec := range genDecl.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok || len(vs.Values) == 0 {
						continue
					}
					for i, nameIdent := range vs.Names {
						if nameIdent.Name == "_" || i >= len(vs.Values) {
							continue
						}
						if _, exists := pkg.vars[nameIdent.Name]; exists {
							continue
						}
						pkg.vars[nameIdent.Name] = &scannedVar{
							name: nameIdent.Name,
							expr: vs.Values[i],
						}
					}
				}
			}
		}
	}

	for recvName := range formRequests {
		if st, ok := pkg.types[recvName]; ok {
			st.isFormRequest = true
			st.rules = formRules[recvName]
		}
	}

	resolvePackageConsts(pkg)
	resolvePackageVars(pkg)
	resolvePackageFuncs(pkg)

	sort.Strings(pkg.typeOrder)
	sort.Strings(pkg.exportedConstOrder)
	return pkg, nil
}

func extractFileImports(file *ast.File) map[string]string {
	imports := make(map[string]string, len(file.Imports))
	for _, imp := range file.Imports {
		importPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		var alias string
		if imp.Name != nil {
			alias = imp.Name.Name
		} else {
			parts := strings.Split(importPath, "/")
			alias = parts[len(parts)-1]
			// Strip major version suffix (e.g. "v2") if present.
			if len(parts) >= 2 && strings.HasPrefix(alias, "v") && len(alias) > 1 {
				if _, err := strconv.Atoi(alias[1:]); err == nil {
					alias = parts[len(parts)-2]
				}
			}
		}
		if alias != "" && alias != "_" && alias != "." {
			imports[alias] = importPath
		}
	}
	return imports
}

func resolvePackageConsts(pkg *scannedPackage) {
	resolving := make(map[string]bool)

	var resolve func(sc *scannedConst) (constant.Value, bool)
	resolve = func(sc *scannedConst) (constant.Value, bool) {
		if sc.resolved {
			return sc.val, sc.val != nil
		}
		if resolving[sc.name] {
			return nil, false
		}
		resolving[sc.name] = true
		defer delete(resolving, sc.name)

		v, ok := evalConstExpr(sc.expr, sc.iotaVal, pkg, func(name string) (constant.Value, bool) {
			ref, exists := pkg.consts[name]
			if !exists {
				return nil, false
			}
			return resolve(ref)
		})
		sc.resolved = true
		if !ok || v == nil || v.Kind() == constant.Unknown {
			return nil, false
		}
		tsVal, ok := formatConstValue(v)
		if !ok {
			return nil, false
		}
		sc.val = v
		sc.tsValue = tsVal
		return v, true
	}

	for name, sc := range pkg.consts {
		if !ast.IsExported(name) {
			continue
		}
		if _, ok := resolve(sc); !ok {
			continue
		}
		pkg.exportedConstOrder = append(pkg.exportedConstOrder, name)
		if sc.typeName != "" {
			pkg.enumValues[sc.typeName] = append(pkg.enumValues[sc.typeName], sc.tsValue)
		}
	}
}

func isScalarBuiltinType(name string) bool {
	switch name {
	case "string", "bool",
		"int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
		"float32", "float64", "byte", "rune":
		return true
	}
	return false
}

func evalConstExpr(
	expr ast.Expr,
	iotaVal int,
	pkg *scannedPackage,
	resolveIdent func(name string) (constant.Value, bool),
) (constant.Value, bool) {
	switch v := expr.(type) {
	case *ast.BasicLit:
		val := constant.MakeFromLiteral(v.Value, v.Kind, 0)
		if val.Kind() == constant.Unknown {
			return nil, false
		}
		return val, true

	case *ast.Ident:
		switch v.Name {
		case "true":
			return constant.MakeBool(true), true
		case "false":
			return constant.MakeBool(false), true
		case "iota":
			return constant.MakeInt64(int64(iotaVal)), true
		default:
			return resolveIdent(v.Name)
		}

	case *ast.ParenExpr:
		return evalConstExpr(v.X, iotaVal, pkg, resolveIdent)

	case *ast.CallExpr:
		// Handle Go type conversions like ApproverType(OrganizationOriginalTableName) or string("x").
		if len(v.Args) != 1 {
			return nil, false
		}
		ident, ok := v.Fun.(*ast.Ident)
		if !ok {
			return nil, false
		}
		if _, isLocalType := pkg.types[ident.Name]; isLocalType || isScalarBuiltinType(ident.Name) {
			return evalConstExpr(v.Args[0], iotaVal, pkg, resolveIdent)
		}
		return nil, false

	case *ast.UnaryExpr:
		x, ok := evalConstExpr(v.X, iotaVal, pkg, resolveIdent)
		if !ok {
			return nil, false
		}
		switch v.Op {
		case token.ADD, token.SUB:
			if x.Kind() != constant.Int && x.Kind() != constant.Float {
				return nil, false
			}
			return constant.UnaryOp(v.Op, x, 0), true
		case token.XOR:
			if x.Kind() != constant.Int {
				return nil, false
			}
			return constant.UnaryOp(v.Op, x, 0), true
		case token.NOT:
			if x.Kind() != constant.Bool {
				return nil, false
			}
			return constant.UnaryOp(v.Op, x, 0), true
		}
		return nil, false

	case *ast.BinaryExpr:
		x, ok := evalConstExpr(v.X, iotaVal, pkg, resolveIdent)
		if !ok {
			return nil, false
		}
		y, ok := evalConstExpr(v.Y, iotaVal, pkg, resolveIdent)
		if !ok {
			return nil, false
		}
		switch v.Op {
		case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
			if x.Kind() == y.Kind() || (isNumericConst(x) && isNumericConst(y)) {
				if (v.Op == token.LSS || v.Op == token.LEQ || v.Op == token.GTR || v.Op == token.GEQ) && x.Kind() == constant.Bool {
					return nil, false
				}
				return constant.MakeBool(constant.Compare(x, v.Op, y)), true
			}
			return nil, false
		case token.LAND, token.LOR:
			if x.Kind() == constant.Bool && y.Kind() == constant.Bool {
				return constant.BinaryOp(x, v.Op, y), true
			}
			return nil, false
		case token.SHL, token.SHR:
			if x.Kind() == constant.Int && y.Kind() == constant.Int {
				if shift, ok := constant.Uint64Val(y); ok && shift < 64 {
					return constant.Shift(x, v.Op, uint(shift)), true
				}
			}
			return nil, false
		case token.ADD:
			if (x.Kind() == constant.String && y.Kind() == constant.String) || (isNumericConst(x) && isNumericConst(y)) {
				return constant.BinaryOp(x, v.Op, y), true
			}
			return nil, false
		case token.SUB, token.MUL:
			if isNumericConst(x) && isNumericConst(y) {
				return constant.BinaryOp(x, v.Op, y), true
			}
			return nil, false
		case token.QUO:
			if isNumericConst(x) && isNumericConst(y) && constant.Sign(y) != 0 {
				return constant.BinaryOp(x, token.QUO, y), true
			}
			return nil, false
		case token.REM:
			if x.Kind() == constant.Int && y.Kind() == constant.Int && constant.Sign(y) != 0 {
				return constant.BinaryOp(x, v.Op, y), true
			}
			return nil, false
		case token.AND, token.OR, token.XOR, token.AND_NOT:
			if x.Kind() == constant.Int && y.Kind() == constant.Int {
				return constant.BinaryOp(x, v.Op, y), true
			}
			return nil, false
		}
	}
	return nil, false
}

func isNumericConst(v constant.Value) bool {
	return v.Kind() == constant.Int || v.Kind() == constant.Float
}

func formatConstValue(v constant.Value) (string, bool) {
	switch v.Kind() {
	case constant.String:
		return fmt.Sprintf("'%s'", escapeTSString(constant.StringVal(v))), true
	case constant.Bool:
		return strconv.FormatBool(constant.BoolVal(v)), true
	case constant.Int:
		return v.ExactString(), true
	case constant.Float:
		f, _ := constant.Float64Val(v)
		return strconv.FormatFloat(f, 'f', -1, 64), true
	default:
		return "", false
	}
}

type crossPkgImport struct {
	sourcePath string
	origName   string
	alias      string
}

type tsRenderContext struct {
	pkg          *scannedPackage
	pkgsByImport map[string]*scannedPackage
	imports      map[string]crossPkgImport // key: sourcePath + "#" + origName
	usedAliases  map[string]bool
}

func (c *tsRenderContext) registerImport(targetPkg *scannedPackage, typeName string) string {
	key := targetPkg.tsFilePath + "#" + typeName
	if existing, ok := c.imports[key]; ok {
		return existing.alias
	}

	alias := typeName
	// Disambiguate if alias collides with a locally declared type or another imported alias.
	if _, localExists := c.pkg.types[alias]; localExists || c.usedAliases[alias] {
		base := SanitizeIdentifier(filepath.Base(targetPkg.relDir))
		if base != "" {
			alias = strings.ToUpper(base[:1]) + base[1:] + typeName
		}
		for i := 2; ; i++ {
			if _, exists := c.pkg.types[alias]; !exists && !c.usedAliases[alias] {
				break
			}
			alias = fmt.Sprintf("%s%d", typeName, i)
		}
	}

	c.usedAliases[alias] = true
	c.imports[key] = crossPkgImport{
		sourcePath: targetPkg.tsFilePath,
		origName:   typeName,
		alias:      alias,
	}
	return alias
}

func renderScannedPackage(pkg *scannedPackage, pkgsByImport map[string]*scannedPackage) string {
	ctx := &tsRenderContext{
		pkg:          pkg,
		pkgsByImport: pkgsByImport,
		imports:      make(map[string]crossPkgImport),
		usedAliases:  make(map[string]bool),
	}

	var body strings.Builder
	for _, name := range pkg.typeOrder {
		st := pkg.types[name]
		body.WriteString("\n")
		body.WriteString(ctx.renderType(st))
	}

	if len(pkg.exportedConstOrder) > 0 {
		body.WriteString("\n")
		for _, name := range pkg.exportedConstOrder {
			sc := pkg.consts[name]
			body.WriteString(fmt.Sprintf("export const %s = %s as const\n", sc.name, sc.tsValue))
		}
	}

	if len(pkg.exportedVarOrder) > 0 {
		for _, name := range pkg.exportedVarOrder {
			sv := pkg.vars[name]
			body.WriteString(fmt.Sprintf("\nexport const %s = %s as const\n", sv.name, sv.tsValue))
		}
	}

	if len(pkg.exportedFuncOrder) > 0 {
		for _, name := range pkg.exportedFuncOrder {
			sf := pkg.funcs[name]
			body.WriteString("\n")
			body.WriteString(sf.tsCode)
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
			rel := relativeTSImport(pkg.tsFilePath, src)
			header.WriteString(fmt.Sprintf("import type { %s } from '%s'\n", strings.Join(specifiers, ", "), rel))
		}
	}

	return header.String() + body.String()
}

func (c *tsRenderContext) renderType(st *scannedType) string {
	typeParamsDecl := renderTypeParams(st.spec.TypeParams)

	// Struct -> export interface Name<...> [extends ...] { ... }
	if structType, ok := st.spec.Type.(*ast.StructType); ok {
		return c.renderStruct(st, structType, typeParamsDecl)
	}

	// Enum-like defined type with collected const literal values.
	if vals := dedupeSorted(c.pkg.enumValues[st.name]); len(vals) > 0 {
		return fmt.Sprintf("export type %s%s = %s\n", st.name, typeParamsDecl, strings.Join(vals, " | "))
	}

	// Alias or defined non-struct type.
	mapped := c.mapExpr(st.spec.Type, st)
	return fmt.Sprintf("export type %s%s = %s\n", st.name, typeParamsDecl, mapped)
}

func (c *tsRenderContext) renderStruct(st *scannedType, structType *ast.StructType, typeParamsDecl string) string {
	var (
		extendsList    []string
		extendsSeen    = make(map[string]bool)
		inlinedEmbeds  []embeddedFieldDef
		explicitFields []embeddedFieldDef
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

				propName, optional, asString, skip := parseStructFieldTag(nameIdent.Name, field.Tag)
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

				explicitFields = append(explicitFields, embeddedFieldDef{
					name:     propName,
					tsType:   tsType,
					optional: optional,
				})
			}
		}
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("export interface %s%s", st.name, typeParamsDecl))
	if len(extendsList) > 0 {
		b.WriteString(" extends " + strings.Join(extendsList, ", "))
	}
	b.WriteString(" {\n")

	// Emit inlined embedded fields first (unless overridden by an explicit field).
	emitted := make(map[string]bool)
	for _, ef := range inlinedEmbeds {
		if explicitNames[ef.name] || emitted[ef.name] {
			continue
		}
		emitted[ef.name] = true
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
	st *scannedType,
	extendsList *[]string,
	extendsSeen map[string]bool,
	inlined *[]embeddedFieldDef,
) {
	// Unwrap pointer embeds (e.g. *BaseModel).
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}

	switch t := expr.(type) {
	case *ast.Ident:
		if t.Name == st.name {
			return
		}
		if localType, ok := c.pkg.types[t.Name]; ok && localType.isStruct {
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
		if defs, ok := knownEmbeddedStructs[qualified]; ok {
			*inlined = append(*inlined, defs...)
			return
		}
		if impPath, ok := st.imports[pkgIdent.Name]; ok {
			if targetPkg, ok := c.pkgsByImport[impPath]; ok {
				if targetType, ok := targetPkg.types[t.Sel.Name]; ok && targetType.isStruct {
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

func writeTSField(b *strings.Builder, f embeddedFieldDef) {
	key := formatTSPropertyName(f.name)
	opt := ""
	if f.optional {
		opt = "?"
	}
	b.WriteString(fmt.Sprintf("    %s%s: %s\n", key, opt, f.tsType))
}

func formatTSPropertyName(name string) string {
	if isValidTSPropertyIdent(name) {
		return name
	}
	return fmt.Sprintf("'%s'", escapeTSString(name))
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

func parseStructFieldTag(goFieldName string, tagLit *ast.BasicLit) (propName string, optional bool, asString bool, skip bool) {
	propName = goFieldName
	if tagLit == nil {
		return propName, false, false, false
	}

	raw, err := strconv.Unquote(tagLit.Value)
	if err != nil {
		return propName, false, false, false
	}
	tag := reflect.StructTag(raw)

	if jsonTag, hasJSON := tag.Lookup("json"); hasJSON {
		if jsonTag == "-" {
			return "", false, false, true
		}
		parts := strings.Split(jsonTag, ",")
		if parts[0] != "" {
			propName = parts[0]
		}
		for _, opt := range parts[1:] {
			switch opt {
			case "omitempty", "omitzero":
				optional = true
			case "string":
				asString = true
			}
		}
		return propName, optional, asString, false
	}

	if formTag, hasForm := tag.Lookup("form"); hasForm {
		if formTag == "-" {
			return "", false, false, true
		}
		parts := strings.Split(formTag, ",")
		if parts[0] != "" {
			propName = parts[0]
		}
		for _, opt := range parts[1:] {
			if opt == "omitempty" {
				optional = true
			}
		}
	}

	return propName, optional, asString, false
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

func (c *tsRenderContext) mapExpr(expr ast.Expr, st *scannedType) string {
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

func (c *tsRenderContext) mapIdent(name string, st *scannedType) string {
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

	if st.typeParams[name] {
		return name
	}
	if _, ok := c.pkg.types[name]; ok {
		return name
	}
	return "unknown"
}

func (c *tsRenderContext) mapSelector(sel *ast.SelectorExpr, st *scannedType) string {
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
	if impPath, ok := st.imports[pkgName]; ok {
		if targetPkg, ok := c.pkgsByImport[impPath]; ok {
			if _, exists := targetPkg.types[typeName]; exists {
				return c.registerImport(targetPkg, typeName)
			}
		}
	}

	return "Record<string, unknown>"
}

func (c *tsRenderContext) mapInlineStruct(stExpr *ast.StructType, st *scannedType) string {
	if stExpr.Fields == nil || len(stExpr.Fields.List) == 0 {
		return "Record<string, unknown>"
	}
	var fields []string
	for _, f := range stExpr.Fields.List {
		for _, nameIdent := range f.Names {
			if !ast.IsExported(nameIdent.Name) {
				continue
			}
			propName, optional, _, skip := parseStructFieldTag(nameIdent.Name, f.Tag)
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

func dedupeSorted(vals []string) []string {
	if len(vals) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(vals))
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}
