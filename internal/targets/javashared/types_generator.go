package javashared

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

// TypePkgMap maps Go source import path -> generated Java package name.
type TypePkgMap map[string]string

// BuildTypePkgMap maps each scanned Go package import path to its Java types subpackage.
func BuildTypePkgMap(basePkg string, pkgs []*ir.ScannedPackage) TypePkgMap {
	m := make(TypePkgMap, len(pkgs))
	for _, pkg := range pkgs {
		if pkg.ImportPath != "" {
			m[pkg.ImportPath] = SubPackageForRelDir(basePkg, "types", pkg.RelDir)
		}
	}
	return m
}

// ImportRegistry tracks Java imports for a single compilation unit and resolves
// simple-name collisions by falling back to fully qualified class names.
type ImportRegistry struct {
	currentPkg   string
	typePkgByImp TypePkgMap
	bySimpleName map[string]string // simple class name -> full FQN imported
	imports      map[string]bool
}

// NewImportRegistry creates an ImportRegistry for a Java file in currentPkg.
func NewImportRegistry(currentPkg string, typePkgByImp TypePkgMap) *ImportRegistry {
	return &ImportRegistry{
		currentPkg:   currentPkg,
		typePkgByImp: typePkgByImp,
		bySimpleName: make(map[string]string),
		imports:      make(map[string]bool),
	}
}

// AddImport imports an explicit FQN (e.g. "java.util.List") and returns its simple name
// (or the FQN if another class with the same simple name is already imported).
func (r *ImportRegistry) AddImport(fqn string) string {
	lastDot := strings.LastIndex(fqn, ".")
	if lastDot < 0 {
		return fqn
	}
	pkg := fqn[:lastDot]
	simple := fqn[lastDot+1:]
	if pkg == r.currentPkg || pkg == "java.lang" {
		r.bySimpleName[simple] = fqn
		return simple
	}
	if existing, ok := r.bySimpleName[simple]; ok {
		if existing == fqn {
			return simple
		}
		return fqn
	}
	r.bySimpleName[simple] = fqn
	r.imports[fqn] = true
	return simple
}

// ResolveNamedRef resolves a Go package/type reference into a Java class name (importing if safe).
func (r *ImportRegistry) ResolveNamedRef(pkgImportPath, typeName string) string {
	javaType := ToPascalCase(typeName)
	targetPkg, ok := r.typePkgByImp[pkgImportPath]
	if !ok || targetPkg == "" || targetPkg == r.currentPkg {
		return javaType
	}
	return r.AddImport(targetPkg + "." + javaType)
}

// RenderImports renders sorted Java import statements.
func (r *ImportRegistry) RenderImports(extra ...string) string {
	for _, e := range extra {
		if e != "" {
			r.AddImport(e)
		}
	}
	if len(r.imports) == 0 {
		return ""
	}
	list := make([]string, 0, len(r.imports))
	for imp := range r.imports {
		list = append(list, imp)
	}
	sort.Strings(list)
	var b strings.Builder
	for _, imp := range list {
		b.WriteString("import ")
		b.WriteString(imp)
		b.WriteString(";\n")
	}
	return b.String()
}

// FormatJavaType renders a language-agnostic ir.TypeExpr into a Java 17+ type expression.
func FormatJavaType(te *ir.TypeExpr, reg *ImportRegistry) string {
	if te == nil {
		return "Object"
	}
	switch te.Kind {
	case ir.TypeKindString, ir.TypeKindFile:
		return "String"
	case ir.TypeKindInt:
		return "Long"
	case ir.TypeKindDouble:
		return "Double"
	case ir.TypeKindBool:
		return "Boolean"
	case ir.TypeKindDateTime:
		return reg.AddImport("java.time.OffsetDateTime")
	case ir.TypeKindAny:
		return "Object"
	case ir.TypeKindTypeParam:
		return te.TypeName
	case ir.TypeKindNullable:
		return FormatJavaType(te.Elem, reg)
	case ir.TypeKindList:
		listName := reg.AddImport("java.util.List")
		return fmt.Sprintf("%s<%s>", listName, FormatJavaType(te.Elem, reg))
	case ir.TypeKindMap:
		mapName := reg.AddImport("java.util.Map")
		return fmt.Sprintf("%s<%s, %s>", mapName, FormatJavaType(te.Key, reg), FormatJavaType(te.Value, reg))
	case ir.TypeKindNamed:
		name := reg.ResolveNamedRef(te.PkgImportPath, te.TypeName)
		if len(te.TypeArgs) > 0 {
			args := make([]string, len(te.TypeArgs))
			for i, a := range te.TypeArgs {
				args[i] = FormatJavaType(a, reg)
			}
			return fmt.Sprintf("%s<%s>", name, strings.Join(args, ", "))
		}
		return name
	default:
		return "Object"
	}
}

// IsParameterizedType reports whether te renders as a generic Java type (requiring TypeReference / ParameterizedTypeReference).
func IsParameterizedType(te *ir.TypeExpr) bool {
	if te == nil {
		return false
	}
	switch te.Kind {
	case ir.TypeKindNullable:
		return IsParameterizedType(te.Elem)
	case ir.TypeKindList, ir.TypeKindMap:
		return true
	case ir.TypeKindNamed:
		return len(te.TypeArgs) > 0
	default:
		return false
	}
}

// GenerateTypes writes one Java file per public record or enum under javaSrcRoot/<pkg>/types/.
func GenerateTypes(
	javaSrcRoot string,
	basePkg string,
	pkgs []*ir.ScannedPackage,
	pkgsByImport map[string]*ir.ScannedPackage,
) ([]string, int, TypePkgMap, error) {
	typePkgMap := BuildTypePkgMap(basePkg, pkgs)
	var generatedFiles []string
	totalTypes := 0

	for _, pkg := range pkgs {
		javaPkg := SubPackageForRelDir(basePkg, "types", pkg.RelDir)
		pkgDir := filepath.Join(javaSrcRoot, PackageToDir(javaPkg))

		for _, typeName := range pkg.TypeOrder {
			st := pkg.Types[typeName]
			if st == nil {
				continue
			}

			className := ToPascalCase(typeName)
			var content string
			if len(pkg.EnumValues[typeName]) > 0 {
				content = renderJavaEnumFile(javaPkg, pkg, typeName, className)
			} else if st.IsStruct {
				structExpr, ok := st.Spec.Type.(*ast.StructType)
				if !ok {
					continue
				}
				content = renderJavaRecordFile(javaPkg, pkg, st, structExpr, className, pkgsByImport, typePkgMap)
			} else {
				continue
			}

			if content == "" {
				continue
			}
			filePath := filepath.Join(pkgDir, className+".java")
			if err := target.WriteFileWithDirs(filePath, content); err != nil {
				return nil, 0, nil, err
			}
			generatedFiles = append(generatedFiles, filePath)
			totalTypes++
		}
	}

	sort.Strings(generatedFiles)
	return generatedFiles, totalTypes, typePkgMap, nil
}

func renderJavaRecordFile(
	javaPkg string,
	pkg *ir.ScannedPackage,
	st *ir.ScannedType,
	structExpr *ast.StructType,
	className string,
	pkgsByImport map[string]*ir.ScannedPackage,
	typePkgMap TypePkgMap,
) string {
	reg := NewImportRegistry(javaPkg, typePkgMap)
	reg.AddImport("com.fasterxml.jackson.annotation.JsonInclude")
	reg.AddImport("com.fasterxml.jackson.annotation.JsonProperty")

	tpNames := ir.ExtractTypeParamNames(st.Spec.TypeParams)
	tpDecl := ""
	if len(tpNames) > 0 {
		tpDecl = "<" + strings.Join(tpNames, ", ") + ">"
	}

	fields := ir.CollectStructFields(structExpr, pkg, st, pkgsByImport, nil)

	var components []string
	usedNames := make(map[string]bool)
	for _, f := range fields {
		propName := ToCamelCase(f.JSONName)
		for i := 2; usedNames[propName]; i++ {
			propName = fmt.Sprintf("%s%d", propName, i)
		}
		usedNames[propName] = true

		javaType := FormatJavaType(f.Type, reg)
		components = append(components, fmt.Sprintf("    @JsonProperty(%q) %s %s", f.JSONName, javaType, propName))
	}

	var b strings.Builder
	b.WriteString(GeneratedFileHeader)
	b.WriteString(fmt.Sprintf("package %s;\n\n", javaPkg))
	if imps := reg.RenderImports(); imps != "" {
		b.WriteString(imps)
		b.WriteString("\n")
	}
	b.WriteString("@JsonInclude(JsonInclude.Include.NON_NULL)\n")
	if len(components) == 0 {
		b.WriteString(fmt.Sprintf("public record %s%s() {}\n", className, tpDecl))
	} else {
		b.WriteString(fmt.Sprintf("public record %s%s(\n%s\n) {}\n", className, tpDecl, strings.Join(components, ",\n")))
	}
	return b.String()
}

func renderJavaEnumFile(javaPkg string, pkg *ir.ScannedPackage, goTypeName, className string) string {
	valType := "String"
	type entry struct {
		constName string
		lit       string
	}
	var entries []entry
	used := make(map[string]bool)

	for _, constName := range pkg.ExportedConstOrder {
		sc := pkg.Consts[constName]
		if sc == nil || sc.TypeName != goTypeName || !sc.Resolved || sc.Val == nil {
			continue
		}
		var lit string
		switch sc.Val.Kind() {
		case constant.String:
			valType = "String"
			lit = strconv.Quote(constant.StringVal(sc.Val))
		case constant.Int:
			valType = "Long"
			lit = sc.Val.ExactString() + "L"
		default:
			continue
		}
		short := strings.TrimPrefix(constName, goTypeName)
		if short == "" {
			short = constName
		}
		ec := ToEnumConstant(short)
		if used[ec] {
			ec = ToEnumConstant(constName)
		}
		used[ec] = true
		entries = append(entries, entry{constName: ec, lit: lit})
	}
	if len(entries) == 0 {
		return ""
	}

	var b strings.Builder
	b.WriteString(GeneratedFileHeader)
	b.WriteString(fmt.Sprintf("package %s;\n\n", javaPkg))
	b.WriteString("import com.fasterxml.jackson.annotation.JsonCreator;\n")
	b.WriteString("import com.fasterxml.jackson.annotation.JsonValue;\n\n")
	b.WriteString(fmt.Sprintf("public enum %s {\n", className))
	for i, e := range entries {
		sep := ","
		if i == len(entries)-1 {
			sep = ";"
		}
		b.WriteString(fmt.Sprintf("    %s(%s)%s\n", e.constName, e.lit, sep))
	}
	b.WriteString(fmt.Sprintf(`
    private final %s value;

    %s(%s value) {
        this.value = value;
    }

    @JsonValue
    public %s getValue() {
        return value;
    }

    @JsonCreator
    public static %s fromValue(%s value) {
        for (%s item : values()) {
            if (item.value.equals(value)) {
                return item;
            }
        }
        throw new IllegalArgumentException("Unknown %s value: " + value);
    }
}
`, valType, className, valType, valType, className, valType, className, className))
	return b.String()
}
