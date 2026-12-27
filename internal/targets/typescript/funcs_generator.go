package typescript

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"sort"
	"strings"

	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
)

func resolvePackageVars(pkg *ir.ScannedPackage) {
	resolving := make(map[string]bool)

	var resolve func(sv *ir.ScannedVar) (string, bool)
	resolve = func(sv *ir.ScannedVar) (string, bool) {
		if sv.Resolved {
			return sv.TSValue, sv.TSValue != ""
		}
		if resolving[sv.Name] {
			return "", false
		}
		resolving[sv.Name] = true
		defer delete(resolving, sv.Name)

		tsVal, ok := evalVarExpr(sv.Expr, pkg, 0, resolve)
		sv.Resolved = true
		if !ok || tsVal == "" {
			return "", false
		}
		sv.TSValue = tsVal
		return tsVal, true
	}

	names := make([]string, 0, len(pkg.Vars))
	for name := range pkg.Vars {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		if !ast.IsExported(name) {
			continue
		}
		// Avoid name collisions with already exported types or constants.
		if _, exists := pkg.Types[name]; exists {
			continue
		}
		if _, exists := pkg.Consts[name]; exists {
			continue
		}
		sv := pkg.Vars[name]
		if _, ok := resolve(sv); !ok {
			continue
		}
		pkg.ExportedVarOrder = append(pkg.ExportedVarOrder, name)
	}
}

func evalVarExpr(
	expr ast.Expr,
	pkg *ir.ScannedPackage,
	indent int,
	resolveVar func(sv *ir.ScannedVar) (string, bool),
) (string, bool) {
	switch e := expr.(type) {
	case *ast.CompositeLit:
		switch e.Type.(type) {
		case *ast.ArrayType:
			if len(e.Elts) == 0 {
				return "[]", true
			}
			elemIndent := strings.Repeat("    ", indent+1)
			closeIndent := strings.Repeat("    ", indent)
			var b strings.Builder
			b.WriteString("[\n")
			for _, elt := range e.Elts {
				if _, isKV := elt.(*ast.KeyValueExpr); isKV {
					return "", false
				}
				val, ok := evalVarExpr(elt, pkg, indent+1, resolveVar)
				if !ok {
					return "", false
				}
				b.WriteString(elemIndent)
				b.WriteString(val)
				b.WriteString(",\n")
			}
			b.WriteString(closeIndent)
			b.WriteString("]")
			return b.String(), true

		case *ast.MapType:
			if len(e.Elts) == 0 {
				return "{}", true
			}
			elemIndent := strings.Repeat("    ", indent+1)
			closeIndent := strings.Repeat("    ", indent)
			var b strings.Builder
			b.WriteString("{\n")
			for _, elt := range e.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					return "", false
				}
				keyVal, ok := ir.EvalConstExpr(kv.Key, 0, pkg, func(name string) (constant.Value, bool) {
					if sc, exists := pkg.Consts[name]; exists && sc.Val != nil {
						return sc.Val, true
					}
					return nil, false
				})
				if !ok || keyVal == nil {
					return "", false
				}
				var tsKey string
				switch keyVal.Kind() {
				case constant.String:
					tsKey = formatTSPropertyName(constant.StringVal(keyVal))
				case constant.Int:
					tsKey = keyVal.ExactString()
				default:
					return "", false
				}
				val, ok := evalVarExpr(kv.Value, pkg, indent+1, resolveVar)
				if !ok {
					return "", false
				}
				b.WriteString(elemIndent)
				b.WriteString(tsKey)
				b.WriteString(": ")
				b.WriteString(val)
				b.WriteString(",\n")
			}
			b.WriteString(closeIndent)
			b.WriteString("}")
			return b.String(), true

		default:
			return "", false
		}

	case *ast.Ident:
		if e.Name == "nil" {
			return "null", true
		}
		if sv, exists := pkg.Vars[e.Name]; exists {
			return resolveVar(sv)
		}
	}

	val, ok := ir.EvalConstExpr(expr, 0, pkg, func(name string) (constant.Value, bool) {
		if sc, exists := pkg.Consts[name]; exists && sc.Val != nil {
			return sc.Val, true
		}
		return nil, false
	})
	if !ok || val == nil {
		return "", false
	}
	return ir.FormatConstValue(val)
}

func resolvePackageFuncs(pkg *ir.ScannedPackage) {
	if len(pkg.Funcs) == 0 {
		return
	}

	names := make([]string, 0, len(pkg.Funcs))
	for name := range pkg.Funcs {
		names = append(names, name)
	}
	sort.Strings(names)

	exportedConsts := make(map[string]bool, len(pkg.ExportedConstOrder))
	for _, n := range pkg.ExportedConstOrder {
		exportedConsts[n] = true
	}
	exportedVars := make(map[string]bool, len(pkg.ExportedVarOrder))
	for _, n := range pkg.ExportedVarOrder {
		exportedVars[n] = true
	}

	resolvedFuncs := make(map[string]bool)

	// Iterative fixpoint so functions calling other pure functions in the same package resolve cleanly.
	for pass := 0; pass < 4; pass++ {
		progressed := false
		for _, name := range names {
			if resolvedFuncs[name] {
				continue
			}
			// Avoid name collisions with exported types, consts, or vars.
			if _, exists := pkg.Types[name]; exists {
				continue
			}
			if exportedConsts[name] || exportedVars[name] {
				continue
			}
			sf := pkg.Funcs[name]
			if hasWayfinderIgnoreComment(sf.Decl.Doc) {
				continue
			}
			code, ok := transpileGoFunc(sf, pkg, exportedConsts, exportedVars, resolvedFuncs)
			if !ok {
				continue
			}
			sf.TSCode = code
			resolvedFuncs[name] = true
			progressed = true
		}
		if !progressed {
			break
		}
	}

	for _, name := range names {
		if resolvedFuncs[name] {
			pkg.ExportedFuncOrder = append(pkg.ExportedFuncOrder, name)
		}
	}
}

func hasWayfinderIgnoreComment(doc *ast.CommentGroup) bool {
	if doc == nil {
		return false
	}
	for _, c := range doc.List {
		if strings.Contains(c.Text, "wayfinder:ignore") {
			return true
		}
	}
	return false
}

type funcParamInfo struct {
	name      string
	tsType    string
	isPointer bool
}

type funcTranspiler struct {
	pkg            *ir.ScannedPackage
	sf             *ir.ScannedFunc
	exportedConsts map[string]bool
	exportedVars   map[string]bool
	resolvedFuncs  map[string]bool
	locals         map[string]bool
	reassigned     map[string]bool
}

func transpileGoFunc(
	sf *ir.ScannedFunc,
	pkg *ir.ScannedPackage,
	exportedConsts map[string]bool,
	exportedVars map[string]bool,
	resolvedFuncs map[string]bool,
) (string, bool) {
	decl := sf.Decl
	if decl.Recv != nil || decl.Body == nil || decl.Type.TypeParams != nil {
		return "", false
	}

	// Only support 0 or 1 return value.
	returnTS := "void"
	if decl.Type.Results != nil {
		totalResults := 0
		var retExpr ast.Expr
		for _, field := range decl.Type.Results.List {
			if len(field.Names) == 0 {
				totalResults++
			} else {
				totalResults += len(field.Names)
			}
			retExpr = field.Type
		}
		if totalResults > 1 {
			return "", false
		}
		if totalResults == 1 {
			tsType, ok := mapFuncTypeExpr(retExpr, pkg)
			if !ok {
				return "", false
			}
			returnTS = tsType
		}
	}

	// Map parameters.
	var params []funcParamInfo
	if decl.Type.Params != nil {
		for _, field := range decl.Type.Params.List {
			if len(field.Names) == 0 {
				return "", false
			}
			_, isPtr := field.Type.(*ast.StarExpr)
			tsType, ok := mapFuncTypeExpr(field.Type, pkg)
			if !ok {
				return "", false
			}
			for _, ident := range field.Names {
				if ident.Name == "_" {
					return "", false
				}
				params = append(params, funcParamInfo{
					name:      ident.Name,
					tsType:    tsType,
					isPointer: isPtr,
				})
			}
		}
	}

	// Trailing pointer parameters become optional (`param?: T | null`) in TypeScript.
	optionalFrom := len(params)
	for i := len(params) - 1; i >= 0; i-- {
		if params[i].isPointer {
			optionalFrom = i
		} else {
			break
		}
	}

	ft := &funcTranspiler{
		pkg:            pkg,
		sf:             sf,
		exportedConsts: exportedConsts,
		exportedVars:   exportedVars,
		resolvedFuncs:  resolvedFuncs,
		locals:         make(map[string]bool),
		reassigned:     collectReassignedVars(decl.Body),
	}
	for _, p := range params {
		ft.locals[p.name] = true
	}

	bodyStr, ok := ft.transpileStmtList(decl.Body.List, 1)
	if !ok {
		return "", false
	}

	var paramDecls []string
	for i, p := range params {
		if i >= optionalFrom {
			paramDecls = append(paramDecls, fmt.Sprintf("%s?: %s", p.name, p.tsType))
		} else {
			paramDecls = append(paramDecls, fmt.Sprintf("%s: %s", p.name, p.tsType))
		}
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("export function %s(%s): %s {\n", sf.Name, strings.Join(paramDecls, ", "), returnTS))
	b.WriteString(bodyStr)
	b.WriteString("}\n")
	return b.String(), true
}

func mapFuncTypeExpr(expr ast.Expr, pkg *ir.ScannedPackage) (string, bool) {
	switch t := expr.(type) {
	case *ast.Ident:
		switch t.Name {
		case "string":
			return "string", true
		case "bool":
			return "boolean", true
		case "int", "int8", "int16", "int32", "int64",
			"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
			"float32", "float64", "byte", "rune":
			return "number", true
		case "any":
			return "unknown", true
		}
		if _, ok := pkg.Types[t.Name]; ok {
			return t.Name, true
		}
		return "", false

	case *ast.InterfaceType:
		if t.Methods == nil || len(t.Methods.List) == 0 {
			return "unknown", true
		}
		return "", false

	case *ast.StarExpr:
		inner, ok := mapFuncTypeExpr(t.X, pkg)
		if !ok {
			return "", false
		}
		if inner == "unknown" || strings.HasSuffix(inner, "| null") {
			return inner, true
		}
		return inner + " | null", true

	case *ast.ArrayType:
		if t.Len != nil {
			return "", false
		}
		if ident, ok := t.Elt.(*ast.Ident); ok && ident.Name == "byte" {
			return "string", true
		}
		elem, ok := mapFuncTypeExpr(t.Elt, pkg)
		if !ok {
			return "", false
		}
		if strings.Contains(elem, " | ") {
			return fmt.Sprintf("(%s)[]", elem), true
		}
		return elem + "[]", true

	default:
		return "", false
	}
}

func collectReassignedVars(body *ast.BlockStmt) map[string]bool {
	reassigned := make(map[string]bool)
	ast.Inspect(body, func(n ast.Node) bool {
		switch s := n.(type) {
		case *ast.AssignStmt:
			if s.Tok != token.DEFINE {
				for _, lhs := range s.Lhs {
					if ident, ok := lhs.(*ast.Ident); ok {
						reassigned[ident.Name] = true
					}
				}
			}
		case *ast.IncDecStmt:
			if ident, ok := s.X.(*ast.Ident); ok {
				reassigned[ident.Name] = true
			}
		}
		return true
	})
	return reassigned
}

func (ft *funcTranspiler) transpileStmtList(stmts []ast.Stmt, indent int) (string, bool) {
	var b strings.Builder
	pad := strings.Repeat("    ", indent)

	for i := 0; i < len(stmts); i++ {
		// Handle Go idiom:
		//   s, ok := val.(string)
		//   if !ok { return ... }
		if i+1 < len(stmts) {
			if out, ok := ft.tryTranspileTypeAssertGuard(stmts[i], stmts[i+1], indent); ok {
				b.WriteString(out)
				i++
				continue
			}
		}

		out, ok := ft.transpileStmt(stmts[i], indent, pad)
		if !ok {
			return "", false
		}
		b.WriteString(out)
	}
	return b.String(), true
}

func (ft *funcTranspiler) tryTranspileTypeAssertGuard(s1, s2 ast.Stmt, indent int) (string, bool) {
	assign, ok := s1.(*ast.AssignStmt)
	if !ok || assign.Tok != token.DEFINE || len(assign.Lhs) != 2 || len(assign.Rhs) != 1 {
		return "", false
	}
	valIdent, ok1 := assign.Lhs[0].(*ast.Ident)
	okIdent, ok2 := assign.Lhs[1].(*ast.Ident)
	ta, ok3 := assign.Rhs[0].(*ast.TypeAssertExpr)
	if !ok1 || !ok2 || !ok3 || ta.Type == nil {
		return "", false
	}
	jsType, ok := goTypeToJSTypeof(ta.Type)
	if !ok {
		return "", false
	}

	ifStmt, ok := s2.(*ast.IfStmt)
	if !ok || ifStmt.Init != nil || ifStmt.Else != nil {
		return "", false
	}
	unary, ok := ifStmt.Cond.(*ast.UnaryExpr)
	if !ok || unary.Op != token.NOT {
		return "", false
	}
	condIdent, ok := unary.X.(*ast.Ident)
	if !ok || condIdent.Name != okIdent.Name {
		return "", false
	}

	targetExpr, ok := ft.transpileExpr(ta.X)
	if !ok {
		return "", false
	}

	pad := strings.Repeat("    ", indent)
	bodyStr, ok := ft.transpileStmtList(ifStmt.Body.List, indent+1)
	if !ok {
		return "", false
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("%sif (typeof %s !== '%s') {\n", pad, targetExpr, jsType))
	b.WriteString(bodyStr)
	b.WriteString(fmt.Sprintf("%s}\n", pad))
	if valIdent.Name != "_" {
		kw := "const"
		if ft.reassigned[valIdent.Name] {
			kw = "let"
		}
		ft.locals[valIdent.Name] = true
		b.WriteString(fmt.Sprintf("%s%s %s = %s\n", pad, kw, valIdent.Name, targetExpr))
	}
	return b.String(), true
}

func goTypeToJSTypeof(expr ast.Expr) (string, bool) {
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return "", false
	}
	switch ident.Name {
	case "string":
		return "string", true
	case "bool":
		return "boolean", true
	case "int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
		"float32", "float64", "byte", "rune":
		return "number", true
	default:
		return "", false
	}
}

func (ft *funcTranspiler) transpileStmt(stmt ast.Stmt, indent int, pad string) (string, bool) {
	switch s := stmt.(type) {
	case *ast.ReturnStmt:
		if len(s.Results) == 0 {
			return pad + "return\n", true
		}
		if len(s.Results) != 1 {
			return "", false
		}
		val, ok := ft.transpileExpr(s.Results[0])
		if !ok {
			return "", false
		}
		return fmt.Sprintf("%sreturn %s\n", pad, val), true

	case *ast.IfStmt:
		return ft.transpileIfStmt(s, indent, pad)

	case *ast.AssignStmt:
		if len(s.Lhs) != 1 || len(s.Rhs) != 1 {
			return "", false
		}
		lhsIdent, ok := s.Lhs[0].(*ast.Ident)
		if !ok || lhsIdent.Name == "_" {
			return "", false
		}
		rhs, ok := ft.transpileExpr(s.Rhs[0])
		if !ok {
			return "", false
		}
		switch s.Tok {
		case token.DEFINE:
			kw := "const"
			if ft.reassigned[lhsIdent.Name] {
				kw = "let"
			}
			ft.locals[lhsIdent.Name] = true
			return fmt.Sprintf("%s%s %s = %s\n", pad, kw, lhsIdent.Name, rhs), true
		case token.ASSIGN, token.ADD_ASSIGN, token.SUB_ASSIGN, token.MUL_ASSIGN, token.QUO_ASSIGN:
			if !ft.locals[lhsIdent.Name] {
				return "", false
			}
			return fmt.Sprintf("%s%s %s %s\n", pad, lhsIdent.Name, s.Tok.String(), rhs), true
		default:
			return "", false
		}

	case *ast.DeclStmt:
		genDecl, ok := s.Decl.(*ast.GenDecl)
		if !ok || genDecl.Tok != token.VAR || len(genDecl.Specs) != 1 {
			return "", false
		}
		vs, ok := genDecl.Specs[0].(*ast.ValueSpec)
		if !ok || len(vs.Names) != 1 {
			return "", false
		}
		name := vs.Names[0].Name
		if name == "_" {
			return "", false
		}
		ft.locals[name] = true
		if len(vs.Values) == 1 {
			rhs, ok := ft.transpileExpr(vs.Values[0])
			if !ok {
				return "", false
			}
			kw := "const"
			if ft.reassigned[name] {
				kw = "let"
			}
			return fmt.Sprintf("%s%s %s = %s\n", pad, kw, name, rhs), true
		}
		if vs.Type != nil {
			zeroVal, ok := goZeroValueTS(vs.Type)
			if !ok {
				return "", false
			}
			tsType, ok := mapFuncTypeExpr(vs.Type, ft.pkg)
			if !ok {
				return "", false
			}
			return fmt.Sprintf("%slet %s: %s = %s\n", pad, name, tsType, zeroVal), true
		}
		return "", false

	case *ast.RangeStmt:
		if s.Tok != token.DEFINE {
			return "", false
		}
		rangeExpr, ok := ft.transpileExpr(s.X)
		if !ok {
			return "", false
		}
		keyIdent, _ := s.Key.(*ast.Ident)
		valIdent, _ := s.Value.(*ast.Ident)
		if keyIdent != nil && keyIdent.Name == "_" && valIdent != nil && valIdent.Name != "_" {
			ft.locals[valIdent.Name] = true
			bodyStr, ok := ft.transpileStmtList(s.Body.List, indent+1)
			if !ok {
				return "", false
			}
			return fmt.Sprintf("%sfor (const %s of %s) {\n%s%s}\n", pad, valIdent.Name, rangeExpr, bodyStr, pad), true
		}
		return "", false

	case *ast.IncDecStmt:
		ident, ok := s.X.(*ast.Ident)
		if !ok || !ft.locals[ident.Name] {
			return "", false
		}
		return fmt.Sprintf("%s%s%s\n", pad, ident.Name, s.Tok.String()), true

	default:
		return "", false
	}
}

func (ft *funcTranspiler) transpileIfStmt(s *ast.IfStmt, indent int, pad string) (string, bool) {
	// Special case: `if s, ok := val.(string); ok { ... }`
	if s.Init != nil {
		if assign, ok := s.Init.(*ast.AssignStmt); ok && assign.Tok == token.DEFINE && len(assign.Lhs) == 2 && len(assign.Rhs) == 1 {
			valIdent, ok1 := assign.Lhs[0].(*ast.Ident)
			okIdent, ok2 := assign.Lhs[1].(*ast.Ident)
			ta, ok3 := assign.Rhs[0].(*ast.TypeAssertExpr)
			if ok1 && ok2 && ok3 && ta.Type != nil {
				jsType, ok := goTypeToJSTypeof(ta.Type)
				if !ok {
					return "", false
				}
				negated := false
				if ci, ok := s.Cond.(*ast.Ident); ok && ci.Name == okIdent.Name {
					negated = false
				} else if u, ok := s.Cond.(*ast.UnaryExpr); ok && u.Op == token.NOT {
					if ci, ok := u.X.(*ast.Ident); ok && ci.Name == okIdent.Name {
						negated = true
					} else {
						return "", false
					}
				} else {
					return "", false
				}

				targetExpr, ok := ft.transpileExpr(ta.X)
				if !ok {
					return "", false
				}
				op := "==="
				if negated {
					op = "!=="
				}

				var b strings.Builder
				b.WriteString(fmt.Sprintf("%sif (typeof %s %s '%s') {\n", pad, targetExpr, op, jsType))
				if !negated && valIdent.Name != "_" {
					kw := "const"
					if ft.reassigned[valIdent.Name] {
						kw = "let"
					}
					ft.locals[valIdent.Name] = true
					b.WriteString(fmt.Sprintf("%s    %s %s = %s\n", pad, kw, valIdent.Name, targetExpr))
				}
				bodyStr, ok := ft.transpileStmtList(s.Body.List, indent+1)
				if !ok {
					return "", false
				}
				b.WriteString(bodyStr)
				b.WriteString(fmt.Sprintf("%s}", pad))
				if s.Else != nil {
					elseStr, ok := ft.transpileElse(s.Else, indent, pad)
					if !ok {
						return "", false
					}
					b.WriteString(elseStr)
				} else {
					b.WriteString("\n")
				}
				return b.String(), true
			}
		}
		return "", false
	}

	cond, ok := ft.transpileExpr(s.Cond)
	if !ok {
		return "", false
	}
	bodyStr, ok := ft.transpileStmtList(s.Body.List, indent+1)
	if !ok {
		return "", false
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("%sif (%s) {\n%s%s}", pad, cond, bodyStr, pad))
	if s.Else != nil {
		elseStr, ok := ft.transpileElse(s.Else, indent, pad)
		if !ok {
			return "", false
		}
		b.WriteString(elseStr)
	} else {
		b.WriteString("\n")
	}
	return b.String(), true
}

func (ft *funcTranspiler) transpileElse(elseStmt ast.Stmt, indent int, pad string) (string, bool) {
	switch e := elseStmt.(type) {
	case *ast.IfStmt:
		ifStr, ok := ft.transpileIfStmt(e, indent, pad)
		if !ok {
			return "", false
		}
		return " else " + strings.TrimPrefix(ifStr, pad), true
	case *ast.BlockStmt:
		bodyStr, ok := ft.transpileStmtList(e.List, indent+1)
		if !ok {
			return "", false
		}
		return fmt.Sprintf(" else {\n%s%s}\n", bodyStr, pad), true
	default:
		return "", false
	}
}

func goZeroValueTS(expr ast.Expr) (string, bool) {
	switch t := expr.(type) {
	case *ast.Ident:
		switch t.Name {
		case "string":
			return "''", true
		case "bool":
			return "false", true
		case "int", "int8", "int16", "int32", "int64",
			"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
			"float32", "float64", "byte", "rune":
			return "0", true
		}
	case *ast.ArrayType:
		if t.Len == nil {
			return "[]", true
		}
	}
	return "", false
}

func (ft *funcTranspiler) transpileExpr(expr ast.Expr) (string, bool) {
	switch e := expr.(type) {
	case *ast.BasicLit:
		val := constant.MakeFromLiteral(e.Value, e.Kind, 0)
		if val.Kind() == constant.Unknown {
			return "", false
		}
		return ir.FormatConstValue(val)

	case *ast.Ident:
		switch e.Name {
		case "true", "false":
			return e.Name, true
		case "nil":
			return "null", true
		}
		if ft.locals[e.Name] {
			return e.Name, true
		}
		if ft.exportedConsts[e.Name] || ft.exportedVars[e.Name] || ft.resolvedFuncs[e.Name] {
			return e.Name, true
		}
		if sc, exists := ft.pkg.Consts[e.Name]; exists && sc.TSValue != "" {
			return sc.TSValue, true
		}
		return "", false

	case *ast.StarExpr:
		// Pointer dereference: in TS, after a null guard, the variable is already narrowed to T.
		return ft.transpileExpr(e.X)

	case *ast.ParenExpr:
		inner, ok := ft.transpileExpr(e.X)
		if !ok {
			return "", false
		}
		return "(" + inner + ")", true

	case *ast.UnaryExpr:
		inner, ok := ft.transpileExpr(e.X)
		if !ok {
			return "", false
		}
		switch e.Op {
		case token.NOT:
			return "!" + inner, true
		case token.SUB:
			return "-" + inner, true
		case token.ADD:
			return "+" + inner, true
		default:
			return "", false
		}

	case *ast.BinaryExpr:
		lhs, ok := ft.transpileExpr(e.X)
		if !ok {
			return "", false
		}
		rhs, ok := ft.transpileExpr(e.Y)
		if !ok {
			return "", false
		}
		isNilCmp := isNilIdent(e.X) || isNilIdent(e.Y)
		var op string
		switch e.Op {
		case token.EQL:
			if isNilCmp {
				op = "=="
			} else {
				op = "==="
			}
		case token.NEQ:
			if isNilCmp {
				op = "!="
			} else {
				op = "!=="
			}
		case token.LAND, token.LOR, token.ADD, token.SUB, token.MUL, token.QUO, token.REM,
			token.LSS, token.LEQ, token.GTR, token.GEQ:
			op = e.Op.String()
		default:
			return "", false
		}
		return fmt.Sprintf("%s %s %s", lhs, op, rhs), true

	case *ast.CompositeLit:
		if arr, ok := e.Type.(*ast.ArrayType); ok && arr.Len == nil {
			var elems []string
			for _, elt := range e.Elts {
				if _, isKV := elt.(*ast.KeyValueExpr); isKV {
					return "", false
				}
				v, ok := ft.transpileExpr(elt)
				if !ok {
					return "", false
				}
				elems = append(elems, v)
			}
			return "[" + strings.Join(elems, ", ") + "]", true
		}
		return "", false

	case *ast.IndexExpr:
		x, ok := ft.transpileExpr(e.X)
		if !ok {
			return "", false
		}
		idx, ok := ft.transpileExpr(e.Index)
		if !ok {
			return "", false
		}
		return fmt.Sprintf("%s[%s]", x, idx), true

	case *ast.CallExpr:
		return ft.transpileCallExpr(e)

	default:
		return "", false
	}
}

func (ft *funcTranspiler) transpileCallExpr(call *ast.CallExpr) (string, bool) {
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		// Builtin len(x)
		if fun.Name == "len" && len(call.Args) == 1 {
			arg, ok := ft.transpileExpr(call.Args[0])
			if !ok {
				return "", false
			}
			return arg + ".length", true
		}
		// Type conversions: string(x), DbSchemaType(x), int(x), etc.
		if len(call.Args) == 1 {
			if fun.Name == "string" {
				return ft.transpileExpr(call.Args[0])
			}
			if _, isLocalType := ft.pkg.Types[fun.Name]; isLocalType {
				return ft.transpileExpr(call.Args[0])
			}
			if ir.IsScalarBuiltinType(fun.Name) {
				arg, ok := ft.transpileExpr(call.Args[0])
				if !ok {
					return "", false
				}
				if fun.Name == "bool" {
					return fmt.Sprintf("Boolean(%s)", arg), true
				}
				return fmt.Sprintf("Number(%s)", arg), true
			}
		}
		// Call to another resolved function in the same package.
		if ft.resolvedFuncs[fun.Name] {
			var args []string
			for _, a := range call.Args {
				tsArg, ok := ft.transpileExpr(a)
				if !ok {
					return "", false
				}
				args = append(args, tsArg)
			}
			return fmt.Sprintf("%s(%s)", fun.Name, strings.Join(args, ", ")), true
		}
		return "", false

	case *ast.SelectorExpr:
		pkgIdent, ok := fun.X.(*ast.Ident)
		if !ok {
			return "", false
		}
		impPath := ft.sf.Imports[pkgIdent.Name]
		switch impPath {
		case "strings":
			return ft.transpileStringsCall(fun.Sel.Name, call.Args)
		case "slices":
			return ft.transpileSlicesCall(fun.Sel.Name, call.Args)
		}
		return "", false

	default:
		return "", false
	}
}

func (ft *funcTranspiler) transpileStringsCall(method string, rawArgs []ast.Expr) (string, bool) {
	args := make([]string, len(rawArgs))
	for i, a := range rawArgs {
		v, ok := ft.transpileExpr(a)
		if !ok {
			return "", false
		}
		args[i] = v
	}

	switch method {
	case "TrimSpace":
		if len(args) == 1 {
			return fmt.Sprintf("%s.trim()", args[0]), true
		}
	case "ToLower":
		if len(args) == 1 {
			return fmt.Sprintf("%s.toLowerCase()", args[0]), true
		}
	case "ToUpper":
		if len(args) == 1 {
			return fmt.Sprintf("%s.toUpperCase()", args[0]), true
		}
	case "ReplaceAll":
		if len(args) == 3 {
			return fmt.Sprintf("%s.replaceAll(%s, %s)", args[0], args[1], args[2]), true
		}
	case "HasPrefix":
		if len(args) == 2 {
			return fmt.Sprintf("%s.startsWith(%s)", args[0], args[1]), true
		}
	case "HasSuffix":
		if len(args) == 2 {
			return fmt.Sprintf("%s.endsWith(%s)", args[0], args[1]), true
		}
	case "Contains":
		if len(args) == 2 {
			return fmt.Sprintf("%s.includes(%s)", args[0], args[1]), true
		}
	case "Split":
		if len(args) == 2 {
			return fmt.Sprintf("%s.split(%s)", args[0], args[1]), true
		}
	case "Join":
		if len(args) == 2 {
			return fmt.Sprintf("%s.join(%s)", args[0], args[1]), true
		}
	}
	return "", false
}

func (ft *funcTranspiler) transpileSlicesCall(method string, rawArgs []ast.Expr) (string, bool) {
	args := make([]string, len(rawArgs))
	for i, a := range rawArgs {
		v, ok := ft.transpileExpr(a)
		if !ok {
			return "", false
		}
		args[i] = v
	}

	switch method {
	case "Contains":
		if len(args) == 2 {
			return fmt.Sprintf("(%s as readonly unknown[]).includes(%s)", args[0], args[1]), true
		}
	}
	return "", false
}

func isNilIdent(expr ast.Expr) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == "nil"
}
