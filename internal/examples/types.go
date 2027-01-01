package examples

import (
	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

// Input carries all metadata needed to build dynamic examples and a target's README.md.
type Input struct {
	Target         string
	TargetLabel    string
	OutputPath     string
	ModulePrefix   string
	Options        target.TargetOptions
	Routes         []*ir.Route
	ScannedPkgs    []*ir.ScannedPackage
	GeneratedFiles []string
	ActionsCount   int
	RoutesCount    int
	TypesCount     int
	SchemasCount   int
}

// Example represents a single dynamic usage example shared by README.md and the Explorer Playground.
type Example struct {
	ID              string `json:"id"`
	Path            string `json:"path"`
	Filename        string `json:"filename"`
	Title           string `json:"title"`
	Description     string `json:"description"`
	Language        string `json:"language"`
	Code            string `json:"code"`
	RunnableOffline bool   `json:"runnableOffline,omitempty"`
}

// SampleRoute holds a selected route (real or synthesized fallback) for example rendering.
type SampleRoute struct {
	Route        *ir.Route
	IsFallback   bool
	Method       string
	TemplateURL  string
	SampleURL    string
	Name         string
	Controller   string
	ActionMethod string
	PackagePath  string
	Params       []SampleParam
	RequestType  string
	ResponseType string
}

// SampleParam represents a concrete example value for a route parameter.
type SampleParam struct {
	Name        string
	SampleValue string
	IsNumeric   bool
	Optional    bool
}

// SampleContext holds deterministically selected representative routes and types for a project.
type SampleContext struct {
	HasRealRoutes bool
	List          SampleRoute
	Detail        SampleRoute
	Create        SampleRoute
	Update        SampleRoute
	Delete        SampleRoute
	Named         SampleRoute
	SampleModel   string
	SampleRequest string
	ActionFiles   []string
	RouteFiles    []string
	TypeFiles     []string
	SchemaFiles   []string
}
