package wayfinder

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// TypeRefPart represents a single segment of a resolved TypeScript type expression.
// When TSFilePath is non-empty, TypeName is imported from that generated types file.
// Otherwise, Literal is emitted verbatim (e.g. "[]", "<", ">", ", ").
type TypeRefPart struct {
	Literal    string
	TSFilePath string
	TypeName   string
}

// EndpointTypeRef represents a TypeScript type expression inferred for a route's
// request body or response payload.
type EndpointTypeRef struct {
	Parts []TypeRefPart
}

type parsedControllerFunc struct {
	decl    *ast.FuncDecl
	imports map[string]string
}

type parsedControllerPkg struct {
	funcs map[string]*parsedControllerFunc // key: "Controller.Method" or "Method"
}

// resolveEndpointTypes inspects controller Go source files with go/ast to infer
// RequestType (TBody) and ResponseType (TResponse) from scanned types/ packages.
func resolveEndpointTypes(rootDir string, routes []*Route, pkgsByImport map[string]*scannedPackage) {
	if len(pkgsByImport) == 0 || len(routes) == 0 {
		return
	}
	if rootDir == "" {
		rootDir = "."
	}

	ctrlCache := make(map[string]*parsedControllerPkg)
	var modules map[string]string
	modulesLoaded := false

	for _, r := range routes {
		if r.Handler == nil || r.Handler.PackagePath == "" {
			continue
		}

		pkgKey := r.Handler.PackagePath
		ctrlPkg, loaded := ctrlCache[pkgKey]
		if !loaded {
			ctrlPkg = parseControllerPackageDir(filepath.Join(rootDir, filepath.FromSlash(pkgKey)))
			if ctrlPkg == nil {
				if !modulesLoaded {
					modules = loadGoModules(rootDir)
					modulesLoaded = true
				}
				if _, modDir, subPath, ok := resolveModuleDir(pkgKey, modules); ok {
					target := modDir
					if subPath != "" {
						target = filepath.Join(modDir, filepath.FromSlash(subPath))
					}
					ctrlPkg = parseControllerPackageDir(target)
				}
			}
			ctrlCache[pkgKey] = ctrlPkg
		}
		if ctrlPkg == nil {
			continue
		}

		funcKey := r.Handler.OriginalMethod
		if r.Handler.Controller != "" {
			funcKey = r.Handler.Controller + "." + r.Handler.OriginalMethod
		}

		cf, ok := ctrlPkg.funcs[funcKey]
		if !ok || cf.decl.Body == nil {
			continue
		}

		localVars, localOrder := collectLocalVars(cf.decl.Body)

		if r.HasMutatingMethod() {
			r.RequestType, r.RequestTypeIR = inferRequestType(cf.decl.Body, localVars, localOrder, cf.imports, pkgsByImport)
		}
		r.ResponseType, r.ResponseTypeIR = inferResponseType(cf.decl.Body, localVars, localOrder, cf.imports, pkgsByImport)
	}
}

func parseControllerPackageDir(absDir string) *parsedControllerPkg {
	entries, err := os.ReadDir(absDir)
	if err != nil {
		return nil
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
		return nil
	}
	sort.Strings(goFiles)

	result := &parsedControllerPkg{
		funcs: make(map[string]*parsedControllerFunc),
	}

	fset := token.NewFileSet()
	for _, filePath := range goFiles {
		file, err := parser.ParseFile(fset, filePath, nil, 0)
		if err != nil {
			continue
		}
		imports := extractFileImports(file)

		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name == nil {
				continue
			}

			key := fn.Name.Name
			if fn.Recv != nil && len(fn.Recv.List) > 0 {
				recvName := extractReceiverTypeName(fn.Recv.List[0].Type)
				if recvName != "" {
					key = recvName + "." + fn.Name.Name
				}
			}

			result.funcs[key] = &parsedControllerFunc{
				decl:    fn,
				imports: imports,
			}
		}
	}

	return result
}

func extractReceiverTypeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return extractReceiverTypeName(t.X)
	case *ast.Ident:
		return t.Name
	case *ast.IndexExpr:
		return extractReceiverTypeName(t.X)
	case *ast.IndexListExpr:
		return extractReceiverTypeName(t.X)
	default:
		return ""
	}
}

func collectLocalVars(body *ast.BlockStmt) (map[string]ast.Expr, []string) {
	vars := make(map[string]ast.Expr)
	var order []string

	record := func(name string, typ ast.Expr) {
		if name == "" || name == "_" || typ == nil {
			return
		}
		if _, exists := vars[name]; !exists {
			order = append(order, name)
		}
		vars[name] = typ
	}

	ast.Inspect(body, func(n ast.Node) bool {
		switch stmt := n.(type) {
		case *ast.ValueSpec:
			if stmt.Type != nil {
				for _, ident := range stmt.Names {
					record(ident.Name, stmt.Type)
				}
			} else if len(stmt.Values) == len(stmt.Names) {
				for i, ident := range stmt.Names {
					if inferred := inferTypeFromValueExpr(stmt.Values[i]); inferred != nil {
						record(ident.Name, inferred)
					}
				}
			}
		case *ast.AssignStmt:
			if len(stmt.Lhs) == len(stmt.Rhs) {
				for i, lhs := range stmt.Lhs {
					ident, ok := lhs.(*ast.Ident)
					if !ok {
						continue
					}
					if inferred := inferTypeFromValueExpr(stmt.Rhs[i]); inferred != nil {
						record(ident.Name, inferred)
					}
				}
			}
		}
		return true
	})

	return vars, order
}

func inferTypeFromValueExpr(expr ast.Expr) ast.Expr {
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return inferTypeFromValueExpr(e.X)
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			return inferTypeFromValueExpr(e.X)
		}
	case *ast.CompositeLit:
		return e.Type
	case *ast.CallExpr:
		if ident, ok := e.Fun.(*ast.Ident); ok && (ident.Name == "new" || ident.Name == "make") && len(e.Args) > 0 {
			return e.Args[0]
		}
	}
	return nil
}

func inferRequestType(
	body *ast.BlockStmt,
	localVars map[string]ast.Expr,
	localOrder []string,
	fileImports map[string]string,
	pkgsByImport map[string]*scannedPackage,
) (*EndpointTypeRef, *TypeExpr) {
	// Priority 1: explicit request binding / validation calls (ValidateRequest, Bind).
	var found *EndpointTypeRef
	var foundIR *TypeExpr
	ast.Inspect(body, func(n ast.Node) bool {
		if found != nil {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		methodName := sel.Sel.Name
		if methodName != "ValidateRequest" && methodName != "Bind" {
			return true
		}
		for _, arg := range call.Args {
			if ref, ir := resolveValueExprToTypeRefAndIR(arg, localVars, fileImports, pkgsByImport); ref != nil {
				found = ref
				foundIR = ir
				return false
			}
		}
		return true
	})
	if found != nil {
		return found, foundIR
	}

	// Priority 2: local variable typed from a scanned "requests" package.
	for _, name := range localOrder {
		typ := localVars[name]
		if ref := resolveTypeExprToRef(typ, fileImports, pkgsByImport); ref != nil && typeRefHasDirSegment(ref, pkgsByImport, "requests") {
			return ref, resolveEndpointGoTypeExpr(typ, fileImports, pkgsByImport)
		}
	}

	return nil, nil
}

func inferResponseType(
	body *ast.BlockStmt,
	localVars map[string]ast.Expr,
	localOrder []string,
	fileImports map[string]string,
	pkgsByImport map[string]*scannedPackage,
) (*EndpointTypeRef, *TypeExpr) {
	// Priority 1: success JSON response calls (e.g. ctx.Response().Success().Json(data), ctx.Response().Json(http.StatusOK, data)).
	var found *EndpointTypeRef
	var foundIR *TypeExpr
	ast.Inspect(body, func(n ast.Node) bool {
		if found != nil {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if sel.Sel.Name != "Json" && sel.Sel.Name != "JSON" {
			return true
		}

		var dataExpr ast.Expr
		switch len(call.Args) {
		case 1:
			if hasNonSuccessStatusInChain(sel.X) {
				return true
			}
			dataExpr = call.Args[0]
		case 2:
			if !isSuccessStatusExpr(call.Args[0]) {
				return true
			}
			dataExpr = call.Args[1]
		default:
			return true
		}

		if ref, ir := resolveValueExprToTypeRefAndIR(dataExpr, localVars, fileImports, pkgsByImport); ref != nil {
			found = ref
			foundIR = ir
			return false
		}
		return true
	})
	if found != nil {
		return found, foundIR
	}

	// Priority 2: local variable or composite literal from a scanned "responses" package.
	for _, name := range localOrder {
		typ := localVars[name]
		if ref := resolveTypeExprToRef(typ, fileImports, pkgsByImport); ref != nil && typeRefHasDirSegment(ref, pkgsByImport, "responses") {
			return ref, resolveEndpointGoTypeExpr(typ, fileImports, pkgsByImport)
		}
	}

	ast.Inspect(body, func(n ast.Node) bool {
		if found != nil {
			return false
		}
		comp, ok := n.(*ast.CompositeLit)
		if !ok || comp.Type == nil {
			return true
		}
		if ref := resolveTypeExprToRef(comp.Type, fileImports, pkgsByImport); ref != nil && typeRefHasDirSegment(ref, pkgsByImport, "responses") {
			found = ref
			foundIR = resolveEndpointGoTypeExpr(comp.Type, fileImports, pkgsByImport)
			return false
		}
		return true
	})

	return found, foundIR
}

func hasNonSuccessStatusInChain(expr ast.Expr) bool {
	cur := expr
	for cur != nil {
		call, ok := cur.(*ast.CallExpr)
		if !ok {
			return false
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		if sel.Sel.Name == "Status" && len(call.Args) == 1 {
			return !isSuccessStatusExpr(call.Args[0])
		}
		cur = sel.X
	}
	return false
}

func isSuccessStatusExpr(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind == token.INT {
			code, err := strconv.Atoi(e.Value)
			return err == nil && code >= 200 && code < 300
		}
	case *ast.SelectorExpr:
		switch e.Sel.Name {
		case "StatusOK", "StatusCreated", "StatusAccepted", "StatusNonAuthoritativeInfo", "StatusNoContent", "StatusResetContent", "StatusPartialContent":
			return true
		}
	case *ast.Ident:
		switch e.Name {
		case "StatusOK", "StatusCreated", "StatusAccepted":
			return true
		}
	}
	return false
}

func resolveValueExprToTypeRefAndIR(
	expr ast.Expr,
	localVars map[string]ast.Expr,
	fileImports map[string]string,
	pkgsByImport map[string]*scannedPackage,
) (*EndpointTypeRef, *TypeExpr) {
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return resolveValueExprToTypeRefAndIR(e.X, localVars, fileImports, pkgsByImport)
	case *ast.UnaryExpr:
		if e.Op == token.AND || e.Op == token.MUL {
			return resolveValueExprToTypeRefAndIR(e.X, localVars, fileImports, pkgsByImport)
		}
	case *ast.Ident:
		if typ, ok := localVars[e.Name]; ok {
			return resolveTypeExprToRef(typ, fileImports, pkgsByImport), resolveEndpointGoTypeExpr(typ, fileImports, pkgsByImport)
		}
	case *ast.CompositeLit:
		if e.Type != nil {
			return resolveTypeExprToRef(e.Type, fileImports, pkgsByImport), resolveEndpointGoTypeExpr(e.Type, fileImports, pkgsByImport)
		}
	case *ast.CallExpr:
		if ident, ok := e.Fun.(*ast.Ident); ok && (ident.Name == "new" || ident.Name == "make") && len(e.Args) > 0 {
			return resolveTypeExprToRef(e.Args[0], fileImports, pkgsByImport), resolveEndpointGoTypeExpr(e.Args[0], fileImports, pkgsByImport)
		}
	}
	return nil, nil
}

func resolveTypeExprToRef(
	expr ast.Expr,
	fileImports map[string]string,
	pkgsByImport map[string]*scannedPackage,
) *EndpointTypeRef {
	if expr == nil {
		return nil
	}

	switch t := expr.(type) {
	case *ast.ParenExpr:
		return resolveTypeExprToRef(t.X, fileImports, pkgsByImport)

	case *ast.StarExpr:
		return resolveTypeExprToRef(t.X, fileImports, pkgsByImport)

	case *ast.SelectorExpr:
		pkgIdent, ok := t.X.(*ast.Ident)
		if !ok {
			return nil
		}
		importPath, ok := fileImports[pkgIdent.Name]
		if !ok {
			return nil
		}
		targetPkg, ok := pkgsByImport[importPath]
		if !ok {
			return nil
		}
		if _, exists := targetPkg.types[t.Sel.Name]; !exists {
			return nil
		}
		return &EndpointTypeRef{
			Parts: []TypeRefPart{{
				TSFilePath: targetPkg.tsFilePath,
				TypeName:   t.Sel.Name,
			}},
		}

	case *ast.ArrayType:
		elem := resolveTypeExprToRef(t.Elt, fileImports, pkgsByImport)
		if elem == nil {
			return nil
		}
		parts := append([]TypeRefPart(nil), elem.Parts...)
		parts = append(parts, TypeRefPart{Literal: "[]"})
		return &EndpointTypeRef{Parts: parts}

	case *ast.IndexExpr:
		base := resolveTypeExprToRef(t.X, fileImports, pkgsByImport)
		if base == nil {
			return nil
		}
		arg := resolveTypeArgToParts(t.Index, fileImports, pkgsByImport)
		parts := append([]TypeRefPart(nil), base.Parts...)
		parts = append(parts, TypeRefPart{Literal: "<"})
		parts = append(parts, arg...)
		parts = append(parts, TypeRefPart{Literal: ">"})
		return &EndpointTypeRef{Parts: parts}

	case *ast.IndexListExpr:
		base := resolveTypeExprToRef(t.X, fileImports, pkgsByImport)
		if base == nil {
			return nil
		}
		parts := append([]TypeRefPart(nil), base.Parts...)
		parts = append(parts, TypeRefPart{Literal: "<"})
		for i, idx := range t.Indices {
			if i > 0 {
				parts = append(parts, TypeRefPart{Literal: ", "})
			}
			parts = append(parts, resolveTypeArgToParts(idx, fileImports, pkgsByImport)...)
		}
		parts = append(parts, TypeRefPart{Literal: ">"})
		return &EndpointTypeRef{Parts: parts}
	}

	return nil
}

func resolveTypeArgToParts(
	expr ast.Expr,
	fileImports map[string]string,
	pkgsByImport map[string]*scannedPackage,
) []TypeRefPart {
	if ref := resolveTypeExprToRef(expr, fileImports, pkgsByImport); ref != nil {
		return ref.Parts
	}
	if ident, ok := expr.(*ast.Ident); ok {
		switch ident.Name {
		case "string":
			return []TypeRefPart{{Literal: "string"}}
		case "bool":
			return []TypeRefPart{{Literal: "boolean"}}
		case "int", "int8", "int16", "int32", "int64",
			"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
			"float32", "float64", "byte", "rune":
			return []TypeRefPart{{Literal: "number"}}
		}
	}
	return []TypeRefPart{{Literal: "unknown"}}
}

func typeRefHasDirSegment(ref *EndpointTypeRef, pkgsByImport map[string]*scannedPackage, segment string) bool {
	if ref == nil {
		return false
	}
	for _, part := range ref.Parts {
		if part.TSFilePath == "" {
			continue
		}
		for _, pkg := range pkgsByImport {
			if pkg.tsFilePath == part.TSFilePath {
				for _, seg := range strings.Split(filepath.ToSlash(pkg.relDir), "/") {
					if seg == segment {
						return true
					}
				}
			}
		}
	}
	return false
}
