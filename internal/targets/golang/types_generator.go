package golang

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

type goPkgInfo struct {
	importPath string // generated Go import path, e.g. "<module>/types/app/models"
	pkgName    string // Go package identifier, e.g. "models"
	relOutDir  string // relative directory under outputPath, e.g. "types/app/models"
}

type goTypePkgMap map[string]goPkgInfo // Go source import path -> generated package info

func buildGoTypePkgMap(modulePath string, pkgs []*ir.ScannedPackage) goTypePkgMap {
	m := make(goTypePkgMap, len(pkgs))
	for _, pkg := range pkgs {
		if pkg.ImportPath == "" {
			continue
		}
		cleanRel := sanitizeGoRelDir(pkg.RelDir)
		relOut := "types"
		if cleanRel != "" {
			relOut = "types/" + cleanRel
		}
		pkgName := sanitizeGoPkgName(filepath.Base(relOut))
		m[pkg.ImportPath] = goPkgInfo{
			importPath: modulePath + "/" + relOut,
			pkgName:    pkgName,
			relOutDir:  relOut,
		}
	}
	return m
}

type goImportRegistry struct {
	currentImportPath string
	typePkgMap        goTypePkgMap
	stdImports        map[string]bool
	pkgAliases        map[string]string // generated import path -> local alias
	usedAliases       map[string]bool
}

func newGoImportRegistry(currentImportPath string, typePkgMap goTypePkgMap) *goImportRegistry {
	return &goImportRegistry{
		currentImportPath: currentImportPath,
		typePkgMap:        typePkgMap,
		stdImports:        make(map[string]bool),
		pkgAliases:        make(map[string]string),
		usedAliases:       make(map[string]bool),
	}
}

func (r *goImportRegistry) addStd(pkg string) {
	r.stdImports[pkg] = true
}

func (r *goImportRegistry) addExternal(importPath, preferredAlias string) string {
	if importPath == r.currentImportPath {
		return ""
	}
	if alias, ok := r.pkgAliases[importPath]; ok {
		return alias
	}
	base := sanitizeGoPkgName(preferredAlias)
	alias := base
	for i := 2; r.usedAliases[alias]; i++ {
		alias = fmt.Sprintf("%s%d", base, i)
	}
	r.pkgAliases[importPath] = alias
	r.usedAliases[alias] = true
	return alias
}

func (r *goImportRegistry) resolveNamedRef(goSrcImportPath, typeName string) string {
	exported := toGoExportedName(typeName)
	info, ok := r.typePkgMap[goSrcImportPath]
	if !ok || info.importPath == "" || info.importPath == r.currentImportPath {
		return exported
	}
	alias := r.addExternal(info.importPath, info.pkgName)
	return alias + "." + exported
}

func (r *goImportRegistry) renderImports() string {
	if len(r.stdImports) == 0 && len(r.pkgAliases) == 0 {
		return ""
	}
	stdList := make([]string, 0, len(r.stdImports))
	for p := range r.stdImports {
		stdList = append(stdList, p)
	}
	sort.Strings(stdList)

	extPaths := make([]string, 0, len(r.pkgAliases))
	for p := range r.pkgAliases {
		extPaths = append(extPaths, p)
	}
	sort.Strings(extPaths)

	var b strings.Builder
	b.WriteString("import (\n")
	for _, p := range stdList {
		b.WriteString(fmt.Sprintf("\t%q\n", p))
	}
	if len(stdList) > 0 && len(extPaths) > 0 {
		b.WriteString("\n")
	}
	for _, p := range extPaths {
		alias := r.pkgAliases[p]
		defaultName := filepath.Base(p)
		if alias == defaultName {
			b.WriteString(fmt.Sprintf("\t%q\n", p))
		} else {
			b.WriteString(fmt.Sprintf("\t%s %q\n", alias, p))
		}
	}
	b.WriteString(")\n\n")
	return b.String()
}

func formatGoType(te *ir.TypeExpr, reg *goImportRegistry) string {
	if te == nil {
		return "any"
	}
	switch te.Kind {
	case ir.TypeKindString, ir.TypeKindFile:
		return "string"
	case ir.TypeKindInt:
		return "int64"
	case ir.TypeKindDouble:
		return "float64"
	case ir.TypeKindBool:
		return "bool"
	case ir.TypeKindDateTime:
		reg.addStd("time")
		return "time.Time"
	case ir.TypeKindAny:
		return "any"
	case ir.TypeKindTypeParam:
		return te.TypeName
	case ir.TypeKindNullable:
		inner := formatGoType(te.Elem, reg)
		if strings.HasPrefix(inner, "*") || strings.HasPrefix(inner, "[]") || strings.HasPrefix(inner, "map[") || inner == "any" {
			return inner
		}
		return "*" + inner
	case ir.TypeKindList:
		return "[]" + formatGoType(te.Elem, reg)
	case ir.TypeKindMap:
		return fmt.Sprintf("map[%s]%s", formatGoType(te.Key, reg), formatGoType(te.Value, reg))
	case ir.TypeKindNamed:
		name := reg.resolveNamedRef(te.PkgImportPath, te.TypeName)
		if len(te.TypeArgs) > 0 {
			args := make([]string, len(te.TypeArgs))
			for i, a := range te.TypeArgs {
				args[i] = formatGoType(a, reg)
			}
			return fmt.Sprintf("%s[%s]", name, strings.Join(args, ", "))
		}
		return name
	default:
		return "any"
	}
}

func generateGoTypes(
	outputPath string,
	modulePath string,
	pkgs []*ir.ScannedPackage,
	pkgsByImport map[string]*ir.ScannedPackage,
) ([]string, int, goTypePkgMap, error) {
	typePkgMap := buildGoTypePkgMap(modulePath, pkgs)
	var generatedFiles []string
	totalTypes := 0

	for _, pkg := range pkgs {
		info, ok := typePkgMap[pkg.ImportPath]
		if !ok {
			continue
		}
		content, count := renderGoScannedPackage(info, pkg, pkgsByImport, typePkgMap)
		if count == 0 || content == "" {
			continue
		}
		filePath := filepath.Join(outputPath, filepath.FromSlash(info.relOutDir), "types.go")
		if err := target.WriteFileWithDirs(filePath, content); err != nil {
			return nil, 0, nil, err
		}
		generatedFiles = append(generatedFiles, filePath)
		totalTypes += count
	}

	sort.Strings(generatedFiles)
	return generatedFiles, totalTypes, typePkgMap, nil
}

func renderGoScannedPackage(
	info goPkgInfo,
	pkg *ir.ScannedPackage,
	pkgsByImport map[string]*ir.ScannedPackage,
	typePkgMap goTypePkgMap,
) (string, int) {
	reg := newGoImportRegistry(info.importPath, typePkgMap)
	var blocks []string
	count := 0

	for _, typeName := range pkg.TypeOrder {
		st := pkg.Types[typeName]
		if st == nil {
			continue
		}

		if len(pkg.EnumValues[typeName]) > 0 {
			enumSrc := renderGoEnum(pkg, typeName)
			if enumSrc != "" {
				blocks = append(blocks, enumSrc)
				count++
			}
			continue
		}

		if st.IsStruct {
			structExpr, ok := st.Spec.Type.(*ast.StructType)
			if !ok {
				continue
			}
			blocks = append(blocks, renderGoStruct(pkg, st, structExpr, pkgsByImport, reg))
			count++
			continue
		}

		te := ir.ResolveGoTypeExpr(st.Spec.Type, st.Imports, pkgsByImport, pkg, st.TypeParams)
		blocks = append(blocks, fmt.Sprintf("type %s = %s\n", toGoExportedName(typeName), formatGoType(te, reg)))
		count++
	}

	if count == 0 {
		return "", 0
	}

	var b strings.Builder
	b.WriteString(generatedFileHeader)
	b.WriteString(fmt.Sprintf("package %s\n\n", info.pkgName))
	b.WriteString(reg.renderImports())
	b.WriteString(strings.Join(blocks, "\n"))
	return b.String(), count
}

func renderGoStruct(
	pkg *ir.ScannedPackage,
	st *ir.ScannedType,
	structExpr *ast.StructType,
	pkgsByImport map[string]*ir.ScannedPackage,
	reg *goImportRegistry,
) string {
	structName := toGoExportedName(st.Name)
	tpNames := ir.ExtractTypeParamNames(st.Spec.TypeParams)
	tpDecl := ""
	if len(tpNames) > 0 {
		parts := make([]string, len(tpNames))
		for i, n := range tpNames {
			parts[i] = n + " any"
		}
		tpDecl = "[" + strings.Join(parts, ", ") + "]"
	}

	fields := ir.CollectStructFields(structExpr, pkg, st, pkgsByImport, nil)
	if len(fields) == 0 {
		return fmt.Sprintf("type %s%s struct{}\n", structName, tpDecl)
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("type %s%s struct {\n", structName, tpDecl))
	usedFieldNames := make(map[string]bool)
	for _, f := range fields {
		fieldName := toGoExportedName(f.GoName)
		if usedFieldNames[fieldName] {
			fieldName = toGoExportedName(f.JSONName)
		}
		for i := 2; usedFieldNames[fieldName]; i++ {
			fieldName = fmt.Sprintf("%s%d", fieldName, i)
		}
		usedFieldNames[fieldName] = true

		goType := formatGoType(f.Type, reg)
		tag := f.JSONName
		if f.Optional || strings.HasPrefix(goType, "*") {
			tag += ",omitempty"
		}
		b.WriteString(fmt.Sprintf("\t%s %s `json:%q`\n", fieldName, goType, tag))
	}
	b.WriteString("}\n")
	return b.String()
}

func renderGoEnum(pkg *ir.ScannedPackage, goTypeName string) string {
	enumName := toGoExportedName(goTypeName)
	baseType := "string"
	type entry struct {
		name string
		lit  string
	}
	var entries []entry
	for _, constName := range pkg.ExportedConstOrder {
		sc := pkg.Consts[constName]
		if sc == nil || sc.TypeName != goTypeName || !sc.Resolved || sc.Val == nil {
			continue
		}
		var lit string
		switch sc.Val.Kind() {
		case constant.String:
			baseType = "string"
			lit = strconv.Quote(constant.StringVal(sc.Val))
		case constant.Int:
			baseType = "int64"
			lit = sc.Val.ExactString()
		case constant.Float:
			baseType = "float64"
			f, _ := constant.Float64Val(sc.Val)
			lit = strconv.FormatFloat(f, 'f', -1, 64)
		case constant.Bool:
			baseType = "bool"
			lit = strconv.FormatBool(constant.BoolVal(sc.Val))
		default:
			continue
		}
		entries = append(entries, entry{name: toGoExportedName(constName), lit: lit})
	}
	if len(entries) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("type %s %s\n\n", enumName, baseType))
	b.WriteString("const (\n")
	for _, e := range entries {
		b.WriteString(fmt.Sprintf("\t%s %s = %s\n", e.name, enumName, e.lit))
	}
	b.WriteString(")\n")
	return b.String()
}
