package ir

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

// ScannedPackage holds the parsed Go AST declarations for a single package directory.
type ScannedPackage struct {
	RelDir             string
	ImportPath         string
	TSFilePath         string
	Types              map[string]*ScannedType // exported type name -> spec
	TypeOrder          []string                // deterministic order
	EnumValues         map[string][]string     // type name -> TS literal values (e.g. "'active'", "1")
	Consts             map[string]*ScannedConst
	ExportedConstOrder []string // deterministic order of exported resolved const names
	Vars               map[string]*ScannedVar
	ExportedVarOrder   []string // deterministic order of exported resolved var names (populated by TS target)
	Funcs              map[string]*ScannedFunc
	ExportedFuncOrder  []string // deterministic order of exported transpiled func names (populated by TS target)
}

// ScannedConst represents a Go const declaration inside a scanned package.
type ScannedConst struct {
	Name     string
	TypeName string
	Expr     ast.Expr
	IotaVal  int
	Val      constant.Value
	TSValue  string
	Resolved bool
}

// ScannedVar represents a Go package-level var declaration inside a scanned package.
type ScannedVar struct {
	Name     string
	Expr     ast.Expr
	TSValue  string
	Resolved bool
}

// ScannedFunc represents a Go exported package-level function inside a scanned package.
type ScannedFunc struct {
	Name    string
	Decl    *ast.FuncDecl
	Imports map[string]string
	TSCode  string
}

// ScannedType represents an exported Go type declaration inside a scanned package.
type ScannedType struct {
	Name          string
	Spec          *ast.TypeSpec
	Imports       map[string]string // file-level import alias/pkgName -> full import path
	IsStruct      bool
	TypeParams    map[string]bool
	IsFormRequest bool
	Rules         map[string][]string // FormRequest Rules() field -> rule tokens
}

// EmbeddedFieldDef describes a synthetic field expanded from a well-known embedded struct
// such as orm.Model or gorm.Model.
type EmbeddedFieldDef struct {
	Name     string
	TSType   string
	Optional bool
}

// KnownEmbeddedStructs maps well-known Goravel/GORM embedded struct names to their JSON fields.
var KnownEmbeddedStructs = map[string][]EmbeddedFieldDef{
	"orm.Model": {
		{Name: "id", TSType: "number"},
		{Name: "created_at", TSType: "string", Optional: true},
		{Name: "updated_at", TSType: "string", Optional: true},
	},
	"orm.Timestamps": {
		{Name: "created_at", TSType: "string", Optional: true},
		{Name: "updated_at", TSType: "string", Optional: true},
	},
	"orm.SoftDeletes": {
		{Name: "deleted_at", TSType: "string | null", Optional: true},
	},
	"gorm.Model": {
		{Name: "id", TSType: "number"},
		{Name: "created_at", TSType: "string", Optional: true},
		{Name: "updated_at", TSType: "string", Optional: true},
		{Name: "deleted_at", TSType: "string | null", Optional: true},
	},
	"gorm.DeletedAt": {
		{Name: "deleted_at", TSType: "string | null", Optional: true},
	},
}

// ScanGoPackages discovers and parses Go source packages matching typePaths once,
// returning both the ordered slice and import-path map so multiple targets can share them.
func ScanGoPackages(rootDir, modulePrefix string, typePaths []string) ([]*ScannedPackage, map[string]*ScannedPackage, error) {
	if rootDir == "" {
		rootDir = "."
	}
	if len(typePaths) == 0 {
		typePaths = DefaultTypePaths
	}

	dirs := DiscoverTypeDirs(rootDir, typePaths)
	if len(dirs) == 0 {
		return nil, nil, nil
	}

	pkgsByImport := make(map[string]*ScannedPackage, len(dirs))
	var pkgs []*ScannedPackage

	for _, dir := range dirs {
		pkg, err := ParseGoPackageDir(dir, "", modulePrefix)
		if err != nil {
			return nil, nil, err
		}
		if pkg == nil || (len(pkg.Types) == 0 && len(pkg.ExportedConstOrder) == 0 && len(pkg.Vars) == 0 && len(pkg.Funcs) == 0) {
			continue
		}
		pkgs = append(pkgs, pkg)
		if pkg.ImportPath != "" {
			pkgsByImport[pkg.ImportPath] = pkg
		}
	}

	if len(pkgs) == 0 {
		return nil, nil, nil
	}

	return pkgs, pkgsByImport, nil
}

// AssignTSFilePaths sets TSFilePath on each scanned package for TypeScript target rendering.
func AssignTSFilePaths(pkgs []*ScannedPackage, typesDir string) {
	for _, pkg := range pkgs {
		pkg.TSFilePath = filepath.Join(typesDir, filepath.FromSlash(pkg.RelDir), "index.ts")
	}
}

// DiscoverTypeDirs resolves local globs and external Go module patterns into directories to scan.
func DiscoverTypeDirs(rootDir string, patterns []string) []discoveredTypeDir {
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

// ParseGoPackageDir parses all non-test Go files in dir into a ScannedPackage.
func ParseGoPackageDir(dir discoveredTypeDir, typesDir, modulePrefix string) (*ScannedPackage, error) {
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

	pkg := &ScannedPackage{
		RelDir:     relDir,
		ImportPath: importPath,
		TSFilePath: filepath.Join(typesDir, filepath.FromSlash(relDir), "index.ts"),
		Types:      make(map[string]*ScannedType),
		EnumValues: make(map[string][]string),
		Consts:     make(map[string]*ScannedConst),
		Vars:       make(map[string]*ScannedVar),
		Funcs:      make(map[string]*ScannedFunc),
	}

	fset := token.NewFileSet()
	formRules := make(map[string]map[string][]string)
	formRequests := make(map[string]bool)
	for _, filePath := range goFiles {
		file, err := parser.ParseFile(fset, filePath, nil, parser.ParseComments)
		if err != nil {
			continue
		}

		imports := ExtractFileImports(file)

		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok {
				if recvName, rules, ok := ExtractFormRequestRules(fn); ok {
					formRequests[recvName] = true
					if len(rules) > 0 {
						formRules[recvName] = rules
					}
				} else if fn.Recv == nil && ast.IsExported(fn.Name.Name) && fn.Body != nil {
					if _, exists := pkg.Funcs[fn.Name.Name]; !exists {
						pkg.Funcs[fn.Name.Name] = &ScannedFunc{
							Name:    fn.Name.Name,
							Decl:    fn,
							Imports: imports,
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
					if _, exists := pkg.Types[ts.Name.Name]; exists {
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

					pkg.Types[ts.Name.Name] = &ScannedType{
						Name:       ts.Name.Name,
						Spec:       ts,
						Imports:    imports,
						IsStruct:   isStruct,
						TypeParams: typeParams,
					}
					pkg.TypeOrder = append(pkg.TypeOrder, ts.Name.Name)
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
						values = lastValues
						typeName = lastTypeName
					}
					for i, nameIdent := range vs.Names {
						if nameIdent.Name == "_" || i >= len(values) {
							continue
						}
						if _, exists := pkg.Consts[nameIdent.Name]; exists {
							continue
						}
						pkg.Consts[nameIdent.Name] = &ScannedConst{
							Name:     nameIdent.Name,
							TypeName: typeName,
							Expr:     values[i],
							IotaVal:  iotaVal,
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
						if _, exists := pkg.Vars[nameIdent.Name]; exists {
							continue
						}
						pkg.Vars[nameIdent.Name] = &ScannedVar{
							Name: nameIdent.Name,
							Expr: vs.Values[i],
						}
					}
				}
			}
		}
	}

	for recvName := range formRequests {
		if st, ok := pkg.Types[recvName]; ok {
			st.IsFormRequest = true
			st.Rules = formRules[recvName]
		}
	}

	ResolvePackageConsts(pkg)

	sort.Strings(pkg.TypeOrder)
	sort.Strings(pkg.ExportedConstOrder)
	return pkg, nil
}

// ExtractFileImports builds a map of local import alias -> full Go import path.
func ExtractFileImports(file *ast.File) map[string]string {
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

// ResolvePackageConsts evaluates all resolvable const expressions in pkg.
func ResolvePackageConsts(pkg *ScannedPackage) {
	resolving := make(map[string]bool)

	var resolve func(sc *ScannedConst) (constant.Value, bool)
	resolve = func(sc *ScannedConst) (constant.Value, bool) {
		if sc.Resolved {
			return sc.Val, sc.Val != nil
		}
		if resolving[sc.Name] {
			return nil, false
		}
		resolving[sc.Name] = true
		defer delete(resolving, sc.Name)

		v, ok := EvalConstExpr(sc.Expr, sc.IotaVal, pkg, func(name string) (constant.Value, bool) {
			ref, exists := pkg.Consts[name]
			if !exists {
				return nil, false
			}
			return resolve(ref)
		})
		sc.Resolved = true
		if !ok || v == nil || v.Kind() == constant.Unknown {
			return nil, false
		}
		tsVal, ok := FormatConstValue(v)
		if !ok {
			return nil, false
		}
		sc.Val = v
		sc.TSValue = tsVal
		return v, true
	}

	for name, sc := range pkg.Consts {
		if !ast.IsExported(name) {
			continue
		}
		if _, ok := resolve(sc); !ok {
			continue
		}
		pkg.ExportedConstOrder = append(pkg.ExportedConstOrder, name)
		if sc.TypeName != "" {
			pkg.EnumValues[sc.TypeName] = append(pkg.EnumValues[sc.TypeName], sc.TSValue)
		}
	}
}

// IsScalarBuiltinType reports whether name is a Go scalar builtin type.
func IsScalarBuiltinType(name string) bool {
	switch name {
	case "string", "bool",
		"int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
		"float32", "float64", "byte", "rune":
		return true
	}
	return false
}

// EvalConstExpr evaluates a Go AST constant expression within pkg.
func EvalConstExpr(
	expr ast.Expr,
	iotaVal int,
	pkg *ScannedPackage,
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
		return EvalConstExpr(v.X, iotaVal, pkg, resolveIdent)

	case *ast.CallExpr:
		if len(v.Args) != 1 {
			return nil, false
		}
		ident, ok := v.Fun.(*ast.Ident)
		if !ok {
			return nil, false
		}
		if _, isLocalType := pkg.Types[ident.Name]; isLocalType || IsScalarBuiltinType(ident.Name) {
			return EvalConstExpr(v.Args[0], iotaVal, pkg, resolveIdent)
		}
		return nil, false

	case *ast.UnaryExpr:
		x, ok := EvalConstExpr(v.X, iotaVal, pkg, resolveIdent)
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
		x, ok := EvalConstExpr(v.X, iotaVal, pkg, resolveIdent)
		if !ok {
			return nil, false
		}
		y, ok := EvalConstExpr(v.Y, iotaVal, pkg, resolveIdent)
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

// FormatConstValue formats a Go constant.Value as a TS literal string.
func FormatConstValue(v constant.Value) (string, bool) {
	switch v.Kind() {
	case constant.String:
		return fmt.Sprintf("'%s'", EscapeTSString(constant.StringVal(v))), true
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

// ParseStructFieldTag extracts JSON or Form tag metadata from a Go struct field tag.
func ParseStructFieldTag(goFieldName string, tagLit *ast.BasicLit) (propName string, optional bool, asString bool, skip bool) {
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

// ExtractFormRequestRules inspects a Go method declaration and returns the receiver
// type name and parsed validation rules map if it matches Goravel's FormRequest.Rules signature.
func ExtractFormRequestRules(fn *ast.FuncDecl) (string, map[string][]string, bool) {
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
