package target

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
)

// SharedContext carries the shared route normalization and Go AST scan outputs
// computed once per Wayfinder.Generate call and reused across all enabled targets.
type SharedContext struct {
	RootDir        string
	ModulePrefix   string
	IgnorePrefixes []string
	IgnoreRoutes   []string
	TypePaths      []string
	Routes         []*ir.Route
	ScannedPkgs    []*ir.ScannedPackage
	PkgsByImport   map[string]*ir.ScannedPackage
}

// TargetOptions holds resolved generation and publishing options for a single target run.
type TargetOptions struct {
	Target             string
	Path               string
	SkipActions        bool
	SkipRoutes         bool
	SkipTypes          bool
	SkipSchemas        bool
	WithForm           bool
	WithHttp           bool
	WithDocs           bool
	PackageName        string
	PackageVersion     string
	PackageDescription string
	PackageLicense     string
	PackageAuthor      string
	PackageRepository  string
	PackageHomepage    string
	Publish            contracts.PublishConfig
	Options            map[string]any
}

// OptionString returns a trimmed string value from TargetOptions.Options, or fallback when absent/empty.
func (o TargetOptions) OptionString(key, fallback string) string {
	if o.Options == nil {
		return fallback
	}
	if v, ok := o.Options[key].(string); ok {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return fallback
}

// OptionBool returns a boolean value from TargetOptions.Options, or fallback when absent.
func (o TargetOptions) OptionBool(key string, fallback bool) bool {
	if o.Options == nil {
		return fallback
	}
	if v, ok := o.Options[key].(bool); ok {
		return v
	}
	return fallback
}

// Generator is implemented by each language target (TypeScript, Dart, Kotlin, Go, Swift, ...).
type Generator interface {
	// Name returns the canonical target identifier (e.g. "ts", "dart", "kotlin", "go", "swift").
	Name() string
	// Aliases returns optional alternate names accepted for this target (e.g. ["golang"]).
	Aliases() []string
	// DefaultPath returns the default output directory (e.g. "resources/wayfinder/kotlin").
	DefaultPath() string
	// Generate emits all target files and returns a TargetResult summary.
	Generate(shared *SharedContext, opts TargetOptions) (*contracts.TargetResult, error)
}

// WriteFileWithDirs ensures parent directories exist and writes content to path.
func WriteFileWithDirs(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("wayfinder: failed to create directory for %s: %w", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return fmt.Errorf("wayfinder: failed to write %s: %w", path, err)
	}
	return nil
}

// CleanManagedDirs removes each directory in dirs (ignoring non-existent paths).
func CleanManagedDirs(dirs ...string) error {
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		if err := os.RemoveAll(dir); err != nil {
			return fmt.Errorf("wayfinder: failed to clean %s: %w", dir, err)
		}
	}
	return nil
}
