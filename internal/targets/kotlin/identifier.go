package kotlin

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

var kotlinReservedWords = map[string]bool{
	"as":        true,
	"break":     true,
	"class":     true,
	"continue":  true,
	"do":        true,
	"else":      true,
	"false":     true,
	"for":       true,
	"fun":       true,
	"if":        true,
	"in":        true,
	"interface": true,
	"is":        true,
	"null":      true,
	"object":    true,
	"package":   true,
	"return":    true,
	"super":     true,
	"this":      true,
	"throw":     true,
	"true":      true,
	"try":       true,
	"typealias": true,
	"typeof":    true,
	"val":       true,
	"var":       true,
	"when":      true,
	"while":     true,
}

func splitWords(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	var words []string
	var cur []rune
	runes := []rune(s)
	for i, r := range runes {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			if len(cur) > 0 {
				words = append(words, string(cur))
				cur = nil
			}
			continue
		}
		if len(cur) > 0 && unicode.IsUpper(r) {
			prev := cur[len(cur)-1]
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
				words = append(words, string(cur))
				cur = nil
			}
		}
		cur = append(cur, r)
	}
	if len(cur) > 0 {
		words = append(words, string(cur))
	}
	return words
}

// toKotlinCamelCase converts an identifier to lowerCamelCase and escapes reserved keywords.
func toKotlinCamelCase(s string) string {
	words := splitWords(s)
	if len(words) == 0 {
		return "value"
	}
	var b strings.Builder
	for i, w := range words {
		lower := strings.ToLower(w)
		if i == 0 {
			b.WriteString(lower)
		} else {
			runes := []rune(lower)
			runes[0] = unicode.ToUpper(runes[0])
			b.WriteString(string(runes))
		}
	}
	res := b.String()
	if res == "" || unicode.IsDigit([]rune(res)[0]) {
		res = "_" + res
	}
	return escapeKotlinIdentifier(res)
}

// toKotlinPascalCase converts an identifier to UpperCamelCase.
func toKotlinPascalCase(s string) string {
	words := splitWords(s)
	if len(words) == 0 {
		return "Value"
	}
	var b strings.Builder
	for _, w := range words {
		runes := []rune(strings.ToLower(w))
		runes[0] = unicode.ToUpper(runes[0])
		b.WriteString(string(runes))
	}
	res := b.String()
	if res == "" || unicode.IsDigit([]rune(res)[0]) {
		res = "T" + res
	}
	return res
}

// toKotlinEnumEntry converts a constant name to UPPER_SNAKE_CASE.
func toKotlinEnumEntry(s string) string {
	words := splitWords(s)
	if len(words) == 0 {
		return "UNKNOWN"
	}
	for i, w := range words {
		words[i] = strings.ToUpper(w)
	}
	res := strings.Join(words, "_")
	if unicode.IsDigit([]rune(res)[0]) {
		res = "V_" + res
	}
	return res
}

// escapeKotlinIdentifier wraps Kotlin hard keywords in backticks.
func escapeKotlinIdentifier(name string) string {
	if kotlinReservedWords[name] {
		return "`" + name + "`"
	}
	return name
}

// sanitizeKotlinPackageSegment converts a directory segment to a valid lowercase Kotlin package segment.
func sanitizeKotlinPackageSegment(seg string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(seg)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	res := strings.Trim(b.String(), "_")
	if res == "" {
		return "pkg"
	}
	if unicode.IsDigit([]rune(res)[0]) {
		res = "p" + res
	}
	if kotlinReservedWords[res] {
		res = res + "pkg"
	}
	return res
}

// deriveKotlinPackage resolves the root Kotlin package namespace from options or modulePrefix.
func deriveKotlinPackage(opts target.TargetOptions, modulePrefix string) string {
	if explicit := opts.OptionString("kotlin_package", ""); explicit != "" {
		return cleanKotlinPackage(explicit)
	}
	if modulePrefix != "" {
		parts := strings.Split(strings.Trim(modulePrefix, "/"), "/")
		var segs []string
		for i, p := range parts {
			if i == 0 && strings.Contains(p, ".") {
				hostParts := strings.Split(p, ".")
				for j := len(hostParts) - 1; j >= 0; j-- {
					segs = append(segs, sanitizeKotlinPackageSegment(hostParts[j]))
				}
			} else {
				segs = append(segs, sanitizeKotlinPackageSegment(p))
			}
		}
		if len(segs) > 0 {
			segs = append(segs, "wayfinder")
			return strings.Join(segs, ".")
		}
	}
	return "com.wayfinder.client"
}

func cleanKotlinPackage(raw string) string {
	parts := strings.Split(raw, ".")
	var clean []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		clean = append(clean, sanitizeKotlinPackageSegment(p))
	}
	if len(clean) == 0 {
		return "com.wayfinder.client"
	}
	return strings.Join(clean, ".")
}

func kotlinPackageToDir(pkg string) string {
	return filepath.Join(strings.Split(pkg, ".")...)
}

func deriveKotlinProjectName(opts target.TargetOptions, outputPath string) string {
	if opts.PackageName != "" {
		return opts.PackageName
	}
	base := filepath.Base(outputPath)
	if base == "" || base == "." || base == "/" || base == "kotlin" {
		return "wayfinder-client"
	}
	return base
}

func escapeKotlinString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, `$`, `\$`)
	return s
}

func renderSettingsGradle(projectName string) string {
	return fmt.Sprintf("rootProject.name = %q\n", projectName)
}

func renderBuildGradle(opts target.TargetOptions, kotlinPkg string) string {
	kotlinVer := opts.OptionString("kotlin_version", "2.0.21")
	retrofitVer := opts.OptionString("retrofit_version", "2.11.0")
	okhttpVer := opts.OptionString("okhttp_version", "4.12.0")
	serializationVer := opts.OptionString("serialization_version", "1.7.3")
	coroutinesVer := opts.OptionString("coroutines_version", "1.9.0")
	version := opts.PackageVersion
	if version == "" {
		version = "0.1.0"
	}

	return fmt.Sprintf(`plugins {
    kotlin("jvm") version %q
    kotlin("plugin.serialization") version %q
}

group = %q
version = %q

repositories {
    mavenCentral()
}

dependencies {
    api("com.squareup.retrofit2:retrofit:%s")
    api("com.squareup.retrofit2:converter-kotlinx-serialization:%s")
    api("com.squareup.okhttp3:okhttp:%s")
    api("org.jetbrains.kotlinx:kotlinx-serialization-json:%s")
    api("org.jetbrains.kotlinx:kotlinx-coroutines-core:%s")
}

kotlin {
    jvmToolchain(17)
}
`, kotlinVer, kotlinVer, kotlinPkg, version, retrofitVer, retrofitVer, okhttpVer, serializationVer, coroutinesVer)
}
