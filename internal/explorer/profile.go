package explorer

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
)

// TargetProfile describes target-specific metadata for the explorer UI and symbol indexing.
type TargetProfile struct {
	Target           string
	Label            string
	DefaultLanguage  string
	DefaultExtension string
	StarterContent   string
	Runnable         bool
}

// ProfileForTarget returns the explorer profile for a canonical Wayfinder target name.
func ProfileForTarget(targetName string) TargetProfile {
	switch strings.ToLower(strings.TrimSpace(targetName)) {
	case contracts.TargetTypeScript, "":
		return TargetProfile{
			Target:           contracts.TargetTypeScript,
			Label:            "TypeScript",
			DefaultLanguage:  "typescript",
			DefaultExtension: "ts",
			StarterContent:   "// Playground scratchpad (saved locally in your browser)\n// Press Ctrl+Enter (or click Run) to execute directly in the browser.\n// Try importing from '../actions/...', '../routes/...', or '../types/...'\n\nfunction main(): void {\n  const message: string = 'Hello from Wayfinder TypeScript Playground!';\n  console.log(message);\n  console.log('1 + 2 =', 1 + 2);\n}\n\nmain();\n",
			Runnable:         true,
		}
	case contracts.TargetDart:
		return TargetProfile{
			Target:           contracts.TargetDart,
			Label:            "Dart / Dio",
			DefaultLanguage:  "dart",
			DefaultExtension: "dart",
			StarterContent:   "// Playground scratchpad (saved locally in your browser)\n\nvoid main() {\n  print('Wayfinder Dart Playground');\n}\n",
		}
	case contracts.TargetGo, "golang":
		return TargetProfile{
			Target:           contracts.TargetGo,
			Label:            "Go / net/http",
			DefaultLanguage:  "go",
			DefaultExtension: "go",
			StarterContent:   "// Playground scratchpad (saved locally in your browser)\n// Press Ctrl+Enter (or click Run) to execute offline via Go WASM (yaegi).\npackage main\n\nimport \"fmt\"\n\nfunc main() {\n\tmessage := \"Hello from Wayfinder Go WASM Playground!\"\n\tfmt.Println(message)\n\tfmt.Println(\"1 + 2 =\", 1+2)\n}\n",
			Runnable:         true,
		}
	case contracts.TargetKotlin:
		return TargetProfile{
			Target:           contracts.TargetKotlin,
			Label:            "Kotlin / Retrofit",
			DefaultLanguage:  "kotlin",
			DefaultExtension: "kt",
			StarterContent:   "// Playground scratchpad (saved locally in your browser)\n\nfun example(): String = \"Wayfinder Kotlin Playground\"\n",
		}
	case contracts.TargetKtor, "kotlin-ktor":
		return TargetProfile{
			Target:           contracts.TargetKtor,
			Label:            "Kotlin / Ktor",
			DefaultLanguage:  "kotlin",
			DefaultExtension: "kt",
			StarterContent:   "// Playground scratchpad (saved locally in your browser)\n\nfun example(): String = \"Wayfinder Ktor Playground\"\n",
		}
	case contracts.TargetSwift:
		return TargetProfile{
			Target:           contracts.TargetSwift,
			Label:            "Swift / URLSession",
			DefaultLanguage:  "swift",
			DefaultExtension: "swift",
			StarterContent:   "// Playground scratchpad (saved locally in your browser)\n\nfunc example() -> String {\n    return \"Wayfinder Swift Playground\"\n}\n",
		}
	case contracts.TargetAlamofire, "swift-alamofire":
		return TargetProfile{
			Target:           contracts.TargetAlamofire,
			Label:            "Swift / Alamofire",
			DefaultLanguage:  "swift",
			DefaultExtension: "swift",
			StarterContent:   "// Playground scratchpad (saved locally in your browser)\n\nfunc example() -> String {\n    return \"Wayfinder Alamofire Playground\"\n}\n",
		}
	case contracts.TargetJava, "apache-httpclient":
		return TargetProfile{
			Target:           contracts.TargetJava,
			Label:            "Java / Apache HttpClient",
			DefaultLanguage:  "java",
			DefaultExtension: "java",
			StarterContent:   "// Playground scratchpad (saved locally in your browser)\n\npublic class Scratch {\n    public static String example() {\n        return \"Wayfinder Java Playground\";\n    }\n}\n",
		}
	case contracts.TargetSpring, "spring-restclient":
		return TargetProfile{
			Target:           contracts.TargetSpring,
			Label:            "Java / Spring RestClient",
			DefaultLanguage:  "java",
			DefaultExtension: "java",
			StarterContent:   "// Playground scratchpad (saved locally in your browser)\n\npublic class Scratch {\n    public static String example() {\n        return \"Wayfinder Spring Playground\";\n    }\n}\n",
		}
	case contracts.TargetPython, "requests", "python-requests":
		return TargetProfile{
			Target:           contracts.TargetPython,
			Label:            "Python / requests",
			DefaultLanguage:  "python",
			DefaultExtension: "py",
			StarterContent:   "# Playground scratchpad (saved locally in your browser)\n# Press Ctrl+Enter (or click Run) to execute offline via Python WASM (Pyodide).\n\nmessage = \"Hello from Wayfinder Python (requests) Playground!\"\nprint(message)\nprint(\"1 + 2 =\", 1 + 2)\n",
			Runnable:         true,
		}
	case contracts.TargetAiohttp, "python-aiohttp":
		return TargetProfile{
			Target:           contracts.TargetAiohttp,
			Label:            "Python / aiohttp",
			DefaultLanguage:  "python",
			DefaultExtension: "py",
			StarterContent:   "# Playground scratchpad (saved locally in your browser)\n# Press Ctrl+Enter (or click Run) to execute offline via Python WASM (Pyodide).\n# Top-level await is supported.\n\nasync def main() -> None:\n    message = \"Hello from Wayfinder Python (aiohttp) Playground!\"\n    print(message)\n    print(\"1 + 2 =\", 1 + 2)\n\nawait main()\n",
			Runnable:         true,
		}
	default:
		name := strings.TrimSpace(targetName)
		if name == "" {
			name = contracts.TargetTypeScript
		}
		return TargetProfile{
			Target:           name,
			Label:            strings.ToUpper(name[:1]) + name[1:],
			DefaultLanguage:  "plaintext",
			DefaultExtension: "txt",
			StarterContent:   "// Playground scratchpad (saved locally in your browser)\n",
		}
	}
}

func classifyGeneratedFile(relPath string) string {
	norm := strings.ToLower(filepath.ToSlash(relPath))
	base := filepath.Base(norm)

	switch base {
	case "pubspec.yaml", "go.mod", "package.swift", "build.gradle.kts", "settings.gradle.kts", "tsconfig.json", "package.json", "pyproject.toml", "py.typed":
		return "runtime"
	}

	switch {
	case strings.HasPrefix(norm, "schemas/") || strings.Contains(norm, "/schemas/"):
		return "schemas"
	case strings.HasPrefix(norm, "actions/") || strings.Contains(norm, "/actions/"):
		return "actions"
	case strings.HasPrefix(norm, "routes/") || strings.Contains(norm, "/routes/"):
		return "routes"
	case strings.HasPrefix(norm, "types/") || strings.Contains(norm, "/types/") ||
		strings.HasPrefix(norm, "models/") || strings.Contains(norm, "/models/"):
		return "types"
	case strings.HasPrefix(norm, "wayfinder/") || strings.Contains(norm, "/wayfinder/") ||
		strings.HasPrefix(norm, "runtime/") || strings.Contains(norm, "/runtime/"):
		return "runtime"
	default:
		return "other"
	}
}

var (
	tsExportRegex   = regexp.MustCompile(`^export\s+(?:declare\s+)?(?:async\s+)?(const|function|interface|type|enum|class)\s+([A-Za-z_$][A-Za-z0-9_$]*)`)
	dartDeclRegex   = regexp.MustCompile(`^(?:abstract\s+|sealed\s+|base\s+|final\s+|interface\s+)*(class|enum|typedef|mixin|extension)\s+([A-Za-z_][A-Za-z0-9_]*)`)
	dartConstRegex  = regexp.MustCompile(`^(?:final|const)\s+(?:[A-Za-z0-9_<>?,\s]+\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=`)
	goTypeRegex     = regexp.MustCompile(`^type\s+([A-Z][A-Za-z0-9_]*)\s+(struct|interface|\S+)`)
	goFuncRegex     = regexp.MustCompile(`^func\s+(?:\([^)]+\)\s+)?([A-Z][A-Za-z0-9_]*)\s*[\[(]`)
	goConstVarRegex = regexp.MustCompile(`^(const|var)\s+([A-Z][A-Za-z0-9_]*)\b`)
	kotlinDeclRegex = regexp.MustCompile(`^(?:(?:public|internal|open|sealed|abstract|data|enum|annotation|value|inline|suspend)\s+)*(class|interface|object|typealias|fun)\s+([A-Za-z_][A-Za-z0-9_]*)`)
	swiftDeclRegex  = regexp.MustCompile(`^(?:(?:public|open|internal|final|indirect|nonisolated|static)\s+)*(struct|class|enum|protocol|actor|typealias|func)\s+([A-Za-z_][A-Za-z0-9_]*)`)
	javaDeclRegex   = regexp.MustCompile(`^(?:(?:public|protected|abstract|final|static|sealed|non-sealed)\s+)*(class|interface|enum|record)\s+([A-Za-z_][A-Za-z0-9_]*)`)
	pyClassRegex    = regexp.MustCompile(`^class\s+([A-Za-z_][A-Za-z0-9_]*)\s*(?:\(([^)]*)\))?\s*:`)
	pyDefRegex      = regexp.MustCompile(`^(?:async\s+)?def\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
)

func extractSymbols(relPath, content string) []Symbol {
	ext := strings.ToLower(filepath.Ext(relPath))
	switch ext {
	case ".ts", ".tsx", ".js", ".jsx", ".mts", ".cts":
		return extractTSSymbols(content)
	case ".dart":
		return extractDartSymbols(content)
	case ".go":
		return extractGoSymbols(content)
	case ".kt", ".kts":
		return extractKotlinSymbols(content)
	case ".swift":
		return extractSwiftSymbols(content)
	case ".java":
		return extractJavaSymbols(content)
	case ".py":
		return extractPythonSymbols(content)
	default:
		return nil
	}
}

func extractTSSymbols(content string) []Symbol {
	var symbols []Symbol
	for i, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if m := tsExportRegex.FindStringSubmatch(trimmed); len(m) == 3 {
			symbols = append(symbols, Symbol{Kind: m[1], Name: m[2], Line: i + 1})
		}
	}
	return symbols
}

func extractDartSymbols(content string) []Symbol {
	var symbols []Symbol
	for i, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if m := dartDeclRegex.FindStringSubmatch(trimmed); len(m) == 3 {
			kind := m[1]
			if kind == "typedef" {
				kind = "type"
			}
			symbols = append(symbols, Symbol{Kind: kind, Name: m[2], Line: i + 1})
			continue
		}
		if m := dartConstRegex.FindStringSubmatch(trimmed); len(m) == 2 {
			symbols = append(symbols, Symbol{Kind: "const", Name: m[1], Line: i + 1})
		}
	}
	return symbols
}

func extractGoSymbols(content string) []Symbol {
	var symbols []Symbol
	for i, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if m := goTypeRegex.FindStringSubmatch(trimmed); len(m) == 3 {
			kind := "type"
			if m[2] == "interface" {
				kind = "interface"
			} else if m[2] == "struct" {
				kind = "class"
			}
			symbols = append(symbols, Symbol{Kind: kind, Name: m[1], Line: i + 1})
			continue
		}
		if m := goFuncRegex.FindStringSubmatch(trimmed); len(m) == 2 {
			symbols = append(symbols, Symbol{Kind: "function", Name: m[1], Line: i + 1})
			continue
		}
		if m := goConstVarRegex.FindStringSubmatch(trimmed); len(m) == 3 {
			symbols = append(symbols, Symbol{Kind: "const", Name: m[2], Line: i + 1})
		}
	}
	return symbols
}

func extractKotlinSymbols(content string) []Symbol {
	var symbols []Symbol
	for i, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if m := kotlinDeclRegex.FindStringSubmatch(trimmed); len(m) == 3 {
			kind := m[1]
			switch kind {
			case "fun":
				kind = "function"
			case "typealias":
				kind = "type"
			case "object":
				kind = "class"
			}
			if strings.Contains(trimmed, "enum class ") {
				kind = "enum"
			}
			symbols = append(symbols, Symbol{Kind: kind, Name: m[2], Line: i + 1})
		}
	}
	return symbols
}

func extractSwiftSymbols(content string) []Symbol {
	var symbols []Symbol
	for i, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if m := swiftDeclRegex.FindStringSubmatch(trimmed); len(m) == 3 {
			kind := m[1]
			switch kind {
			case "struct", "actor":
				kind = "class"
			case "protocol":
				kind = "interface"
			case "typealias":
				kind = "type"
			case "func":
				kind = "function"
			}
			symbols = append(symbols, Symbol{Kind: kind, Name: m[2], Line: i + 1})
		}
	}
	return symbols
}

func extractJavaSymbols(content string) []Symbol {
	var symbols []Symbol
	for i, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if m := javaDeclRegex.FindStringSubmatch(trimmed); len(m) == 3 {
			kind := m[1]
			if kind == "record" {
				kind = "class"
			}
			symbols = append(symbols, Symbol{Kind: kind, Name: m[2], Line: i + 1})
		}
	}
	return symbols
}

func extractPythonSymbols(content string) []Symbol {
	var symbols []Symbol
	for i, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if m := pyClassRegex.FindStringSubmatch(trimmed); len(m) >= 2 {
			kind := "class"
			if len(m) >= 3 && strings.Contains(m[2], "Enum") {
				kind = "enum"
			}
			symbols = append(symbols, Symbol{Kind: kind, Name: m[1], Line: i + 1})
			continue
		}
		if m := pyDefRegex.FindStringSubmatch(trimmed); len(m) == 2 {
			if !strings.HasPrefix(m[1], "_") {
				symbols = append(symbols, Symbol{Kind: "function", Name: m[1], Line: i + 1})
			}
		}
	}
	return symbols
}

func matchRouteActionFile(targetName string, r *ir.Route, files []File, fileSet map[string]bool) string {
	if r == nil || r.Handler == nil {
		return ""
	}
	if targetName == contracts.TargetTypeScript {
		if candidate := tsRouteActionFilePath(r); fileSet[candidate] {
			return candidate
		}
	}
	ctrl := strings.ToLower(strings.TrimSpace(r.Handler.Controller))
	if ctrl == "" {
		return ""
	}
	ctrlNorm := normalizeToken(ctrl)
	for _, f := range files {
		if f.Category != "actions" {
			continue
		}
		base := strings.TrimSuffix(filepath.Base(f.Path), filepath.Ext(f.Path))
		baseNorm := normalizeToken(base)
		if baseNorm == ctrlNorm || strings.HasPrefix(baseNorm, ctrlNorm) {
			return f.Path
		}
	}
	return ""
}

func matchRouteNamedFile(targetName string, r *ir.Route, files []File, fileSet map[string]bool) string {
	if r == nil || r.Name == "" {
		return ""
	}
	if targetName == contracts.TargetTypeScript {
		if candidate := tsRouteNamedFilePath(r); fileSet[candidate] {
			return candidate
		}
	}
	parts := strings.Split(r.Name, ".")
	if len(parts) == 0 {
		return ""
	}
	prefixNorm := normalizeToken(parts[0])
	if prefixNorm == "" {
		return ""
	}
	for _, f := range files {
		if f.Category != "routes" {
			continue
		}
		base := strings.TrimSuffix(filepath.Base(f.Path), filepath.Ext(f.Path))
		if normalizeToken(base) == prefixNorm || strings.Contains(normalizeToken(f.Path), prefixNorm) {
			return f.Path
		}
	}
	return ""
}

func normalizeToken(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func tsRouteActionFilePath(r *ir.Route) string {
	if r == nil || r.Handler == nil {
		return ""
	}
	parts := []string{"actions"}
	if r.Handler.PackagePath != "" {
		for _, seg := range strings.Split(r.Handler.PackagePath, "/") {
			seg = strings.TrimSpace(seg)
			if seg != "" {
				parts = append(parts, seg)
			}
		}
	}
	if r.Handler.Controller != "" {
		parts = append(parts, r.Handler.Controller+".ts")
	} else {
		parts = append(parts, "index.ts")
	}
	return strings.Join(parts, "/")
}

func tsRouteNamedFilePath(r *ir.Route) string {
	if r == nil || r.Name == "" {
		return ""
	}
	var cleanParts []string
	for _, p := range strings.Split(r.Name, ".") {
		p = strings.TrimSpace(p)
		if p != "" {
			cleanParts = append(cleanParts, p)
		}
	}
	if len(cleanParts) == 0 {
		return ""
	}
	parts := []string{"routes"}
	for i := 0; i < len(cleanParts)-1; i++ {
		parts = append(parts, ir.SanitizeDirSegment(cleanParts[i]))
	}
	parts = append(parts, "index.ts")
	return strings.Join(parts, "/")
}
