package contracts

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
}

// GenerateResult summarizes the files produced by a Wayfinder generation run.
type GenerateResult struct {
	OutputPath     string
	ActionsCount   int
	RoutesCount    int
	TypesCount     int
	SchemasCount   int
	DocsPath       string
	GeneratedFiles []string
}

// Wayfinder generates TypeScript route and controller action helpers from Goravel routes.
type Wayfinder interface {
	Generate(opts ...GenerateOptions) (*GenerateResult, error)
}
