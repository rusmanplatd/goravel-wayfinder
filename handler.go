package wayfinder

import (
	"bufio"
	"os"
	"regexp"
	"strings"
)

// ParsedHandler represents a parsed Go HTTP handler suitable for Wayfinder actions generation.
type ParsedHandler struct {
	// Raw is the cleaned Go handler name (without "-fm").
	Raw string
	// PackagePath is the relative directory path under actions/ (e.g. "app/http/controllers").
	PackagePath string
	// Controller is the struct name if the handler is a method on a controller (e.g. "PostController").
	// Empty for package-level functions.
	Controller string
	// Method is the JS/TS function name (camelCase and reserved-word-safe, e.g. "show", "deleteMethod").
	Method string
	// OriginalMethod is the original Go method/function name (e.g. "Show", "Delete").
	OriginalMethod string
}

var anonymousFuncRegex = regexp.MustCompile(`\.func\d+(\.\d+)*$`)

// ParseHandler parses a Go runtime handler string (from contractshttp.Info.Handler).
// Returns nil if the handler is empty, a closure/anonymous function, or cannot be mapped to an action.
//
// Supported forms:
//   - "goravel/app/http/controllers.(*PostController).Show-fm"
//   - "goravel/app/http/controllers.PostController.Show-fm"
//   - "github.com/acme/app/app/http/controllers.(*PostController).Show"
//   - "goravel/app/http/controllers.HealthCheck"
func ParseHandler(raw, modulePrefix string) *ParsedHandler {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return nil
	}

	cleaned = strings.TrimSuffix(cleaned, "-fm")

	// Skip anonymous / closure handlers (e.g. "goravel/routes.Web.func1").
	if anonymousFuncRegex.MatchString(cleaned) || strings.Contains(cleaned, ".func") {
		return nil
	}

	// Separate package path (everything up to the last '/') from the symbol part.
	var pkgDir, symbolPart string
	if lastSlash := strings.LastIndex(cleaned, "/"); lastSlash >= 0 {
		pkgDir = cleaned[:lastSlash]
		symbolPart = cleaned[lastSlash+1:]
	} else {
		symbolPart = cleaned
	}

	// symbolPart looks like:
	//   "controllers.(*PostController).Show"
	//   "controllers.PostController.Show"
	//   "controllers.HealthCheck"
	dotIdx := strings.Index(symbolPart, ".")
	if dotIdx < 0 {
		return nil
	}

	pkgName := symbolPart[:dotIdx]
	rest := symbolPart[dotIdx+1:]
	if rest == "" {
		return nil
	}

	fullPkg := pkgName
	if pkgDir != "" {
		fullPkg = pkgDir + "/" + pkgName
	}

	relPkg := stripModulePrefix(fullPkg, modulePrefix)

	// Parse controller + method vs package-level function.
	var controller, origMethod string
	if strings.HasPrefix(rest, "(") {
		// Pointer or value receiver syntax: "(*PostController).Show"
		closeIdx := strings.Index(rest, ").")
		if closeIdx < 0 {
			return nil
		}
		controller = strings.TrimPrefix(rest[1:closeIdx], "*")
		origMethod = rest[closeIdx+2:]
	} else if subDot := strings.Index(rest, "."); subDot >= 0 {
		// Value receiver without parens: "PostController.Show"
		controller = rest[:subDot]
		origMethod = rest[subDot+1:]
	} else {
		// Package-level function: "HealthCheck"
		origMethod = rest
	}

	if origMethod == "" {
		return nil
	}

	// Handle generic type brackets in controller name if any (e.g. "Controller[T]" -> "Controller").
	if bracketIdx := strings.Index(controller, "["); bracketIdx >= 0 {
		controller = controller[:bracketIdx]
	}

	return &ParsedHandler{
		Raw:            cleaned,
		PackagePath:    relPkg,
		Controller:     controller,
		Method:         SanitizeIdentifier(origMethod),
		OriginalMethod: origMethod,
	}
}

func stripModulePrefix(pkgPath, modulePrefix string) string {
	prefix := strings.Trim(strings.TrimSpace(modulePrefix), "/")
	if prefix == "" {
		return pkgPath
	}
	if pkgPath == prefix {
		return ""
	}
	if strings.HasPrefix(pkgPath, prefix+"/") {
		return strings.TrimPrefix(pkgPath, prefix+"/")
	}
	return pkgPath
}

// DetectModulePrefix reads the module path from go.mod in the current working directory.
// Returns an empty string if go.mod cannot be read.
func DetectModulePrefix() string {
	return detectModulePrefixFromFile("go.mod")
}

func detectModulePrefixFromFile(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "module ") {
			mod := strings.TrimSpace(strings.TrimPrefix(line, "module "))
			mod = strings.Trim(mod, `"`)
			return mod
		}
	}
	return ""
}
