package explorer

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
	"github.com/rusmanplatd/goravel-wayfinder/internal/examples"
	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

// WayfinderExplorerMarker is embedded in generated index.html files so stale
// explorer files can be safely identified and cleaned when with_docs is disabled.
const WayfinderExplorerMarker = "<!-- goravel-wayfinder-explorer -->"

//go:embed template.html
var explorerHTMLTemplate string

// Input holds all metadata and generated files required to build a target's index.html explorer.
type Input struct {
	Target         string
	OutputPath     string
	ModulePrefix   string
	Options        target.TargetOptions
	WithForm       bool
	WithHttp       bool
	SkipActions    bool
	SkipRoutes     bool
	ActionsCount   int
	RoutesCount    int
	TypesCount     int
	SchemasCount   int
	GeneratedFiles []string
	Routes         []*ir.Route
	ScannedPkgs    []*ir.ScannedPackage
}

// Data is the JSON payload embedded inside the generated index.html explorer.
type Data struct {
	Meta   Meta    `json:"meta"`
	Files  []File  `json:"files"`
	Routes []Route `json:"routes"`
}

// Result holds the paths emitted by explorer generation (index.html and any offline runtime files).
type Result struct {
	DocsPath     string
	RuntimeFiles []string
}

// PlaygroundExample represents a pre-seeded example file under playground/examples/.
type PlaygroundExample struct {
	ID          string `json:"id"`
	Path        string `json:"path"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Content     string `json:"content"`
	OfflineSafe bool   `json:"offlineSafe,omitempty"`
}

// Meta carries target and build metadata for the explorer UI.
type Meta struct {
	Target           string              `json:"target"`
	TargetLabel      string              `json:"targetLabel"`
	DefaultLanguage  string              `json:"defaultLanguage"`
	DefaultExtension string              `json:"defaultExtension"`
	StarterContent   string              `json:"starterContent"`
	Examples         []PlaygroundExample `json:"examples,omitempty"`
	Runnable         bool                `json:"runnable"`
	RuntimeFiles     []string            `json:"runtimeFiles,omitempty"`
	GeneratedAt      string              `json:"generatedAt"`
	OutputPath       string              `json:"outputPath"`
	ModulePrefix     string              `json:"modulePrefix"`
	WithForm         bool                `json:"withForm"`
	WithHttp         bool                `json:"withHttp"`
	Counts           Counts              `json:"counts"`
}

// Counts summarizes generated artifact counts.
type Counts struct {
	Files   int `json:"files"`
	Actions int `json:"actions"`
	Routes  int `json:"routes"`
	Types   int `json:"types"`
	Schemas int `json:"schemas"`
}

// Symbol represents an exported/top-level declaration inside a generated file.
type Symbol struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Line int    `json:"line"`
}

// File represents a generated file embedded in the explorer.
type File struct {
	Path     string   `json:"path"`
	Category string   `json:"category"`
	Size     int      `json:"size"`
	Lines    int      `json:"lines"`
	Content  string   `json:"content"`
	Exports  []Symbol `json:"exports"`
}

// RouteParam describes a route path/domain parameter.
type RouteParam struct {
	Name     string `json:"name"`
	Optional bool   `json:"optional,omitempty"`
	Wildcard bool   `json:"wildcard,omitempty"`
	IsDomain bool   `json:"isDomain,omitempty"`
}

// Route describes a normalized Goravel route shown in the explorer's Routes view.
type Route struct {
	Methods      []string     `json:"methods"`
	URL          string       `json:"url"`
	Name         string       `json:"name,omitempty"`
	Handler      string       `json:"handler,omitempty"`
	Domain       string       `json:"domain,omitempty"`
	Params       []RouteParam `json:"params,omitempty"`
	ActionFile   string       `json:"actionFile,omitempty"`
	RouteFile    string       `json:"routeFile,omitempty"`
	RequestType  string       `json:"requestType,omitempty"`
	ResponseType string       `json:"responseType,omitempty"`
}

// Generate builds a self-contained HTML file explorer at <OutputPath>/index.html
// (plus offline runtime sidecar files under <OutputPath>/wayfinder-runtime/ for runnable targets).
func Generate(in Input) (*Result, error) {
	profile := ProfileForTarget(in.Target)
	docsPath := filepath.Join(in.OutputPath, "index.html")
	cleanDocsPath := filepath.Clean(docsPath)

	files := make([]File, 0, len(in.GeneratedFiles))
	fileSet := make(map[string]bool, len(in.GeneratedFiles))

	for _, absOrRel := range in.GeneratedFiles {
		if filepath.Clean(absOrRel) == cleanDocsPath {
			continue
		}
		raw, err := os.ReadFile(absOrRel)
		if err != nil {
			return nil, fmt.Errorf("wayfinder: failed to read generated file %s for explorer: %w", absOrRel, err)
		}

		rel, err := filepath.Rel(in.OutputPath, absOrRel)
		if err != nil {
			rel = absOrRel
		}
		rel = filepath.ToSlash(rel)
		if rel == "index.html" || strings.HasPrefix(rel, runtimeDirName+"/") {
			continue
		}
		fileSet[rel] = true

		content := string(raw)
		lineCount := strings.Count(content, "\n")
		if content != "" && !strings.HasSuffix(content, "\n") {
			lineCount++
		}

		files = append(files, File{
			Path:     rel,
			Category: classifyGeneratedFile(rel),
			Size:     len(raw),
			Lines:    lineCount,
			Content:  content,
			Exports:  extractSymbols(rel, content),
		})
	}

	var runtimeAbsPaths []string
	var runtimeRelPaths []string
	switch profile.Target {
	case contracts.TargetTypeScript:
		rtFiles, rtErr := writeTSOfflineRuntime(in.OutputPath)
		if rtErr != nil {
			return nil, rtErr
		}
		runtimeAbsPaths = append(runtimeAbsPaths, rtFiles...)
	case contracts.TargetGo:
		rtFiles, rtErr := writeGoWasmRuntime(in.OutputPath)
		if rtErr != nil {
			return nil, rtErr
		}
		runtimeAbsPaths = append(runtimeAbsPaths, rtFiles...)
	case contracts.TargetPython, contracts.TargetAiohttp:
		rtFiles, rtErr := writePythonOfflineRuntime(in.OutputPath)
		if rtErr != nil {
			return nil, rtErr
		}
		runtimeAbsPaths = append(runtimeAbsPaths, rtFiles...)
	}
	for _, p := range runtimeAbsPaths {
		if rel, err := filepath.Rel(in.OutputPath, p); err == nil {
			runtimeRelPaths = append(runtimeRelPaths, filepath.ToSlash(rel))
		}
	}

	routes := make([]Route, 0, len(in.Routes))
	for _, r := range in.Routes {
		methods := make([]string, 0, len(r.Methods))
		for _, m := range r.Methods {
			methods = append(methods, strings.ToUpper(m))
		}

		var params []RouteParam
		for _, p := range r.Parameters {
			params = append(params, RouteParam{
				Name:     p.Name,
				Optional: p.Optional,
				Wildcard: p.Wildcard,
				IsDomain: p.IsDomain,
			})
		}

		er := Route{
			Methods:      methods,
			URL:          r.TemplateURL,
			Name:         r.Name,
			Domain:       r.Domain,
			Params:       params,
			RequestType:  formatEndpointTypeRef(r.RequestType),
			ResponseType: formatEndpointTypeRef(r.ResponseType),
		}

		if r.Handler != nil {
			er.Handler = r.Handler.Raw
			if !in.SkipActions {
				er.ActionFile = matchRouteActionFile(profile.Target, r, files, fileSet)
			}
		}

		if r.Name != "" && !in.SkipRoutes {
			er.RouteFile = matchRouteNamedFile(profile.Target, r, files, fileSet)
		}

		routes = append(routes, er)
	}

	exOpts := in.Options
	if exOpts.Target == "" {
		exOpts.Target = profile.Target
	}
	if in.WithForm {
		exOpts.WithForm = true
	}
	if in.WithHttp {
		exOpts.WithHttp = true
	}
	if in.SkipActions {
		exOpts.SkipActions = true
	}
	if in.SkipRoutes {
		exOpts.SkipRoutes = true
	}

	builtExamples := examples.BuildExamples(examples.Input{
		Target:         profile.Target,
		TargetLabel:    profile.Label,
		OutputPath:     in.OutputPath,
		ModulePrefix:   in.ModulePrefix,
		Options:        exOpts,
		Routes:         in.Routes,
		ScannedPkgs:    in.ScannedPkgs,
		GeneratedFiles: in.GeneratedFiles,
		ActionsCount:   in.ActionsCount,
		RoutesCount:    in.RoutesCount,
		TypesCount:     in.TypesCount,
		SchemasCount:   in.SchemasCount,
	})
	pgExamples := make([]PlaygroundExample, 0, len(builtExamples))
	for _, ex := range builtExamples {
		pgExamples = append(pgExamples, PlaygroundExample{
			ID:          ex.ID,
			Path:        ex.Path,
			Title:       ex.Title,
			Description: ex.Description,
			Content:     ex.Code,
			OfflineSafe: ex.RunnableOffline,
		})
	}

	payload := Data{
		Meta: Meta{
			Target:           profile.Target,
			TargetLabel:      profile.Label,
			DefaultLanguage:  profile.DefaultLanguage,
			DefaultExtension: profile.DefaultExtension,
			StarterContent:   profile.StarterContent,
			Examples:         pgExamples,
			Runnable:         profile.Runnable,
			RuntimeFiles:     runtimeRelPaths,
			GeneratedAt:      time.Now().UTC().Format(time.RFC3339),
			OutputPath:       filepath.ToSlash(in.OutputPath),
			ModulePrefix:     in.ModulePrefix,
			WithForm:         in.WithForm,
			WithHttp:         in.WithHttp,
			Counts: Counts{
				Files:   len(files),
				Actions: in.ActionsCount,
				Routes:  in.RoutesCount,
				Types:   in.TypesCount,
				Schemas: in.SchemasCount,
			},
		},
		Files:  files,
		Routes: routes,
	}

	rawJSON, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("wayfinder: failed to marshal explorer data: %w", err)
	}

	// Escape sequences that could terminate or interfere with an inline <script> block.
	safeJSON := strings.ReplaceAll(string(rawJSON), "</", `<\/`)
	safeJSON = strings.ReplaceAll(safeJSON, "<!--", `<\!--`)

	html := strings.Replace(explorerHTMLTemplate, "__WAYFINDER_DATA__", safeJSON, 1)

	if err := target.WriteFileWithDirs(docsPath, html); err != nil {
		return nil, err
	}
	return &Result{
		DocsPath:     docsPath,
		RuntimeFiles: runtimeAbsPaths,
	}, nil
}

// CleanStale removes <outputPath>/index.html and <outputPath>/wayfinder-runtime/
// if they exist and were generated by Wayfinder.
func CleanStale(outputPath string) error {
	if strings.TrimSpace(outputPath) == "" {
		return nil
	}
	docsPath := filepath.Join(outputPath, "index.html")
	if raw, err := os.ReadFile(docsPath); err == nil {
		if strings.Contains(string(raw), WayfinderExplorerMarker) {
			if err := os.Remove(docsPath); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("wayfinder: failed to remove stale explorer %s: %w", docsPath, err)
			}
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("wayfinder: failed to inspect %s: %w", docsPath, err)
	}

	runtimeDir := filepath.Join(outputPath, runtimeDirName)
	markerPath := filepath.Join(runtimeDir, runtimeMarkerFile)
	if _, err := os.Stat(markerPath); err == nil {
		if err := os.RemoveAll(runtimeDir); err != nil {
			return fmt.Errorf("wayfinder: failed to remove stale runtime dir %s: %w", runtimeDir, err)
		}
	}
	return nil
}

func formatEndpointTypeRef(ref *ir.EndpointTypeRef) string {
	if ref == nil || len(ref.Parts) == 0 {
		return ""
	}
	var b strings.Builder
	for _, p := range ref.Parts {
		if p.TypeName != "" {
			b.WriteString(p.TypeName)
		} else {
			b.WriteString(p.Literal)
		}
	}
	return b.String()
}
