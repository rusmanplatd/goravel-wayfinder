package kotlinshared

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

// TypePkgMap maps Go package import path -> Kotlin package name (e.g. com.acme.types.app.models).
type TypePkgMap map[string]string

// BuildTypePkgMap maps each scanned Go package import path to its Kotlin types subpackage.
func BuildTypePkgMap(basePkg string, pkgs []*ir.ScannedPackage) TypePkgMap {
	m := make(TypePkgMap, len(pkgs))
	for _, pkg := range pkgs {
		if pkg.ImportPath != "" {
			m[pkg.ImportPath] = SubPackageForRelDir(basePkg, "types", pkg.RelDir)
		}
	}
	return m
}

// ImportRegistry manages imports for a single Kotlin file.
type ImportRegistry struct {
	currentPkg   string
	typePkgByImp TypePkgMap
	imports      map[string]bool
	NeedJsonElem bool
}

// NewImportRegistry creates an ImportRegistry for a Kotlin file in currentPkg.
func NewImportRegistry(currentPkg string, typePkgByImp TypePkgMap) *ImportRegistry {
	return &ImportRegistry{
		currentPkg:   currentPkg,
		typePkgByImp: typePkgByImp,
		imports:      make(map[string]bool),
	}
}

// ResolveNamedRef resolves a Go package/type reference into a Kotlin type name.
func (r *ImportRegistry) ResolveNamedRef(pkgImportPath, typeName string) string {
	kotlinType := ToPascalCase(typeName)
	targetPkg, ok := r.typePkgByImp[pkgImportPath]
	if !ok || targetPkg == "" || targetPkg == r.currentPkg {
		return kotlinType
	}
	r.imports[targetPkg+"."+kotlinType] = true
	return kotlinType
}

// RenderImports renders sorted Kotlin import lines.
func (r *ImportRegistry) RenderImports(extra ...string) string {
	set := make(map[string]bool, len(r.imports)+len(extra)+1)
	for imp := range r.imports {
		set[imp] = true
	}
	for _, imp := range extra {
		if imp != "" {
			set[imp] = true
		}
	}
	if r.NeedJsonElem {
		set["kotlinx.serialization.json.JsonElement"] = true
	}
	if len(set) == 0 {
		return ""
	}
	sorted := make([]string, 0, len(set))
	for imp := range set {
		sorted = append(sorted, imp)
	}
	sort.Strings(sorted)
	var b strings.Builder
	for _, imp := range sorted {
		b.WriteString("import ")
		b.WriteString(imp)
		b.WriteString("\n")
	}
	return b.String()
}

// FormatKotlinType renders an ir.TypeExpr into a Kotlin type expression.
func FormatKotlinType(te *ir.TypeExpr, reg *ImportRegistry) string {
	if te == nil {
		reg.NeedJsonElem = true
		return "JsonElement"
	}
	switch te.Kind {
	case ir.TypeKindString, ir.TypeKindDateTime, ir.TypeKindFile:
		return "String"
	case ir.TypeKindInt:
		return "Long"
	case ir.TypeKindDouble:
		return "Double"
	case ir.TypeKindBool:
		return "Boolean"
	case ir.TypeKindAny:
		reg.NeedJsonElem = true
		return "JsonElement"
	case ir.TypeKindTypeParam:
		return te.TypeName
	case ir.TypeKindNullable:
		inner := FormatKotlinType(te.Elem, reg)
		if strings.HasSuffix(inner, "?") {
			return inner
		}
		return inner + "?"
	case ir.TypeKindList:
		return fmt.Sprintf("List<%s>", FormatKotlinType(te.Elem, reg))
	case ir.TypeKindMap:
		return fmt.Sprintf("Map<%s, %s>", FormatKotlinType(te.Key, reg), FormatKotlinType(te.Value, reg))
	case ir.TypeKindNamed:
		name := reg.ResolveNamedRef(te.PkgImportPath, te.TypeName)
		if len(te.TypeArgs) > 0 {
			args := make([]string, len(te.TypeArgs))
			for i, arg := range te.TypeArgs {
				args[i] = FormatKotlinType(arg, reg)
			}
			return fmt.Sprintf("%s<%s>", name, strings.Join(args, ", "))
		}
		return name
	default:
		reg.NeedJsonElem = true
		return "JsonElement"
	}
}

// GenerateTypes writes Kotlin @Serializable models & enums under kotlinSrcRoot/<basePkg>/types/.
func GenerateTypes(
	kotlinSrcRoot string,
	basePkg string,
	pkgs []*ir.ScannedPackage,
	pkgsByImport map[string]*ir.ScannedPackage,
) ([]string, int, TypePkgMap, error) {
	typePkgMap := BuildTypePkgMap(basePkg, pkgs)
	var generatedFiles []string
	totalTypes := 0

	for _, pkg := range pkgs {
		ktPkg := SubPackageForRelDir(basePkg, "types", pkg.RelDir)
		content, count := renderKotlinScannedPackage(ktPkg, pkg, pkgsByImport, typePkgMap)
		if count == 0 || content == "" {
			continue
		}
		fileName := ToPascalCase(filepath.Base(pkg.RelDir)) + "Types.kt"
		filePath := filepath.Join(kotlinSrcRoot, PackageToDir(ktPkg), fileName)
		if err := target.WriteFileWithDirs(filePath, content); err != nil {
			return nil, 0, nil, err
		}
		generatedFiles = append(generatedFiles, filePath)
		totalTypes += count
	}

	sort.Strings(generatedFiles)
	return generatedFiles, totalTypes, typePkgMap, nil
}

func renderKotlinScannedPackage(
	ktPkg string,
	pkg *ir.ScannedPackage,
	pkgsByImport map[string]*ir.ScannedPackage,
	typePkgMap TypePkgMap,
) (string, int) {
	reg := NewImportRegistry(ktPkg, typePkgMap)
	var blocks []string
	needSerialName := false
	needSerializable := false
	count := 0

	for _, typeName := range pkg.TypeOrder {
		st := pkg.Types[typeName]
		if st == nil {
			continue
		}

		if len(pkg.EnumValues[typeName]) > 0 {
			enumSrc, usedSerialName := renderKotlinEnum(pkg, typeName)
			if enumSrc != "" {
				blocks = append(blocks, enumSrc)
				needSerializable = true
				if usedSerialName {
					needSerialName = true
				}
				count++
			}
			continue
		}

		if st.IsStruct {
			structExpr, ok := st.Spec.Type.(*ast.StructType)
			if !ok {
				continue
			}
			structSrc, usedSerialName := renderKotlinStruct(pkg, st, structExpr, pkgsByImport, reg)
			blocks = append(blocks, structSrc)
			needSerializable = true
			if usedSerialName {
				needSerialName = true
			}
			count++
			continue
		}

		te := ir.ResolveGoTypeExpr(st.Spec.Type, st.Imports, pkgsByImport, pkg, st.TypeParams)
		blocks = append(blocks, fmt.Sprintf("typealias %s = %s\n", ToPascalCase(typeName), FormatKotlinType(te, reg)))
		count++
	}

	if count == 0 {
		return "", 0
	}

	var extraImports []string
	if needSerializable {
		extraImports = append(extraImports, "kotlinx.serialization.Serializable")
	}
	if needSerialName {
		extraImports = append(extraImports, "kotlinx.serialization.SerialName")
	}

	var b strings.Builder
	b.WriteString(GeneratedFileHeader)
	b.WriteString(fmt.Sprintf("package %s\n\n", ktPkg))
	if imps := reg.RenderImports(extraImports...); imps != "" {
		b.WriteString(imps)
		b.WriteString("\n")
	}
	b.WriteString(strings.Join(blocks, "\n"))
	return b.String(), count
}

func renderKotlinStruct(
	pkg *ir.ScannedPackage,
	st *ir.ScannedType,
	structExpr *ast.StructType,
	pkgsByImport map[string]*ir.ScannedPackage,
	reg *ImportRegistry,
) (string, bool) {
	className := ToPascalCase(st.Name)
	typeParamNames := ir.ExtractTypeParamNames(st.Spec.TypeParams)
	typeParamDecl := ""
	if len(typeParamNames) > 0 {
		typeParamDecl = "<" + strings.Join(typeParamNames, ", ") + ">"
	}

	fields := ir.CollectStructFields(structExpr, pkg, st, pkgsByImport, nil)
	if len(fields) == 0 {
		return fmt.Sprintf("@Serializable\nclass %s%s\n", className, typeParamDecl), false
	}

	var b strings.Builder
	b.WriteString("@Serializable\n")
	b.WriteString(fmt.Sprintf("data class %s%s(\n", className, typeParamDecl))

	usedSerialName := false
	for _, f := range fields {
		propName := ToCamelCase(f.JSONName)
		ktType := FormatKotlinType(f.Type, reg)
		isNullable := strings.HasSuffix(ktType, "?")

		cleanProp := strings.Trim(propName, "`")
		if cleanProp != f.JSONName {
			usedSerialName = true
			b.WriteString(fmt.Sprintf("    @SerialName(%q)\n", f.JSONName))
		}
		if isNullable {
			b.WriteString(fmt.Sprintf("    val %s: %s = null,\n", propName, ktType))
		} else {
			b.WriteString(fmt.Sprintf("    val %s: %s,\n", propName, ktType))
		}
	}
	b.WriteString(")\n")
	return b.String(), usedSerialName
}

func renderKotlinEnum(pkg *ir.ScannedPackage, goTypeName string) (string, bool) {
	enumName := ToPascalCase(goTypeName)

	type enumEntry struct {
		entryName string
		rawLit    string
	}
	var entries []enumEntry
	usedNames := make(map[string]bool)

	for _, constName := range pkg.ExportedConstOrder {
		sc := pkg.Consts[constName]
		if sc == nil || sc.TypeName != goTypeName || !sc.Resolved || sc.Val == nil {
			continue
		}
		var rawLit string
		switch sc.Val.Kind() {
		case constant.String:
			rawLit = constant.StringVal(sc.Val)
		case constant.Int:
			rawLit = sc.Val.ExactString()
		case constant.Float:
			f, _ := constant.Float64Val(sc.Val)
			rawLit = strconv.FormatFloat(f, 'f', -1, 64)
		case constant.Bool:
			rawLit = strconv.FormatBool(constant.BoolVal(sc.Val))
		default:
			continue
		}

		shortName := strings.TrimPrefix(constName, goTypeName)
		if shortName == "" {
			shortName = constName
		}
		entry := ToEnumEntry(shortName)
		if usedNames[entry] {
			entry = ToEnumEntry(constName)
		}
		usedNames[entry] = true
		entries = append(entries, enumEntry{entryName: entry, rawLit: rawLit})
	}

	if len(entries) == 0 {
		return "", false
	}

	var b strings.Builder
	b.WriteString("@Serializable\n")
	b.WriteString(fmt.Sprintf("enum class %s {\n", enumName))
	for i, e := range entries {
		b.WriteString(fmt.Sprintf("    @SerialName(%q)\n", e.rawLit))
		sep := ","
		if i == len(entries)-1 {
			sep = ";"
		}
		b.WriteString(fmt.Sprintf("    %s%s\n", e.entryName, sep))
	}
	b.WriteString("}\n")
	return b.String(), true
}
