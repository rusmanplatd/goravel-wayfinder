package swift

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

// swiftSymbolTable maps "pkgImportPath#GoTypeName" -> disambiguated Swift type name
// so all files inside Sources/<PackageName>/ compile cleanly in a single Swift module.
type swiftSymbolTable struct {
	names map[string]string
}

func buildSwiftSymbolTable(pkgs []*ir.ScannedPackage) *swiftSymbolTable {
	// Count how many packages define each PascalCase type name.
	counts := make(map[string]int)
	for _, pkg := range pkgs {
		for _, typeName := range pkg.TypeOrder {
			counts[toSwiftPascalCase(typeName)]++
		}
	}

	used := make(map[string]bool)
	names := make(map[string]string)

	for _, pkg := range pkgs {
		pkgPrefix := swiftPrefixFromRelDir(pkg.RelDir)
		for _, typeName := range pkg.TypeOrder {
			base := toSwiftPascalCase(typeName)
			candidate := base
			if counts[base] > 1 {
				candidate = pkgPrefix + base
			}
			for i := 2; used[candidate]; i++ {
				candidate = fmt.Sprintf("%s%d", candidate, i)
			}
			used[candidate] = true
			names[pkg.ImportPath+"#"+typeName] = candidate
		}
	}
	return &swiftSymbolTable{names: names}
}

func swiftPrefixFromRelDir(relDir string) string {
	parts := strings.Split(filepath.ToSlash(relDir), "/")
	var segs []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || p == "." || p == "app" || p == "http" {
			continue
		}
		segs = append(segs, toSwiftPascalCase(p))
	}
	if len(segs) == 0 {
		return "Pkg"
	}
	return strings.Join(segs, "")
}

func (s *swiftSymbolTable) resolve(pkgImportPath, typeName string) string {
	if s != nil {
		if n, ok := s.names[pkgImportPath+"#"+typeName]; ok {
			return n
		}
	}
	return toSwiftPascalCase(typeName)
}

func formatSwiftType(te *ir.TypeExpr, syms *swiftSymbolTable) string {
	if te == nil {
		return "AnyCodable"
	}
	switch te.Kind {
	case ir.TypeKindString, ir.TypeKindFile:
		return "String"
	case ir.TypeKindInt:
		return "Int"
	case ir.TypeKindDouble:
		return "Double"
	case ir.TypeKindBool:
		return "Bool"
	case ir.TypeKindDateTime:
		return "Date"
	case ir.TypeKindAny:
		return "AnyCodable"
	case ir.TypeKindTypeParam:
		return te.TypeName
	case ir.TypeKindNullable:
		inner := formatSwiftType(te.Elem, syms)
		if strings.HasSuffix(inner, "?") {
			return inner
		}
		return inner + "?"
	case ir.TypeKindList:
		return "[" + formatSwiftType(te.Elem, syms) + "]"
	case ir.TypeKindMap:
		return fmt.Sprintf("[%s: %s]", formatSwiftType(te.Key, syms), formatSwiftType(te.Value, syms))
	case ir.TypeKindNamed:
		name := syms.resolve(te.PkgImportPath, te.TypeName)
		if len(te.TypeArgs) > 0 {
			args := make([]string, len(te.TypeArgs))
			for i, a := range te.TypeArgs {
				args[i] = formatSwiftType(a, syms)
			}
			return fmt.Sprintf("%s<%s>", name, strings.Join(args, ", "))
		}
		return name
	default:
		return "AnyCodable"
	}
}

func generateSwiftTypes(
	typesDir string,
	pkgs []*ir.ScannedPackage,
	pkgsByImport map[string]*ir.ScannedPackage,
	syms *swiftSymbolTable,
) ([]string, int, error) {
	var generatedFiles []string
	totalTypes := 0

	for _, pkg := range pkgs {
		content, count := renderSwiftScannedPackage(pkg, pkgsByImport, syms)
		if count == 0 || content == "" {
			continue
		}
		subDir := swiftFolderForRelDir(pkg.RelDir)
		fileName := toSwiftPascalCase(filepath.Base(pkg.RelDir)) + "Types.swift"
		filePath := filepath.Join(typesDir, subDir, fileName)
		if err := target.WriteFileWithDirs(filePath, content); err != nil {
			return nil, 0, err
		}
		generatedFiles = append(generatedFiles, filePath)
		totalTypes += count
	}

	sort.Strings(generatedFiles)
	return generatedFiles, totalTypes, nil
}

func renderSwiftScannedPackage(
	pkg *ir.ScannedPackage,
	pkgsByImport map[string]*ir.ScannedPackage,
	syms *swiftSymbolTable,
) (string, int) {
	var blocks []string
	count := 0

	for _, typeName := range pkg.TypeOrder {
		st := pkg.Types[typeName]
		if st == nil {
			continue
		}
		swiftName := syms.resolve(pkg.ImportPath, typeName)

		if len(pkg.EnumValues[typeName]) > 0 {
			if enumSrc := renderSwiftEnum(pkg, typeName, swiftName); enumSrc != "" {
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
			blocks = append(blocks, renderSwiftStruct(pkg, st, structExpr, swiftName, pkgsByImport, syms))
			count++
			continue
		}

		te := ir.ResolveGoTypeExpr(st.Spec.Type, st.Imports, pkgsByImport, pkg, st.TypeParams)
		blocks = append(blocks, fmt.Sprintf("public typealias %s = %s\n", swiftName, formatSwiftType(te, syms)))
		count++
	}

	if count == 0 {
		return "", 0
	}

	var b strings.Builder
	b.WriteString(generatedFileHeader)
	b.WriteString("import Foundation\n\n")
	b.WriteString(strings.Join(blocks, "\n"))
	return b.String(), count
}

func renderSwiftStruct(
	pkg *ir.ScannedPackage,
	st *ir.ScannedType,
	structExpr *ast.StructType,
	swiftName string,
	pkgsByImport map[string]*ir.ScannedPackage,
	syms *swiftSymbolTable,
) string {
	tpNames := ir.ExtractTypeParamNames(st.Spec.TypeParams)
	tpDecl := ""
	if len(tpNames) > 0 {
		constrained := make([]string, len(tpNames))
		for i, n := range tpNames {
			constrained[i] = n + ": Codable & Sendable & Equatable"
		}
		tpDecl = "<" + strings.Join(constrained, ", ") + ">"
	}

	fields := ir.CollectStructFields(structExpr, pkg, st, pkgsByImport, nil)
	if len(fields) == 0 {
		return fmt.Sprintf("public struct %s%s: Codable, Sendable, Equatable {\n    public init() {}\n}\n", swiftName, tpDecl)
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("public struct %s%s: Codable, Sendable, Equatable {\n", swiftName, tpDecl))

	type swiftField struct {
		propName   string
		cleanName  string
		jsonKey    string
		swiftType  string
		isOptional bool
	}
	var sfList []swiftField
	needCodingKeys := false

	for _, f := range fields {
		propName := toSwiftCamelCase(f.JSONName)
		cleanName := strings.Trim(propName, "`")
		swiftType := formatSwiftType(f.Type, syms)
		isOpt := strings.HasSuffix(swiftType, "?")
		if cleanName != f.JSONName {
			needCodingKeys = true
		}
		sfList = append(sfList, swiftField{
			propName:   propName,
			cleanName:  cleanName,
			jsonKey:    f.JSONName,
			swiftType:  swiftType,
			isOptional: isOpt,
		})
	}

	for _, sf := range sfList {
		b.WriteString(fmt.Sprintf("    public let %s: %s\n", sf.propName, sf.swiftType))
	}

	b.WriteString("\n    public init(\n")
	for i, sf := range sfList {
		comma := ","
		if i == len(sfList)-1 {
			comma = ""
		}
		if sf.isOptional {
			b.WriteString(fmt.Sprintf("        %s: %s = nil%s\n", sf.propName, sf.swiftType, comma))
		} else {
			b.WriteString(fmt.Sprintf("        %s: %s%s\n", sf.propName, sf.swiftType, comma))
		}
	}
	b.WriteString("    ) {\n")
	for _, sf := range sfList {
		b.WriteString(fmt.Sprintf("        self.%s = %s\n", sf.propName, sf.propName))
	}
	b.WriteString("    }\n")

	if needCodingKeys {
		b.WriteString("\n    enum CodingKeys: String, CodingKey {\n")
		for _, sf := range sfList {
			if sf.cleanName != sf.jsonKey {
				b.WriteString(fmt.Sprintf("        case %s = %q\n", sf.propName, sf.jsonKey))
			} else {
				b.WriteString(fmt.Sprintf("        case %s\n", sf.propName))
			}
		}
		b.WriteString("    }\n")
	}

	b.WriteString("}\n")
	return b.String()
}

func renderSwiftEnum(pkg *ir.ScannedPackage, goTypeName, swiftName string) string {
	rawType := "String"
	type enumCase struct {
		caseName string
		rawLit   string
	}
	var cases []enumCase
	used := make(map[string]bool)

	for _, constName := range pkg.ExportedConstOrder {
		sc := pkg.Consts[constName]
		if sc == nil || sc.TypeName != goTypeName || !sc.Resolved || sc.Val == nil {
			continue
		}
		var rawLit string
		switch sc.Val.Kind() {
		case constant.String:
			rawType = "String"
			rawLit = strconv.Quote(constant.StringVal(sc.Val))
		case constant.Int:
			rawType = "Int"
			rawLit = sc.Val.ExactString()
		default:
			continue
		}
		shortName := strings.TrimPrefix(constName, goTypeName)
		if shortName == "" {
			shortName = constName
		}
		cName := toSwiftCamelCase(shortName)
		if used[cName] {
			cName = toSwiftCamelCase(constName)
		}
		used[cName] = true
		cases = append(cases, enumCase{caseName: cName, rawLit: rawLit})
	}

	if len(cases) == 0 {
		return ""
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("public enum %s: %s, Codable, Sendable, Equatable, CaseIterable {\n", swiftName, rawType))
	for _, c := range cases {
		b.WriteString(fmt.Sprintf("    case %s = %s\n", c.caseName, c.rawLit))
	}
	b.WriteString("}\n")
	return b.String()
}
