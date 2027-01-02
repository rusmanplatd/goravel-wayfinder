package dart

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

// dartReservedWords contains Dart hard reserved words that cannot be used as identifiers.
// Contextual/built-in keywords such as "show", "hide", "get", "set", "type", "on", "of",
// and "async" are valid member/field/parameter identifiers in Dart and intentionally omitted.
var dartReservedWords = map[string]bool{
	"assert": true, "break": true, "case": true, "catch": true, "class": true,
	"const": true, "continue": true, "default": true, "do": true, "else": true,
	"enum": true, "extends": true, "false": true, "final": true, "finally": true,
	"for": true, "if": true, "in": true, "is": true, "new": true, "null": true,
	"rethrow": true, "return": true, "super": true, "switch": true, "this": true,
	"throw": true, "true": true, "try": true, "var": true, "void": true,
	"while": true, "with": true,
}

// toDartSnakeCase converts an identifier or path segment into Dart snake_case.
// Examples: "PostController" -> "post_controller", "HTTPHandler" -> "http_handler",
// "userID" -> "user_id", "user-profile" -> "user_profile".
func toDartSnakeCase(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "item"
	}

	runes := []rune(s)
	var b strings.Builder
	prevUnderscore := false

	for i, r := range runes {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			if b.Len() > 0 && !prevUnderscore {
				b.WriteRune('_')
				prevUnderscore = true
			}
			continue
		}

		if unicode.IsUpper(r) {
			if i > 0 && !prevUnderscore {
				prev := runes[i-1]
				nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
				if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
					b.WriteRune('_')
				}
			}
			b.WriteRune(unicode.ToLower(r))
			prevUnderscore = false
			continue
		}

		b.WriteRune(r)
		prevUnderscore = false
	}

	out := strings.Trim(b.String(), "_")
	if out == "" {
		return "item"
	}
	if unicode.IsDigit(rune(out[0])) {
		out = "_" + out
	}
	return out
}

// toDartCamelCase converts a Go identifier, JSON tag, or route segment to idiomatic
// Dart lowerCamelCase and escapes Dart reserved words.
func toDartCamelCase(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "value"
	}

	// Normalize via snake_case so acronyms like "UserID" -> "userId" and "HTTPStatus" -> "httpStatus".
	snake := toDartSnakeCase(s)
	parts := strings.Split(snake, "_")
	var b strings.Builder
	for _, part := range parts {
		if part == "" {
			continue
		}
		if b.Len() == 0 {
			b.WriteString(part)
		} else {
			runes := []rune(part)
			runes[0] = unicode.ToUpper(runes[0])
			b.WriteString(string(runes))
		}
	}

	out := b.String()
	if out == "" {
		return "value"
	}
	if unicode.IsDigit(rune(out[0])) {
		out = "v" + out
	}
	return escapeDartIdentifier(out)
}

// toDartPascalCase converts an identifier or segment to idiomatic Dart UpperCamelCase.
func toDartPascalCase(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "Item"
	}
	snake := toDartSnakeCase(s)
	parts := strings.Split(snake, "_")
	var b strings.Builder
	for _, part := range parts {
		if part == "" {
			continue
		}
		runes := []rune(part)
		runes[0] = unicode.ToUpper(runes[0])
		b.WriteString(string(runes))
	}
	out := b.String()
	if out == "" {
		return "Item"
	}
	if unicode.IsDigit(rune(out[0])) {
		out = "T" + out
	}
	if dartReservedWords[out] {
		out += "Type"
	}
	return out
}

// escapeDartIdentifier ensures name is not a Dart reserved word.
func escapeDartIdentifier(name string) string {
	if dartReservedWords[name] {
		return name + "Value"
	}
	return name
}

// deriveDartPackageName resolves a valid pub.dev Dart package name ([a-z][a-z0-9_]*).
func deriveDartPackageName(explicit, outputPath, modulePrefix string) string {
	candidates := []string{explicit}
	if outputPath != "" {
		base := filepath.Base(filepath.Clean(outputPath))
		if base != "" && base != "." && base != "/" && base != "dart" && base != "wayfinder" {
			candidates = append(candidates, base)
		}
	}
	if modulePrefix != "" {
		parts := strings.Split(strings.Trim(modulePrefix, "/"), "/")
		if len(parts) > 0 && parts[len(parts)-1] != "" {
			candidates = append(candidates, parts[len(parts)-1]+"_client")
		}
	}

	for _, c := range candidates {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		norm := sanitizeDartPackageName(c)
		if norm != "" {
			return norm
		}
	}
	return "wayfinder_client"
}

func sanitizeDartPackageName(raw string) string {
	snake := toDartSnakeCase(raw)
	var b strings.Builder
	for _, r := range snake {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		return ""
	}
	if out[0] >= '0' && out[0] <= '9' {
		out = "pkg_" + out
	}
	if dartReservedWords[out] {
		out += "_pkg"
	}
	return out
}

func relativeDartImport(fromFile, toFile string) string {
	rel, err := filepath.Rel(filepath.Dir(fromFile), toFile)
	if err != nil {
		return filepath.ToSlash(toFile)
	}
	return filepath.ToSlash(rel)
}

func escapeDartString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `'`, `\'`)
	s = strings.ReplaceAll(s, `$`, `\$`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	s = strings.ReplaceAll(s, "\r", `\r`)
	s = strings.ReplaceAll(s, "\t", `\t`)
	return s
}

func renderDartPubspec(target target.TargetOptions, pkgName string) string {
	version := target.PackageVersion
	if version == "" {
		version = "0.1.0"
	}
	description := target.PackageDescription
	if description == "" {
		description = "Auto-generated Goravel Wayfinder Dart/Dio client package."
	}
	sdkConstraint := target.OptionString("sdk_constraint", "")
	if sdkConstraint == "" {
		sdkConstraint = ">=3.0.0 <4.0.0"
	}
	dioVersion := target.OptionString("dio_version", "")
	if dioVersion == "" {
		dioVersion = "^5.7.0"
	}

	var b strings.Builder
	b.WriteString("# This file is auto-generated by goravel-wayfinder. Do not edit manually.\n")
	b.WriteString(fmt.Sprintf("name: %s\n", pkgName))
	b.WriteString(fmt.Sprintf("description: %s\n", description))
	b.WriteString(fmt.Sprintf("version: %s\n", version))
	if repo := strings.TrimSpace(target.PackageRepository); repo != "" {
		b.WriteString(fmt.Sprintf("repository: %s\n", repo))
	}
	if homepage := strings.TrimSpace(target.PackageHomepage); homepage != "" {
		b.WriteString(fmt.Sprintf("homepage: %s\n", homepage))
	}
	if len(target.Publish.Registries) <= 1 {
		if reg := strings.TrimSpace(target.Publish.Registry); reg != "" {
			b.WriteString(fmt.Sprintf("publish_to: %s\n", reg))
		}
	}
	b.WriteString(fmt.Sprintf(`
environment:
  sdk: '%s'

dependencies:
  dio: %s
`, sdkConstraint, dioVersion))
	return b.String()
}

func renderDartPackageBarrel(pkgName string, hasTypes, hasActions, hasRoutes bool) string {
	var b strings.Builder
	b.WriteString(generatedFileHeader)
	b.WriteString(fmt.Sprintf("library %s;\n\n", pkgName))
	b.WriteString("export 'src/wayfinder/wayfinder.dart';\n")
	b.WriteString("export 'src/wayfinder/http_client.dart';\n")
	if hasTypes {
		b.WriteString("export 'src/types/types.dart';\n")
	}
	if hasActions {
		b.WriteString("export 'src/actions/actions.dart';\n")
	}
	if hasRoutes {
		b.WriteString("export 'src/routes/routes.dart';\n")
	}
	return b.String()
}
