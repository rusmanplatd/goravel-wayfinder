package contracts

const (
	TargetTypeScript = "ts"
	TargetDart       = "dart"
	TargetKotlin     = "kotlin"
	TargetKtor       = "ktor"
	TargetGo         = "go"
	TargetSwift      = "swift"
	TargetAlamofire  = "alamofire"
	TargetJava       = "java"
	TargetSpring     = "spring"
	TargetPython     = "python"
	TargetAiohttp    = "aiohttp"
)

// PublishConfig holds per-target registry publishing settings.
// Credentials are referenced by environment variable name, never raw secrets.
type PublishConfig struct {
	Registry    string
	Repository  string
	Branch      string
	Tag         string
	TagPrefix   string
	Access      string
	Tool        string
	TokenEnv    string
	UsernameEnv string
	PasswordEnv string
	Scope       string
	ExtraArgs   []string
	Registries  map[string]PublishConfig
}

// TargetGenerateOptions configures overrides for a single generation target
// (e.g. "ts", "dart", "kotlin", "go", "swift").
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
	PackageLicense     string
	PackageAuthor      string
	PackageRepository  string
	PackageHomepage    string
	Publish            PublishConfig
	// Options holds language-specific settings (e.g. "dio_version", "sdk_constraint",
	// "kotlin_package", "retrofit_version", "module_path", "go_version", "swift_tools_version").
	Options map[string]any
}

// GenerateOptions configures a single Wayfinder generation run.
// Zero values fall back to the configured defaults in config/wayfinder.go.
type GenerateOptions struct {
	Path              string
	SkipActions       *bool
	SkipRoutes        *bool
	SkipTypes         *bool
	SkipSchemas       *bool
	WithForm          *bool
	WithHttp          *bool
	WithDocs          *bool
	ModulePrefix      string
	IgnorePrefixes    []string
	IgnoreRoutes      []string
	TypePaths         []string
	PackageVersion    string
	PackageLicense    string
	PackageAuthor     string
	PackageRepository string
	PackageHomepage   string
	Targets           []string
	TargetOptions     map[string]TargetGenerateOptions
}

// PublishOptions configures a Wayfinder publish run.
type PublishOptions struct {
	Targets       []string
	Version       string
	Registry      string
	Registries    []string
	Tag           string
	Access        string
	DryRun        bool
	GenerateFirst bool
	SkipBuild     bool
	TargetOptions map[string]TargetGenerateOptions
}

// PublishRegistryResult summarizes the publish outcome for one registry of a target.
type PublishRegistryResult struct {
	Name     string
	Registry string
	DryRun   bool
	Warnings []string
	Logs     string
	Error    string
}

// PublishTargetResult summarizes the publish outcome for a single target.
type PublishTargetResult struct {
	Target      string
	PackageName string
	Version     string
	Registry    string
	OutputPath  string
	DryRun      bool
	Artifacts   []string
	Warnings    []string
	Logs        string
	Registries  []*PublishRegistryResult
}

// PublishResult summarizes the outcome of a Wayfinder.Publish run.
type PublishResult struct {
	DryRun  bool
	Targets map[string]*PublishTargetResult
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
// Top-level fields reflect the primary target.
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

// Wayfinder generates and publishes route and controller action helpers from Goravel routes.
type Wayfinder interface {
	Generate(opts ...GenerateOptions) (*GenerateResult, error)
	Publish(opts ...PublishOptions) (*PublishResult, error)
}
