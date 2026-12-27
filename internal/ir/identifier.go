package ir

import (
	"strings"
	"unicode"
)

var jsReservedWords = map[string]bool{
	"arguments":  true,
	"await":      true,
	"break":      true,
	"case":       true,
	"catch":      true,
	"class":      true,
	"const":      true,
	"continue":   true,
	"debugger":   true,
	"default":    true,
	"delete":     true,
	"do":         true,
	"else":       true,
	"enum":       true,
	"eval":       true,
	"export":     true,
	"extends":    true,
	"false":      true,
	"finally":    true,
	"for":        true,
	"function":   true,
	"if":         true,
	"implements": true,
	"import":     true,
	"in":         true,
	"instanceof": true,
	"interface":  true,
	"let":        true,
	"new":        true,
	"null":       true,
	"package":    true,
	"private":    true,
	"protected":  true,
	"public":     true,
	"return":     true,
	"static":     true,
	"super":      true,
	"switch":     true,
	"this":       true,
	"throw":      true,
	"true":       true,
	"try":        true,
	"typeof":     true,
	"var":        true,
	"void":       true,
	"while":      true,
	"with":       true,
	"yield":      true,
}

// ToCamelCase converts a Go identifier or hyphen/underscore-delimited segment to camelCase.
// Examples:
//   - "Show" -> "show"
//   - "GetUser" -> "getUser"
//   - "HTTPHandler" -> "httpHandler"
//   - "UserID" -> "userID"
//   - "ID" -> "id"
//   - "user-profile" -> "userProfile"
//   - "user_profile" -> "userProfile"
func ToCamelCase(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}

	// If the string contains separators (-, _, space, etc.), split and camel-join.
	if strings.ContainsAny(s, "-_ .") {
		parts := strings.FieldsFunc(s, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		})
		if len(parts) == 0 {
			return ""
		}
		var b strings.Builder
		for i, part := range parts {
			if i == 0 {
				b.WriteString(lowerLeadingAcronym(part))
			} else {
				runes := []rune(part)
				runes[0] = unicode.ToUpper(runes[0])
				b.WriteString(string(runes))
			}
		}
		return b.String()
	}

	return lowerLeadingAcronym(s)
}

func lowerLeadingAcronym(s string) string {
	runes := []rune(s)
	if len(runes) == 0 {
		return ""
	}
	if !unicode.IsUpper(runes[0]) {
		return s
	}

	// Count leading uppercase runes.
	upperCount := 0
	for upperCount < len(runes) && unicode.IsUpper(runes[upperCount]) {
		upperCount++
	}

	// All uppercase (e.g. "ID", "API") -> all lowercase ("id", "api").
	if upperCount == len(runes) {
		return strings.ToLower(s)
	}

	// Multiple leading uppercase followed by lowercase (e.g. "HTTPHandler" -> "httpHandler").
	if upperCount > 1 {
		for i := 0; i < upperCount-1; i++ {
			runes[i] = unicode.ToLower(runes[i])
		}
		return string(runes)
	}

	// Single leading uppercase (e.g. "Show" -> "show", "UserID" -> "userID").
	runes[0] = unicode.ToLower(runes[0])
	return string(runes)
}

// SanitizeIdentifier converts a raw string into a valid, non-reserved JS/TS identifier.
func SanitizeIdentifier(name string) string {
	ident := ToCamelCase(name)
	if ident == "" {
		return "_"
	}

	var b strings.Builder
	for i, r := range ident {
		if i == 0 && unicode.IsDigit(r) {
			b.WriteRune('_')
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$' {
			b.WriteRune(r)
		}
	}

	result := b.String()
	if result == "" {
		return "_"
	}

	return EscapeReserved(result)
}

// EscapeReserved appends "Method" if name is a JavaScript/TypeScript reserved word.
func EscapeReserved(name string) string {
	if jsReservedWords[name] {
		return name + "Method"
	}
	return name
}

// SanitizeParamName converts a route parameter name into a valid JS/TS property/variable name.
func SanitizeParamName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "param"
	}
	var b strings.Builder
	for i, r := range name {
		if i == 0 && unicode.IsDigit(r) {
			b.WriteRune('_')
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	return b.String()
}

// SanitizeDirSegment normalizes a route or package segment for use as a directory name.
func SanitizeDirSegment(seg string) string {
	seg = strings.TrimSpace(seg)
	seg = strings.ReplaceAll(seg, "/", "_")
	seg = strings.ReplaceAll(seg, `\`, "_")
	if seg == "" || seg == "." || seg == ".." {
		return "_"
	}
	return seg
}

// EscapeTSString escapes backslashes and single quotes for single-quoted JS/TS strings.
func EscapeTSString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `'`, `\'`)
	return s
}

// DedupeSorted returns a deduplicated, sorted copy of vals.
func DedupeSorted(vals []string) []string {
	if len(vals) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(vals))
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	// Insertion/sort without extra import: we import sort in scanner.go, or just sort here.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}
