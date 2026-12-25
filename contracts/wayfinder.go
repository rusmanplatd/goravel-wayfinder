package contracts

const (
	TargetTypeScript = "ts"
	TargetDart       = "dart"
)

// TargetGenerateOptions configures overrides for a single generation target (e.g. "ts" or "dart").
// Zero/nil values inherit from the top-level GenerateOptions or config/wayfinder.go defaults.
type TargetGenerateOptions struct {
	Path               string
	SkipActions        *bool
	SkipRoutes         *bool
	SkipTypes          *bool
	SkipSchemas        *bool
	WithForm           *bool
	WithHttp           *bool
	WithDocs           *bool
	PackageName        string
	PackageVersion     string
	PackageDescription string
	DioVersion         string
	SdkConstraint      string
}

// GenerateOptions configures a single Wayfinder generation run.
// Zero values fall back to the configured defaults in config/wayfinder.go.
type GenerateOptions struct {
	Path           string
	SkipActions    *bool
	SkipRoutes     *bool
	SkipTypes      *bool
	SkipSchemas    *bool
	WithForm       *bool
	WithHttp       *bool
	WithDocs       *bool
	ModulePrefix   string
	IgnorePrefixes []string
	IgnoreRoutes   []string
	TypePaths      []string
	Targets        []string
	TargetOptions  map[string]TargetGenerateOptions
}

// TargetResult summarizes the files produced for a single target.
type TargetResult struct {
	Target         string
	OutputPath     string
	ActionsCount   int
	RoutesCount    int
	TypesCount     int
	SchemasCount   int
	DocsPath       string
	GeneratedFiles []string
}

// GenerateResult summarizes the files produced by a Wayfinder generation run.
// For backward compatibility, top-level fields reflect the primary target.
type GenerateResult struct {
	OutputPath     string
	ActionsCount   int
	RoutesCount    int
	TypesCount     int
	SchemasCount   int
	DocsPath       string
	GeneratedFiles []string
	Targets        map[string]*TargetResult
}

// Wayfinder generates route and controller action helpers from Goravel routes.
type Wayfinder interface {
	Generate(opts ...GenerateOptions) (*GenerateResult, error)
}
