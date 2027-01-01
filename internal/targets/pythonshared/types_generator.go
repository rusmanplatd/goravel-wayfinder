package pythonshared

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

// TypeModuleMap maps Go source import path -> generated Python module path.
type TypeModuleMap map[string]string

// BuildTypeModuleMap maps each scanned Go package import path to its Python types module path.
func BuildTypeModuleMap(basePkg string, pkgs []*ir.ScannedPackage) TypeModuleMap {
	m := make(TypeModuleMap, len(pkgs))
	for _, pkg := range pkgs {
		if pkg.ImportPath != "" {
			m[pkg.ImportPath] = ModulePathForRelDir(basePkg, "types", pkg.RelDir)
		}
	}
	return m
}

// ImportRegistry tracks Python imports for a single module and resolves symbol collisions with aliases.
type ImportRegistry struct {
	currentMod   string
	typeModByImp TypeModuleMap
	byLocalName  map[string]string            // localName -> "module:symbol"
	byModSym     map[string]string            // "module:symbol" -> localName
	fromImports  map[string]map[string]string // module -> symbol -> localName
}

// NewImportRegistry creates an ImportRegistry for a Python module.
func NewImportRegistry(currentMod string, typeModByImp TypeModuleMap) *ImportRegistry {
	return &ImportRegistry{
		currentMod:   currentMod,
		typeModByImp: typeModByImp,
		byLocalName:  make(map[string]string),
		byModSym:     make(map[string]string),
		fromImports:  make(map[string]map[string]string),
	}
}

// ReserveLocal reserves a locally defined symbol name so imported symbols alias around it.
func (r *ImportRegistry) ReserveLocal(name string) {
	r.byLocalName[name] = r.currentMod + ":" + name
}

// AddImport imports symbol from mod and returns the local identifier to reference in code.
func (r *ImportRegistry) AddImport(mod, symbol string) string {
	if mod == "" || mod == r.currentMod {
		return symbol
	}
	key := mod + ":" + symbol
	if local, ok := r.byModSym[key]; ok {
		return local
	}
	local := symbol
	for i := 2; ; i++ {
		if existing, taken := r.byLocalName[local]; !taken || existing == key {
			break
		}
		local = fmt.Sprintf("%s_%d", symbol, i)
	}
	r.byLocalName[local] = key
	r.byModSym[key] = local
	if r.fromImports[mod] == nil {
		r.fromImports[mod] = make(map[string]string)
	}
	r.fromImports[mod][symbol] = local
	return local
}

// ResolveNamedRef resolves a Go package/type reference into a Python class name (importing if cross-module).
func (r *ImportRegistry) ResolveNamedRef(pkgImportPath, typeName string) string {
	pyType := ToPascalCase(typeName)
	targetMod, ok := r.typeModByImp[pkgImportPath]
	if !ok || targetMod == "" || targetMod == r.currentMod {
		return pyType
	}
	return r.AddImport(targetMod, pyType)
}

// RenderImports renders deterministic, sorted `from ... import ...` lines.
func (r *ImportRegistry) RenderImports() string {
	if len(r.fromImports) == 0 {
		return ""
	}
	mods := make([]string, 0, len(r.fromImports))
	for m := range r.fromImports {
		mods = append(mods, m)
	}
	sort.Strings(mods)

	var b strings.Builder
	for _, mod := range mods {
		syms := make([]string, 0, len(r.fromImports[mod]))
		for sym := range r.fromImports[mod] {
			syms = append(syms, sym)
		}
		sort.Strings(syms)
		parts := make([]string, 0, len(syms))
		for _, sym := range syms {
			local := r.fromImports[mod][sym]
			if local != sym {
				parts = append(parts, fmt.Sprintf("%s as %s", sym, local))
			} else {
				parts = append(parts, sym)
			}
		}
		b.WriteString(fmt.Sprintf("from %s import %s\n", mod, strings.Join(parts, ", ")))
	}
	return b.String()
}

// FormatPythonType renders an ir.TypeExpr into a Python 3.10+ type annotation.
func FormatPythonType(te *ir.TypeExpr, reg *ImportRegistry) string {
	if te == nil {
		return reg.AddImport("typing", "Any")
	}
	switch te.Kind {
	case ir.TypeKindString, ir.TypeKindFile:
		return "str"
	case ir.TypeKindInt:
		return "int"
	case ir.TypeKindDouble:
		return "float"
	case ir.TypeKindBool:
		return "bool"
	case ir.TypeKindDateTime:
		return reg.AddImport("datetime", "datetime")
	case ir.TypeKindAny:
		return reg.AddImport("typing", "Any")
	case ir.TypeKindTypeParam:
		return te.TypeName
	case ir.TypeKindNullable:
		inner := FormatPythonType(te.Elem, reg)
		if strings.HasSuffix(inner, "| None") {
			return inner
		}
		return inner + " | None"
	case ir.TypeKindList:
		return fmt.Sprintf("list[%s]", FormatPythonType(te.Elem, reg))
	case ir.TypeKindMap:
		return fmt.Sprintf("dict[%s, %s]", FormatPythonType(te.Key, reg), FormatPythonType(te.Value, reg))
	case ir.TypeKindNamed:
		name := reg.ResolveNamedRef(te.PkgImportPath, te.TypeName)
		if len(te.TypeArgs) > 0 {
			args := make([]string, len(te.TypeArgs))
			for i, a := range te.TypeArgs {
				args[i] = FormatPythonType(a, reg)
			}
			return fmt.Sprintf("%s[%s]", name, strings.Join(args, ", "))
		}
		return name
	default:
		return reg.AddImport("typing", "Any")
	}
}

// GenerateTypes writes one Python package module (`__init__.py`) per scanned Go package under srcRoot/<basePkg>/types/.
func GenerateTypes(
	srcRoot string,
	basePkg string,
	pkgs []*ir.ScannedPackage,
	pkgsByImport map[string]*ir.ScannedPackage,
) ([]string, int, TypeModuleMap, error) {
	typeModMap := BuildTypeModuleMap(basePkg, pkgs)
	var generatedFiles []string
	totalTypes := 0

	for _, pkg := range pkgs {
		pyMod := ModulePathForRelDir(basePkg, "types", pkg.RelDir)
		content, count := renderPythonTypesModule(pyMod, pkg, pkgsByImport, typeModMap)
		if count == 0 || content == "" {
			continue
		}
		filePath := filepath.Join(srcRoot, ModuleToDir(pyMod), "__init__.py")
		if err := target.WriteFileWithDirs(filePath, content); err != nil {
			return nil, 0, nil, err
		}
		generatedFiles = append(generatedFiles, filePath)
		totalTypes += count
	}

	sort.Strings(generatedFiles)
	return generatedFiles, totalTypes, typeModMap, nil
}

func renderPythonTypesModule(
	pyMod string,
	pkg *ir.ScannedPackage,
	pkgsByImport map[string]*ir.ScannedPackage,
	typeModMap TypeModuleMap,
) (string, int) {
	reg := NewImportRegistry(pyMod, typeModMap)

	// Reserve all locally emitted class names first to prevent import shadowing.
	var exportedNames []string
	for _, typeName := range pkg.TypeOrder {
		st := pkg.Types[typeName]
		if st == nil {
			continue
		}
		if len(pkg.EnumValues[typeName]) > 0 || st.IsStruct {
			cls := ToPascalCase(typeName)
			reg.ReserveLocal(cls)
			exportedNames = append(exportedNames, cls)
		}
	}
	if len(exportedNames) == 0 {
		return "", 0
	}

	typeVarSet := make(map[string]bool)
	var typeVarOrder []string
	var classBlocks []string
	var modelNames []string
	count := 0

	for _, typeName := range pkg.TypeOrder {
		st := pkg.Types[typeName]
		if st == nil {
			continue
		}
		className := ToPascalCase(typeName)
		if len(pkg.EnumValues[typeName]) > 0 {
			block := renderPythonEnumClass(pkg, typeName, className, reg)
			if block != "" {
				classBlocks = append(classBlocks, block)
				count++
			}
		} else if st.IsStruct {
			structExpr, ok := st.Spec.Type.(*ast.StructType)
			if !ok {
				continue
			}
			block, tps := renderPythonModelClass(pkg, st, structExpr, className, pkgsByImport, reg)
			for _, tp := range tps {
				if !typeVarSet[tp] {
					typeVarSet[tp] = true
					typeVarOrder = append(typeVarOrder, tp)
				}
			}
			if block != "" {
				classBlocks = append(classBlocks, block)
				modelNames = append(modelNames, className)
				count++
			}
		}
	}

	if count == 0 {
		return "", 0
	}

	var b strings.Builder
	b.WriteString(GeneratedFileHeader)
	b.WriteString("from __future__ import annotations\n\n")
	if imps := reg.RenderImports(); imps != "" {
		b.WriteString(imps)
		b.WriteString("\n")
	}

	if len(typeVarOrder) > 0 {
		for _, tp := range typeVarOrder {
			b.WriteString(fmt.Sprintf("%s = TypeVar(%q)\n", tp, tp))
		}
		b.WriteString("\n")
	}

	b.WriteString(strings.Join(classBlocks, "\n\n"))
	b.WriteString("\n")

	if len(modelNames) > 0 {
		b.WriteString("\n")
		for _, m := range modelNames {
			b.WriteString(fmt.Sprintf("%s.model_rebuild()\n", m))
		}
	}

	b.WriteString("\n__all__ = [\n")
	for _, name := range exportedNames {
		b.WriteString(fmt.Sprintf("    %q,\n", name))
	}
	b.WriteString("]\n")

	return b.String(), count
}

func renderPythonEnumClass(
	pkg *ir.ScannedPackage,
	typeName string,
	className string,
	reg *ImportRegistry,
) string {
	base := "str"
	type entry struct {
		member string
		lit    string
	}
	var entries []entry
	usedMembers := make(map[string]bool)

	for _, constName := range pkg.ExportedConstOrder {
		sc := pkg.Consts[constName]
		if sc == nil || sc.TypeName != typeName || !sc.Resolved || sc.Val == nil {
			continue
		}
		var lit string
		switch sc.Val.Kind() {
		case constant.String:
			base = "str"
			lit = strconv.Quote(constant.StringVal(sc.Val))
		case constant.Int:
			base = "int"
			lit = sc.Val.ExactString()
		default:
			continue
		}
		short := strings.TrimPrefix(constName, typeName)
		if short == "" {
			short = constName
		}
		member := ToEnumMember(short)
		if usedMembers[member] {
			member = ToEnumMember(constName)
		}
		for i := 2; usedMembers[member]; i++ {
			member = fmt.Sprintf("%s_%d", member, i)
		}
		usedMembers[member] = true
		entries = append(entries, entry{member: member, lit: lit})
	}
	if len(entries) == 0 {
		return ""
	}

	enumCls := reg.AddImport("enum", "Enum")
	var b strings.Builder
	b.WriteString(fmt.Sprintf("class %s(%s, %s):\n", className, base, enumCls))
	for _, e := range entries {
		b.WriteString(fmt.Sprintf("    %s = %s\n", e.member, e.lit))
	}
	return b.String()
}

func renderPythonModelClass(
	pkg *ir.ScannedPackage,
	st *ir.ScannedType,
	structExpr *ast.StructType,
	className string,
	pkgsByImport map[string]*ir.ScannedPackage,
	reg *ImportRegistry,
) (string, []string) {
	baseModel := reg.AddImport("pydantic", "BaseModel")
	configDict := reg.AddImport("pydantic", "ConfigDict")

	tpNames := ir.ExtractTypeParamNames(st.Spec.TypeParams)
	bases := []string{baseModel}
	if len(tpNames) > 0 {
		genericCls := reg.AddImport("typing", "Generic")
		reg.AddImport("typing", "TypeVar")
		bases = append(bases, fmt.Sprintf("%s[%s]", genericCls, strings.Join(tpNames, ", ")))
	}

	fields := ir.CollectStructFields(structExpr, pkg, st, pkgsByImport, nil)

	var b strings.Builder
	b.WriteString(fmt.Sprintf("class %s(%s):\n", className, strings.Join(bases, ", ")))
	b.WriteString(fmt.Sprintf("    model_config = %s(populate_by_name=True)\n", configDict))

	usedNames := make(map[string]bool)
	for _, f := range fields {
		attrName := ToSnakeCase(f.JSONName)
		for i := 2; usedNames[attrName]; i++ {
			attrName = fmt.Sprintf("%s_%d", attrName, i)
		}
		usedNames[attrName] = true

		pyType := FormatPythonType(f.Type, reg)
		isOptional := f.Optional || (f.Type != nil && f.Type.Kind == ir.TypeKindNullable)
		if isOptional && !strings.HasSuffix(pyType, "| None") && pyType != "Any" {
			pyType += " | None"
		}

		needAlias := attrName != f.JSONName
		if needAlias {
			fieldFn := reg.AddImport("pydantic", "Field")
			if isOptional {
				b.WriteString(fmt.Sprintf("    %s: %s = %s(default=None, alias=%q)\n", attrName, pyType, fieldFn, f.JSONName))
			} else {
				b.WriteString(fmt.Sprintf("    %s: %s = %s(alias=%q)\n", attrName, pyType, fieldFn, f.JSONName))
			}
		} else if isOptional {
			b.WriteString(fmt.Sprintf("    %s: %s = None\n", attrName, pyType))
		} else {
			b.WriteString(fmt.Sprintf("    %s: %s\n", attrName, pyType))
		}
	}

	return b.String(), tpNames
}
