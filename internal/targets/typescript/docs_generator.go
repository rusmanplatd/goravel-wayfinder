package typescript

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

type explorerInput struct {
	OutputPath     string
	WayfinderDir   string
	ModulePrefix   string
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
}

type explorerData struct {
	Meta   explorerMeta    `json:"meta"`
	Files  []explorerFile  `json:"files"`
	Routes []explorerRoute `json:"routes"`
}

type explorerMeta struct {
	GeneratedAt  string         `json:"generatedAt"`
	OutputPath   string         `json:"outputPath"`
	ModulePrefix string         `json:"modulePrefix"`
	WithForm     bool           `json:"withForm"`
	WithHttp     bool           `json:"withHttp"`
	Counts       explorerCounts `json:"counts"`
}

type explorerCounts struct {
	Files   int `json:"files"`
	Actions int `json:"actions"`
	Routes  int `json:"routes"`
	Types   int `json:"types"`
	Schemas int `json:"schemas"`
}

type explorerSymbol struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Line int    `json:"line"`
}

type explorerFile struct {
	Path     string           `json:"path"`
	Category string           `json:"category"`
	Size     int              `json:"size"`
	Lines    int              `json:"lines"`
	Content  string           `json:"content"`
	Exports  []explorerSymbol `json:"exports"`
}

type explorerRouteParam struct {
	Name     string `json:"name"`
	Optional bool   `json:"optional,omitempty"`
	Wildcard bool   `json:"wildcard,omitempty"`
	IsDomain bool   `json:"isDomain,omitempty"`
}

type explorerRoute struct {
	Methods      []string             `json:"methods"`
	URL          string               `json:"url"`
	Name         string               `json:"name,omitempty"`
	Handler      string               `json:"handler,omitempty"`
	Domain       string               `json:"domain,omitempty"`
	Params       []explorerRouteParam `json:"params,omitempty"`
	ActionFile   string               `json:"actionFile,omitempty"`
	RouteFile    string               `json:"routeFile,omitempty"`
	RequestType  string               `json:"requestType,omitempty"`
	ResponseType string               `json:"responseType,omitempty"`
}

var tsExportRegex = regexp.MustCompile(`^export\s+(?:declare\s+)?(?:async\s+)?(const|function|interface|type|enum|class)\s+([A-Za-z_$][A-Za-z0-9_$]*)`)

// generateExplorerDocs builds a self-contained HTML file explorer at
// <wayfinderDir>/explorer.html covering all generated files and normalized routes.
func generateExplorerDocs(in explorerInput) (string, error) {
	files := make([]explorerFile, 0, len(in.GeneratedFiles))
	fileSet := make(map[string]bool, len(in.GeneratedFiles))

	for _, absOrRel := range in.GeneratedFiles {
		raw, err := os.ReadFile(absOrRel)
		if err != nil {
			return "", fmt.Errorf("wayfinder: failed to read generated file %s for explorer: %w", absOrRel, err)
		}

		rel, err := filepath.Rel(in.OutputPath, absOrRel)
		if err != nil {
			rel = absOrRel
		}
		rel = filepath.ToSlash(rel)
		fileSet[rel] = true

		content := string(raw)
		lineCount := strings.Count(content, "\n")
		if content != "" && !strings.HasSuffix(content, "\n") {
			lineCount++
		}

		files = append(files, explorerFile{
			Path:     rel,
			Category: classifyGeneratedFile(rel),
			Size:     len(raw),
			Lines:    lineCount,
			Content:  content,
			Exports:  extractTSExports(content),
		})
	}

	routes := make([]explorerRoute, 0, len(in.Routes))
	for _, r := range in.Routes {
		methods := make([]string, 0, len(r.Methods))
		for _, m := range r.Methods {
			methods = append(methods, strings.ToUpper(m))
		}

		var params []explorerRouteParam
		for _, p := range r.Parameters {
			params = append(params, explorerRouteParam{
				Name:     p.Name,
				Optional: p.Optional,
				Wildcard: p.Wildcard,
				IsDomain: p.IsDomain,
			})
		}

		er := explorerRoute{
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
				if candidate := routeActionFilePath(r); fileSet[candidate] {
					er.ActionFile = candidate
				}
			}
		}

		if r.Name != "" && !in.SkipRoutes {
			if candidate := routeNamedFilePath(r); fileSet[candidate] {
				er.RouteFile = candidate
			}
		}

		routes = append(routes, er)
	}

	payload := explorerData{
		Meta: explorerMeta{
			GeneratedAt:  time.Now().UTC().Format(time.RFC3339),
			OutputPath:   filepath.ToSlash(in.OutputPath),
			ModulePrefix: in.ModulePrefix,
			WithForm:     in.WithForm,
			WithHttp:     in.WithHttp,
			Counts: explorerCounts{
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
		return "", fmt.Errorf("wayfinder: failed to marshal explorer data: %w", err)
	}

	// Escape sequences that could terminate or interfere with an inline <script> block.
	safeJSON := strings.ReplaceAll(string(rawJSON), "</", `<\/`)
	safeJSON = strings.ReplaceAll(safeJSON, "<!--", `<\!--`)

	html := strings.Replace(explorerHTMLTemplate, "__WAYFINDER_DATA__", safeJSON, 1)

	docsPath := filepath.Join(in.WayfinderDir, "explorer.html")
	if err := target.WriteFileWithDirs(docsPath, html); err != nil {
		return "", err
	}
	return docsPath, nil
}

func classifyGeneratedFile(relPath string) string {
	switch {
	case strings.HasPrefix(relPath, "actions/"):
		return "actions"
	case strings.HasPrefix(relPath, "routes/"):
		return "routes"
	case strings.HasPrefix(relPath, "types/"):
		return "types"
	case strings.HasPrefix(relPath, "schemas/"):
		return "schemas"
	case strings.HasPrefix(relPath, "wayfinder/"):
		return "runtime"
	default:
		return "other"
	}
}

func extractTSExports(content string) []explorerSymbol {
	var symbols []explorerSymbol
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		m := tsExportRegex.FindStringSubmatch(trimmed)
		if len(m) == 3 {
			symbols = append(symbols, explorerSymbol{
				Kind: m[1],
				Name: m[2],
				Line: i + 1,
			})
		}
	}
	return symbols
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

func routeActionFilePath(r *ir.Route) string {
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

func routeNamedFilePath(r *ir.Route) string {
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

const explorerHTMLTemplate = `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>Goravel Wayfinder — Generated File Explorer</title>
  <script>
    (function () {
      var saved = null;
      try { saved = localStorage.getItem("wayfinder-explorer-theme"); } catch (e) {}
      if (saved === "dark" || saved === "light") {
        document.documentElement.setAttribute("data-theme", saved);
      } else if (window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches) {
        document.documentElement.setAttribute("data-theme", "dark");
      } else {
        document.documentElement.setAttribute("data-theme", "light");
      }
    })();
  </script>
  <style>
    :root,
    [data-theme="dark"] {
      color-scheme: dark;
      --titlebar-bg: #181818;
      --activitybar-bg: #181818;
      --activitybar-fg: #d7d7d7;
      --activitybar-inactive: #868686;
      --activitybar-border: #2b2b2b;
      --activitybar-active-border: #0078d4;
      --sidebar-bg: #181818;
      --sidebar-header-bg: #181818;
      --sidebar-fg: #cccccc;
      --sidebar-muted: #9d9d9d;
      --sidebar-hover: #2a2d2e;
      --sidebar-selected: #04395e;
      --sidebar-selected-fg: #ffffff;
      --sidebar-border: #2b2b2b;
      --editor-bg: #1f1f1f;
      --editor-group-bg: #1f1f1f;
      --tabs-bg: #181818;
      --tab-active-bg: #1f1f1f;
      --tab-inactive-bg: #181818;
      --tab-hover-bg: #2b2b2b;
      --tab-border: #2b2b2b;
      --tab-active-top: #0078d4;
      --breadcrumb-bg: #1f1f1f;
      --breadcrumb-fg: #9d9d9d;
      --statusbar-bg: #0078d4;
      --statusbar-fg: #ffffff;
      --statusbar-hover: rgba(255, 255, 255, 0.14);
      --statusbar-offline-bg: #8c5a00;
      --input-bg: #2a2d2e;
      --input-border: #3c3c3c;
      --input-focus: #0078d4;
      --widget-bg: #202020;
      --widget-border: #3c3c3c;
      --widget-shadow: 0 12px 36px rgba(0, 0, 0, 0.55);
      --border: #2b2b2b;
      --border-strong: #3c3c3c;
      --text: #cccccc;
      --text-strong: #ffffff;
      --text-muted: #9d9d9d;
      --text-tertiary: #6e7681;
      --accent: #3794ff;
      --accent-soft: rgba(55, 148, 255, 0.16);
      --accent-border: rgba(55, 148, 255, 0.38);
      --success: #3fb950;
      --success-soft: rgba(63, 185, 80, 0.16);
      --warn: #d29922;
      --warn-soft: rgba(210, 153, 34, 0.18);
      --danger: #f85149;
      --danger-soft: rgba(248, 81, 73, 0.18);
      --purple: #bc8cff;
      --purple-soft: rgba(188, 140, 255, 0.16);
      --teal: #39c5cf;
      --teal-soft: rgba(57, 197, 207, 0.16);
      --indent-guide: rgba(255, 255, 255, 0.08);
      --bg-line-hl: rgba(55, 148, 255, 0.14);
      --hl-keyword: #569cd6;
      --hl-string: #ce9178;
      --hl-comment: #6a9955;
      --hl-number: #b5cea8;
      --hl-type: #4ec9b0;
      --hl-function: #dcdcaa;
      --hl-mark-bg: rgba(234, 92, 0, 0.45);
      --card-bg: #252526;
      --card-hover: #2d2d30;
      --font-sans: -apple-system, BlinkMacSystemFont, "Segoe UI", "Inter", system-ui, Roboto, sans-serif;
      --font-mono: ui-monospace, "Cascadia Code", "Fira Code", "SF Mono", SFMono-Regular, Menlo, Monaco, Consolas, monospace;
      --titlebar-h: 36px;
      --activitybar-w: 48px;
      --sidebar-w: 280px;
      --statusbar-h: 24px;
    }

    [data-theme="light"] {
      color-scheme: light;
      --titlebar-bg: #f8f8f8;
      --activitybar-bg: #f8f8f8;
      --activitybar-fg: #1f1f1f;
      --activitybar-inactive: #616161;
      --activitybar-border: #e5e5e5;
      --activitybar-active-border: #005fb8;
      --sidebar-bg: #f8f8f8;
      --sidebar-header-bg: #f8f8f8;
      --sidebar-fg: #3b3b3b;
      --sidebar-muted: #616161;
      --sidebar-hover: #e8e8e8;
      --sidebar-selected: #cce8ff;
      --sidebar-selected-fg: #1f1f1f;
      --sidebar-border: #e5e5e5;
      --editor-bg: #ffffff;
      --editor-group-bg: #ffffff;
      --tabs-bg: #f8f8f8;
      --tab-active-bg: #ffffff;
      --tab-inactive-bg: #f8f8f8;
      --tab-hover-bg: #eeeeee;
      --tab-border: #e5e5e5;
      --tab-active-top: #005fb8;
      --breadcrumb-bg: #ffffff;
      --breadcrumb-fg: #616161;
      --statusbar-bg: #005fb8;
      --statusbar-fg: #ffffff;
      --statusbar-hover: rgba(255, 255, 255, 0.18);
      --statusbar-offline-bg: #9a6700;
      --input-bg: #ffffff;
      --input-border: #cecece;
      --input-focus: #005fb8;
      --widget-bg: #ffffff;
      --widget-border: #d4d4d4;
      --widget-shadow: 0 12px 36px rgba(0, 0, 0, 0.16);
      --border: #e5e5e5;
      --border-strong: #d4d4d4;
      --text: #3b3b3b;
      --text-strong: #1f1f1f;
      --text-muted: #616161;
      --text-tertiary: #8c8c8c;
      --accent: #005fb8;
      --accent-soft: rgba(0, 95, 184, 0.1);
      --accent-border: rgba(0, 95, 184, 0.3);
      --success: #1a7f37;
      --success-soft: rgba(26, 127, 55, 0.1);
      --warn: #9a6700;
      --warn-soft: rgba(154, 103, 0, 0.12);
      --danger: #cf222e;
      --danger-soft: rgba(207, 34, 46, 0.1);
      --purple: #6639ba;
      --purple-soft: rgba(102, 57, 186, 0.1);
      --teal: #0b6e78;
      --teal-soft: rgba(11, 110, 120, 0.1);
      --indent-guide: rgba(0, 0, 0, 0.1);
      --bg-line-hl: rgba(0, 95, 184, 0.08);
      --hl-keyword: #0000ff;
      --hl-string: #a31515;
      --hl-comment: #008000;
      --hl-number: #098658;
      --hl-type: #267f99;
      --hl-function: #795e26;
      --hl-mark-bg: rgba(255, 213, 0, 0.45);
      --card-bg: #f3f3f3;
      --card-hover: #e8e8e8;
    }

    * { box-sizing: border-box; }
    html, body {
      margin: 0;
      padding: 0;
      height: 100%;
      background: var(--editor-bg);
      color: var(--text);
      font-family: var(--font-sans);
      font-size: 13px;
      line-height: 1.45;
      -webkit-font-smoothing: antialiased;
      overflow: hidden;
    }

    .app {
      display: flex;
      flex-direction: column;
      height: 100vh;
      width: 100vw;
      overflow: hidden;
    }

    /* VS Code Title Bar */
    .titlebar {
      height: var(--titlebar-h);
      flex-shrink: 0;
      display: grid;
      grid-template-columns: 1fr minmax(200px, 460px) 1fr;
      align-items: center;
      padding: 0 10px;
      background: var(--titlebar-bg);
      border-bottom: 1px solid var(--border);
      user-select: none;
      z-index: 30;
      gap: 10px;
    }

    .titlebar-left {
      display: flex;
      align-items: center;
      gap: 8px;
      min-width: 0;
    }

    .brand {
      display: inline-flex;
      align-items: center;
      gap: 7px;
      cursor: pointer;
      color: var(--text-strong);
      font-weight: 600;
      font-size: 12.5px;
      white-space: nowrap;
      padding: 3px 6px;
      border-radius: 5px;
    }

    .brand:hover { background: var(--sidebar-hover); }

    .brand-icon {
      width: 18px;
      height: 18px;
      border-radius: 4px;
      background: var(--accent);
      color: #fff;
      display: grid;
      place-items: center;
      font-size: 11px;
      font-weight: 700;
      font-family: var(--font-mono);
      flex-shrink: 0;
    }

    .titlebar-center {
      display: flex;
      justify-content: center;
      min-width: 0;
    }

    .command-center {
      width: 100%;
      height: 24px;
      border: 1px solid var(--border-strong);
      background: var(--input-bg);
      color: var(--text-muted);
      border-radius: 6px;
      padding: 0 10px;
      font: inherit;
      font-size: 12px;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      gap: 6px;
      cursor: pointer;
      overflow: hidden;
      white-space: nowrap;
      transition: background 0.12s, border-color 0.12s, color 0.12s;
    }

    .command-center:hover {
      background: var(--sidebar-hover);
      color: var(--text-strong);
      border-color: var(--accent-border);
    }

    .command-center-label {
      overflow: hidden;
      text-overflow: ellipsis;
    }

    .command-center-kbd {
      font-family: var(--font-mono);
      font-size: 10px;
      opacity: 0.7;
      border: 1px solid var(--border-strong);
      border-radius: 3px;
      padding: 0 4px;
      flex-shrink: 0;
    }

    .titlebar-right {
      display: flex;
      align-items: center;
      justify-content: flex-end;
      gap: 2px;
    }

    .tb-btn {
      height: 24px;
      min-width: 24px;
      padding: 0 6px;
      border: none;
      background: transparent;
      color: var(--text-muted);
      border-radius: 4px;
      cursor: pointer;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      gap: 5px;
      font: inherit;
      font-size: 11.5px;
      white-space: nowrap;
    }

    .tb-btn:hover {
      background: var(--sidebar-hover);
      color: var(--text-strong);
    }

    .tb-btn.active {
      color: var(--accent);
      background: var(--accent-soft);
    }

    .tb-btn svg {
      width: 15px;
      height: 15px;
      flex-shrink: 0;
    }

    /* Workbench Row */
    .workbench {
      flex: 1;
      display: flex;
      min-height: 0;
      overflow: hidden;
    }

    /* Activity Bar */
    .activitybar {
      width: var(--activitybar-w);
      flex-shrink: 0;
      background: var(--activitybar-bg);
      border-right: 1px solid var(--activitybar-border);
      display: flex;
      flex-direction: column;
      align-items: center;
      justify-content: space-between;
      padding: 4px 0;
      user-select: none;
      z-index: 15;
    }

    .activity-group {
      display: flex;
      flex-direction: column;
      align-items: center;
      width: 100%;
    }

    .act-btn {
      position: relative;
      width: 100%;
      height: 46px;
      border: none;
      background: transparent;
      color: var(--activitybar-inactive);
      cursor: pointer;
      display: flex;
      align-items: center;
      justify-content: center;
      padding: 0;
      transition: color 0.12s;
    }

    .act-btn svg {
      width: 22px;
      height: 22px;
    }

    .act-btn:hover {
      color: var(--activitybar-fg);
    }

    .act-btn.active {
      color: var(--activitybar-fg);
    }

    .act-btn.active::before {
      content: "";
      position: absolute;
      left: 0;
      top: 0;
      bottom: 0;
      width: 2px;
      background: var(--activitybar-active-border);
    }

    .act-badge {
      position: absolute;
      right: 7px;
      bottom: 9px;
      min-width: 15px;
      height: 15px;
      padding: 0 3px;
      border-radius: 99px;
      background: var(--accent);
      color: #fff;
      font-size: 9.5px;
      font-weight: 700;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      font-family: var(--font-mono);
      line-height: 1;
    }

    /* Side Bar */
    .sidebar {
      width: var(--sidebar-w);
      min-width: 180px;
      max-width: 580px;
      flex-shrink: 0;
      background: var(--sidebar-bg);
      border-right: 1px solid var(--sidebar-border);
      display: flex;
      flex-direction: column;
      min-height: 0;
      overflow: hidden;
    }

    .sidebar.collapsed {
      display: none;
    }

    .sidebar-header {
      height: 35px;
      flex-shrink: 0;
      display: flex;
      align-items: center;
      justify-content: space-between;
      padding: 0 10px 0 16px;
      font-size: 11px;
      font-weight: 600;
      letter-spacing: 0.06em;
      text-transform: uppercase;
      color: var(--sidebar-muted);
      user-select: none;
    }

    .sidebar-actions {
      display: flex;
      align-items: center;
      gap: 2px;
    }

    .sidebar-pane {
      flex: 1;
      display: flex;
      flex-direction: column;
      min-height: 0;
      overflow: hidden;
    }

    .pane-section-header {
      height: 24px;
      flex-shrink: 0;
      display: flex;
      align-items: center;
      gap: 4px;
      padding: 0 8px;
      border-top: 1px solid var(--border);
      background: var(--sidebar-header-bg);
      color: var(--sidebar-fg);
      font-size: 11px;
      font-weight: 700;
      letter-spacing: 0.04em;
      text-transform: uppercase;
      cursor: pointer;
      user-select: none;
    }

    .pane-section-header:hover { background: var(--sidebar-hover); }

    .pane-section-header .chev {
      width: 14px;
      height: 14px;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      transition: transform 0.12s;
    }

    .pane-section-header.open .chev { transform: rotate(90deg); }

    .cat-bar {
      display: flex;
      flex-wrap: wrap;
      gap: 4px;
      padding: 4px 10px 8px;
      border-bottom: 1px solid var(--border);
      flex-shrink: 0;
    }

    .cat-pill {
      border: 1px solid var(--border-strong);
      background: transparent;
      color: var(--sidebar-muted);
      font: inherit;
      font-size: 11px;
      font-weight: 500;
      padding: 2px 7px;
      border-radius: 4px;
      cursor: pointer;
      display: inline-flex;
      align-items: center;
      gap: 4px;
    }

    .cat-pill:hover {
      background: var(--sidebar-hover);
      color: var(--text-strong);
    }

    .cat-pill.active {
      background: var(--accent-soft);
      color: var(--accent);
      border-color: var(--accent-border);
    }

    .cat-pill .n {
      font-family: var(--font-mono);
      font-size: 10px;
      opacity: 0.8;
    }

    .tree-scroll {
      flex: 1;
      overflow-y: auto;
      padding: 4px 0 12px;
      min-height: 80px;
    }

    .tree-dir-row,
    .tree-file-row {
      display: flex;
      align-items: center;
      gap: 5px;
      height: 22px;
      padding: 0 10px 0 8px;
      cursor: pointer;
      user-select: none;
      font-size: 13px;
      color: var(--sidebar-fg);
      white-space: nowrap;
      overflow: hidden;
      text-overflow: ellipsis;
    }

    .tree-dir-row:hover,
    .tree-file-row:hover {
      background: var(--sidebar-hover);
    }

    .tree-file-row.active {
      background: var(--sidebar-selected);
      color: var(--sidebar-selected-fg);
    }

    .tree-chevron {
      width: 16px;
      height: 16px;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      color: var(--sidebar-muted);
      flex-shrink: 0;
      transition: transform 0.1s;
    }

    .tree-chevron svg { width: 12px; height: 12px; }
    .tree-dir.open > .tree-dir-row .tree-chevron { transform: rotate(90deg); }

    .tree-dir-children {
      display: none;
      margin-left: 14px;
      border-left: 1px solid var(--indent-guide);
    }

    .tree-dir.open > .tree-dir-children { display: block; }

    .tree-name {
      overflow: hidden;
      text-overflow: ellipsis;
      flex: 1;
      font-size: 12.6px;
    }

    .folder-icon {
      width: 15px;
      height: 15px;
      flex-shrink: 0;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      color: var(--sidebar-muted);
    }

    .folder-icon svg { width: 14px; height: 14px; }
    .tree-dir.open > .tree-dir-row .folder-icon { color: var(--accent); }

    .file-ts-icon {
      font-family: var(--font-mono);
      font-size: 9px;
      font-weight: 800;
      width: 16px;
      height: 14px;
      border-radius: 2px;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      flex-shrink: 0;
      letter-spacing: -0.04em;
    }

    .fi-actions { background: var(--accent-soft); color: var(--accent); }
    .fi-routes  { background: var(--success-soft); color: var(--success); }
    .fi-types   { background: var(--purple-soft); color: var(--purple); }
    .fi-schemas { background: var(--warn-soft); color: var(--warn); }
    .fi-runtime { background: var(--teal-soft); color: var(--teal); }
    .fi-other   { background: var(--sidebar-hover); color: var(--text-muted); }

    .tree-empty {
      padding: 20px 14px;
      text-align: center;
      color: var(--text-muted);
      font-size: 12.5px;
    }

    /* Outline mini-pane inside Explorer & full Outline view */
    .outline-mini {
      max-height: 36%;
      min-height: 90px;
      overflow-y: auto;
      padding: 2px 0 6px;
    }

    .outline-list {
      flex: 1;
      overflow-y: auto;
      padding: 4px 0 12px;
    }

    .outline-item {
      display: flex;
      align-items: center;
      gap: 7px;
      height: 24px;
      padding: 0 12px;
      cursor: pointer;
      font-size: 12.5px;
      color: var(--sidebar-fg);
      white-space: nowrap;
      overflow: hidden;
    }

    .outline-item:hover { background: var(--sidebar-hover); }

    .sym-icon {
      width: 16px;
      height: 16px;
      border-radius: 3px;
      font-family: var(--font-mono);
      font-size: 10px;
      font-weight: 700;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      flex-shrink: 0;
    }

    .si-function  { background: var(--purple-soft); color: var(--purple); }
    .si-interface { background: var(--accent-soft); color: var(--accent); }
    .si-type      { background: var(--teal-soft); color: var(--teal); }
    .si-enum      { background: var(--warn-soft); color: var(--warn); }
    .si-class     { background: var(--warn-soft); color: var(--warn); }
    .si-const     { background: var(--success-soft); color: var(--success); }

    .outline-name {
      flex: 1;
      overflow: hidden;
      text-overflow: ellipsis;
      font-family: var(--font-mono);
      font-size: 12px;
    }

    .outline-ln {
      font-family: var(--font-mono);
      font-size: 11px;
      color: var(--text-tertiary);
    }

    /* Search Sidebar View */
    .search-panel-top {
      padding: 6px 10px 8px;
      border-bottom: 1px solid var(--border);
      display: flex;
      flex-direction: column;
      gap: 6px;
      flex-shrink: 0;
    }

    .search-box {
      display: flex;
      align-items: center;
      background: var(--input-bg);
      border: 1px solid var(--input-border);
      border-radius: 4px;
      padding: 0 4px 0 7px;
      height: 26px;
    }

    .search-box:focus-within { border-color: var(--input-focus); }

    .search-box input {
      flex: 1;
      border: none;
      background: transparent;
      color: var(--text-strong);
      font: inherit;
      font-size: 12.5px;
      outline: none;
      min-width: 0;
    }

    .search-opt {
      width: 20px;
      height: 20px;
      border: none;
      background: transparent;
      color: var(--text-muted);
      font-family: var(--font-mono);
      font-size: 10.5px;
      font-weight: 600;
      border-radius: 3px;
      cursor: pointer;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      flex-shrink: 0;
    }

    .search-opt:hover { background: var(--sidebar-hover); color: var(--text-strong); }
    .search-opt.active {
      background: var(--accent-soft);
      color: var(--accent);
      outline: 1px solid var(--accent-border);
    }

    .search-summary {
      font-size: 11.5px;
      color: var(--text-muted);
    }

    .search-results {
      flex: 1;
      overflow-y: auto;
      padding: 4px 0 16px;
    }

    .sr-file {
      display: flex;
      align-items: center;
      gap: 6px;
      height: 24px;
      padding: 0 10px;
      cursor: pointer;
      font-size: 12.5px;
      font-weight: 600;
      color: var(--text-strong);
    }

    .sr-file:hover { background: var(--sidebar-hover); }

    .sr-file-name {
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
      flex: 1;
    }

    .sr-file-count {
      font-family: var(--font-mono);
      font-size: 10.5px;
      padding: 0 6px;
      border-radius: 99px;
      background: var(--sidebar-hover);
      color: var(--text-muted);
    }

    .sr-hit {
      display: flex;
      align-items: baseline;
      gap: 8px;
      padding: 3px 10px 3px 26px;
      cursor: pointer;
      font-family: var(--font-mono);
      font-size: 11.5px;
      color: var(--sidebar-fg);
      white-space: nowrap;
      overflow: hidden;
      text-overflow: ellipsis;
    }

    .sr-hit:hover { background: var(--sidebar-hover); }

    .sr-ln {
      color: var(--text-tertiary);
      flex-shrink: 0;
      min-width: 24px;
      text-align: right;
    }

    .sr-snippet {
      overflow: hidden;
      text-overflow: ellipsis;
    }

    /* Resizer */
    .sidebar-resizer {
      width: 4px;
      margin-left: -2px;
      margin-right: -2px;
      flex-shrink: 0;
      cursor: col-resize;
      background: transparent;
      z-index: 20;
      transition: background 0.12s;
    }

    .sidebar-resizer:hover,
    .sidebar-resizer.dragging {
      background: var(--accent);
    }

    .sidebar.collapsed + .sidebar-resizer { display: none; }

    /* Editor Group */
    .editor-area {
      flex: 1;
      min-width: 0;
      display: flex;
      flex-direction: column;
      overflow: hidden;
      background: var(--editor-bg);
    }

    /* Tabs + Editor Toolbar */
    .tabs-bar {
      height: 35px;
      flex-shrink: 0;
      display: flex;
      align-items: stretch;
      background: var(--tabs-bg);
      border-bottom: 1px solid var(--tab-border);
      min-width: 0;
    }

    .editor-tabs {
      flex: 1;
      display: flex;
      align-items: stretch;
      overflow-x: auto;
      min-width: 0;
      scrollbar-width: thin;
    }

    .editor-tab {
      display: inline-flex;
      align-items: center;
      gap: 6px;
      padding: 0 8px 0 12px;
      border-right: 1px solid var(--tab-border);
      background: var(--tab-inactive-bg);
      color: var(--text-muted);
      font-size: 12.5px;
      cursor: pointer;
      white-space: nowrap;
      user-select: none;
      max-width: 220px;
      position: relative;
      flex-shrink: 0;
    }

    .editor-tab:hover {
      background: var(--tab-hover-bg);
      color: var(--text-strong);
    }

    .editor-tab.active {
      background: var(--tab-active-bg);
      color: var(--text-strong);
      box-shadow: inset 0 1px 0 var(--tab-active-top);
    }

    .editor-tab-name {
      overflow: hidden;
      text-overflow: ellipsis;
    }

    .editor-tab-close {
      width: 18px;
      height: 18px;
      border: none;
      background: transparent;
      color: var(--text-tertiary);
      font-size: 14px;
      line-height: 1;
      padding: 0;
      border-radius: 3px;
      cursor: pointer;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      opacity: 0;
    }

    .editor-tab:hover .editor-tab-close,
    .editor-tab.active .editor-tab-close { opacity: 1; }

    .editor-tab-close:hover {
      background: var(--sidebar-hover);
      color: var(--text-strong);
    }

    .editor-actions {
      display: flex;
      align-items: center;
      gap: 2px;
      padding: 0 8px;
      flex-shrink: 0;
      background: var(--tabs-bg);
      border-left: 1px solid var(--tab-border);
    }

    /* Breadcrumbs Bar */
    .breadcrumbs {
      height: 24px;
      flex-shrink: 0;
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 10px;
      padding: 0 14px;
      background: var(--breadcrumb-bg);
      border-bottom: 1px solid var(--border);
      font-size: 12px;
      color: var(--breadcrumb-fg);
      user-select: none;
      overflow: hidden;
    }

    .bc-path {
      display: flex;
      align-items: center;
      gap: 4px;
      min-width: 0;
      overflow: hidden;
      white-space: nowrap;
      text-overflow: ellipsis;
    }

    .bc-seg {
      overflow: hidden;
      text-overflow: ellipsis;
    }

    .bc-seg.last {
      color: var(--text-strong);
      font-weight: 500;
    }

    .bc-sep {
      color: var(--text-tertiary);
      font-size: 11px;
    }

    .bc-meta {
      font-family: var(--font-mono);
      font-size: 11px;
      color: var(--text-tertiary);
      white-space: nowrap;
      flex-shrink: 0;
    }

    /* Monaco & Fallback Code Viewer */
    .monaco-wrap {
      flex: 1;
      min-height: 0;
      width: 100%;
      position: relative;
      background: var(--editor-bg);
    }

    .monaco-line-hl {
      background: var(--bg-line-hl);
    }

    .code-scroll {
      flex: 1;
      overflow: auto;
      background: var(--editor-bg);
      padding: 10px 0 32px;
    }

    .code-scroll.wrap .code-src {
      white-space: pre-wrap;
      word-break: break-word;
    }

    .code-table {
      width: 100%;
      border-collapse: collapse;
      font-family: var(--font-mono);
      font-size: 12.6px;
      line-height: 1.62;
      tab-size: 4;
    }

    .code-line.highlight { background: var(--bg-line-hl); }

    .code-ln {
      width: 1%;
      min-width: 48px;
      padding: 0 14px 0 16px;
      text-align: right;
      color: var(--text-tertiary);
      user-select: none;
      vertical-align: top;
      cursor: pointer;
    }

    .code-ln:hover { color: var(--accent); }

    .code-src {
      padding: 0 20px 0 6px;
      white-space: pre;
      color: var(--text);
    }

    .hl-kw  { color: var(--hl-keyword); }
    .hl-str { color: var(--hl-string); }
    .hl-cmt { color: var(--hl-comment); font-style: italic; }
    .hl-num { color: var(--hl-number); }
    .hl-typ { color: var(--hl-type); }
    .hl-fn  { color: var(--hl-function); }
    mark.hl-match {
      background: var(--hl-mark-bg);
      color: inherit;
      border-radius: 2px;
      padding: 0 1px;
    }

    /* Overview / Welcome Page */
    .overview {
      flex: 1;
      overflow-y: auto;
      padding: 36px 40px 56px;
      max-width: 980px;
      width: 100%;
      margin: 0 auto;
    }

    .overview h1 {
      margin: 0 0 6px;
      font-size: 28px;
      font-weight: 500;
      color: var(--text-strong);
      letter-spacing: -0.02em;
    }

    .overview-sub {
      margin: 0 0 28px;
      color: var(--text-muted);
      font-size: 14px;
    }

    .stat-grid {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
      gap: 10px;
      margin-bottom: 24px;
    }

    .stat-card {
      background: var(--card-bg);
      border: 1px solid var(--border);
      border-radius: 6px;
      padding: 12px 14px;
      cursor: pointer;
      transition: background 0.12s, border-color 0.12s;
    }

    .stat-card:hover {
      background: var(--card-hover);
      border-color: var(--border-strong);
    }

    .stat-label {
      font-size: 11.5px;
      color: var(--text-muted);
      display: flex;
      align-items: center;
      gap: 6px;
      margin-bottom: 4px;
    }

    .stat-val {
      font-size: 22px;
      font-weight: 600;
      color: var(--text-strong);
      font-family: var(--font-mono);
    }

    .welcome-grid {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(290px, 1fr));
      gap: 16px;
    }

    .meta-card {
      background: var(--card-bg);
      border: 1px solid var(--border);
      border-radius: 6px;
      padding: 16px 18px;
    }

    .meta-card h2 {
      margin: 0 0 12px;
      font-size: 11.5px;
      text-transform: uppercase;
      letter-spacing: 0.05em;
      color: var(--text-muted);
    }

    .meta-grid {
      display: grid;
      grid-template-columns: 1fr;
      gap: 8px;
    }

    .meta-item {
      display: flex;
      justify-content: space-between;
      gap: 12px;
      font-size: 12.5px;
      border-bottom: 1px solid var(--border);
      padding-bottom: 6px;
    }

    .meta-item:last-child { border-bottom: none; padding-bottom: 0; }

    .meta-key { color: var(--text-muted); }

    .meta-val {
      font-family: var(--font-mono);
      font-size: 12px;
      color: var(--text-strong);
      text-align: right;
      word-break: break-all;
    }

    .shortcut-row {
      display: flex;
      align-items: center;
      justify-content: space-between;
      padding: 5px 0;
      font-size: 12.5px;
      color: var(--text);
    }

    kbd {
      font-family: var(--font-mono);
      font-size: 11px;
      padding: 1px 6px;
      border-radius: 4px;
      background: var(--editor-bg);
      border: 1px solid var(--border-strong);
      color: var(--text-strong);
    }

    .cat-dot {
      width: 7px;
      height: 7px;
      border-radius: 50%;
      flex-shrink: 0;
    }

    .cat-actions { background: var(--accent); }
    .cat-routes  { background: var(--success); }
    .cat-types   { background: var(--purple); }
    .cat-schemas { background: var(--warn); }
    .cat-runtime { background: var(--teal); }
    .cat-other   { background: var(--text-tertiary); }

    /* Routes View */
    .routes-view {
      flex: 1;
      display: flex;
      flex-direction: column;
      min-height: 0;
      overflow: hidden;
      background: var(--editor-bg);
    }

    .routes-toolbar {
      padding: 8px 14px;
      border-bottom: 1px solid var(--border);
      background: var(--tabs-bg);
      display: flex;
      align-items: center;
      gap: 6px;
      flex-wrap: wrap;
      flex-shrink: 0;
    }

    .routes-search {
      margin-left: auto;
      height: 26px;
      min-width: 220px;
      max-width: 340px;
      flex: 1;
      padding: 0 9px;
      border-radius: 4px;
      border: 1px solid var(--input-border);
      background: var(--input-bg);
      color: var(--text-strong);
      font: inherit;
      font-size: 12px;
      outline: none;
    }

    .routes-search:focus { border-color: var(--input-focus); }

    .routes-scroll {
      flex: 1;
      overflow: auto;
    }

    .routes-table {
      width: 100%;
      border-collapse: collapse;
      font-size: 12.5px;
    }

    .routes-table th {
      position: sticky;
      top: 0;
      background: var(--sidebar-bg);
      color: var(--text-muted);
      font-weight: 600;
      font-size: 11px;
      text-transform: uppercase;
      letter-spacing: 0.04em;
      text-align: left;
      padding: 8px 12px;
      border-bottom: 1px solid var(--border);
      z-index: 2;
    }

    .routes-table td {
      padding: 8px 12px;
      border-bottom: 1px solid var(--border);
      vertical-align: middle;
    }

    .routes-table tbody tr:hover { background: var(--sidebar-hover); }

    .method-list {
      display: flex;
      flex-wrap: wrap;
      gap: 4px;
    }

    .method-badge {
      font-family: var(--font-mono);
      font-size: 10px;
      font-weight: 700;
      padding: 2px 6px;
      border-radius: 3px;
      letter-spacing: 0.02em;
    }

    .m-GET     { background: var(--accent-soft); color: var(--accent); }
    .m-POST    { background: var(--success-soft); color: var(--success); }
    .m-PUT     { background: var(--warn-soft); color: var(--warn); }
    .m-PATCH   { background: var(--warn-soft); color: var(--warn); }
    .m-DELETE  { background: var(--danger-soft); color: var(--danger); }
    .m-HEAD,
    .m-OPTIONS { background: var(--sidebar-hover); color: var(--text-muted); }

    .url-cell {
      font-family: var(--font-mono);
      font-size: 12px;
      word-break: break-all;
      color: var(--text-strong);
    }

    .url-param {
      color: var(--accent);
      font-weight: 600;
    }

    .mono-muted {
      font-family: var(--font-mono);
      font-size: 11.8px;
      color: var(--text-muted);
      word-break: break-all;
    }

    .jump-links {
      display: flex;
      gap: 5px;
      flex-wrap: wrap;
    }

    .jump-btn {
      border: 1px solid var(--border-strong);
      background: transparent;
      color: var(--accent);
      font: inherit;
      font-size: 11px;
      font-weight: 500;
      padding: 2px 8px;
      border-radius: 3px;
      cursor: pointer;
    }

    .jump-btn:hover {
      background: var(--accent-soft);
      border-color: var(--accent-border);
    }

    /* VS Code Global Status Bar */
    .statusbar {
      height: var(--statusbar-h);
      flex-shrink: 0;
      display: flex;
      align-items: center;
      justify-content: space-between;
      padding: 0 8px;
      background: var(--statusbar-bg);
      color: var(--statusbar-fg);
      font-size: 11.5px;
      user-select: none;
      z-index: 25;
      transition: background 0.15s;
    }

    .statusbar.offline { background: var(--statusbar-offline-bg); }

    .statusbar-group {
      display: flex;
      align-items: center;
      gap: 2px;
      height: 100%;
    }

    .sb-item {
      display: inline-flex;
      align-items: center;
      gap: 5px;
      height: 100%;
      padding: 0 8px;
      border: none;
      background: transparent;
      color: inherit;
      font: inherit;
      font-size: 11.5px;
      white-space: nowrap;
      cursor: default;
    }

    .sb-item.clickable { cursor: pointer; }
    .sb-item.clickable:hover { background: var(--statusbar-hover); }

    .status-dot {
      display: inline-block;
      width: 6px;
      height: 6px;
      border-radius: 50%;
      background: rgba(255, 255, 255, 0.65);
    }

    .status-dot.ready { background: #7ee787; }
    .status-dot.fallback { background: #ffd33d; }

    /* Quick Open / Command Palette */
    .qo-backdrop {
      position: fixed;
      inset: 0;
      background: rgba(0, 0, 0, 0.28);
      display: flex;
      justify-content: center;
      align-items: flex-start;
      padding-top: 42px;
      z-index: 100;
    }

    .qo-modal {
      width: min(620px, calc(100vw - 24px));
      background: var(--widget-bg);
      border: 1px solid var(--widget-border);
      border-radius: 6px;
      box-shadow: var(--widget-shadow);
      overflow: hidden;
      display: flex;
      flex-direction: column;
      max-height: 64vh;
    }

    .qo-input-wrap {
      padding: 8px;
      border-bottom: 1px solid var(--border);
    }

    .qo-input {
      width: 100%;
      height: 30px;
      padding: 0 10px;
      border: 1px solid var(--input-focus);
      background: var(--input-bg);
      color: var(--text-strong);
      border-radius: 4px;
      font: inherit;
      font-size: 13px;
      outline: none;
    }

    .qo-list {
      overflow-y: auto;
      padding: 4px 0;
    }

    .qo-item {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 10px;
      padding: 6px 12px;
      cursor: pointer;
      font-size: 12.5px;
      color: var(--text);
    }

    .qo-item:hover { background: var(--sidebar-hover); }
    .qo-item.active {
      background: var(--sidebar-selected);
      color: var(--sidebar-selected-fg);
    }

    .qo-item-left {
      display: flex;
      align-items: center;
      gap: 8px;
      min-width: 0;
      overflow: hidden;
    }

    .qo-item-title {
      white-space: nowrap;
      overflow: hidden;
      text-overflow: ellipsis;
      font-weight: 500;
    }

    .qo-item-sub {
      color: var(--text-muted);
      font-family: var(--font-mono);
      font-size: 11px;
      white-space: nowrap;
      overflow: hidden;
      text-overflow: ellipsis;
    }

    .qo-item.active .qo-item-sub { color: rgba(255, 255, 255, 0.78); }
    [data-theme="light"] .qo-item.active .qo-item-sub { color: #3b3b3b; }


    /* Editor Split View */
    .editors-split {
      flex: 1;
      min-height: 0;
      display: flex;
      overflow: hidden;
      position: relative;
    }

    .editor-pane {
      flex: 1;
      min-width: 180px;
      display: flex;
      flex-direction: column;
      min-height: 0;
      overflow: hidden;
      background: var(--editor-bg);
    }

    .split-resizer {
      width: 4px;
      margin: 0 -2px;
      cursor: col-resize;
      background: transparent;
      border-left: 1px solid var(--border);
      z-index: 10;
      flex-shrink: 0;
    }

    .split-resizer:hover,
    .split-resizer.dragging {
      background: var(--accent);
      border-left-color: var(--accent);
    }

    .split-header {
      height: 30px;
      flex-shrink: 0;
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 8px;
      padding: 0 8px 0 10px;
      background: var(--tabs-bg);
      border-bottom: 1px solid var(--tab-border);
      font-size: 12px;
      color: var(--text-strong);
      user-select: none;
    }

    .split-title {
      display: flex;
      align-items: center;
      gap: 6px;
      min-width: 0;
      overflow: hidden;
      white-space: nowrap;
      text-overflow: ellipsis;
    }

    /* Breadcrumb Dropdown */
    .bc-seg.clickable {
      cursor: pointer;
      padding: 1px 4px;
      border-radius: 3px;
    }

    .bc-seg.clickable:hover {
      background: var(--sidebar-hover);
      color: var(--text-strong);
    }

    .bc-dropdown {
      position: fixed;
      min-width: 220px;
      max-width: 380px;
      max-height: 300px;
      overflow-y: auto;
      background: var(--widget-bg);
      border: 1px solid var(--widget-border);
      border-radius: 6px;
      box-shadow: var(--widget-shadow);
      padding: 4px 0;
      z-index: 120;
    }

    .bc-dd-item {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 8px;
      padding: 5px 12px;
      cursor: pointer;
      font-size: 12px;
      color: var(--text);
    }

    .bc-dd-item:hover { background: var(--sidebar-hover); color: var(--text-strong); }
    .bc-dd-item.active { background: var(--sidebar-selected); color: var(--sidebar-selected-fg); }

    /* Bottom Panel */
    .panel-resizer {
      height: 4px;
      margin: -2px 0;
      cursor: row-resize;
      background: transparent;
      border-top: 1px solid var(--border);
      z-index: 12;
      flex-shrink: 0;
    }

    .panel-resizer:hover,
    .panel-resizer.dragging {
      background: var(--accent);
      border-top-color: var(--accent);
    }

    .bottom-panel {
      height: 210px;
      min-height: 110px;
      max-height: 68vh;
      flex-shrink: 0;
      background: var(--sidebar-bg);
      display: flex;
      flex-direction: column;
      overflow: hidden;
    }

    .bottom-panel.maximized {
      height: 62vh !important;
    }

    .panel-tabs-bar {
      height: 34px;
      flex-shrink: 0;
      display: flex;
      align-items: center;
      justify-content: space-between;
      padding: 0 10px 0 12px;
      border-bottom: 1px solid var(--border);
      user-select: none;
    }

    .panel-tabs {
      display: flex;
      align-items: center;
      gap: 16px;
      height: 100%;
    }

    .panel-tab {
      position: relative;
      height: 100%;
      border: none;
      background: transparent;
      color: var(--text-muted);
      font: inherit;
      font-size: 11px;
      font-weight: 600;
      letter-spacing: 0.05em;
      text-transform: uppercase;
      cursor: pointer;
      display: inline-flex;
      align-items: center;
      gap: 5px;
      padding: 0 2px;
    }

    .panel-tab:hover { color: var(--text-strong); }
    .panel-tab.active { color: var(--text-strong); }
    .panel-tab.active::after {
      content: "";
      position: absolute;
      left: 0;
      right: 0;
      bottom: 0;
      height: 2px;
      background: var(--accent);
    }

    .panel-count {
      font-family: var(--font-mono);
      font-size: 10px;
      padding: 0 5px;
      border-radius: 99px;
      background: var(--sidebar-hover);
      color: var(--text-muted);
    }

    .panel-body {
      flex: 1;
      overflow: auto;
      padding: 6px 12px 10px;
      font-size: 12px;
    }

    .diag-row {
      display: flex;
      align-items: center;
      gap: 8px;
      padding: 4px 6px;
      border-radius: 4px;
      cursor: pointer;
      font-family: var(--font-mono);
      font-size: 11.8px;
    }

    .diag-row:hover { background: var(--sidebar-hover); }
    .diag-sev {
      font-size: 10px;
      font-weight: 700;
      padding: 1px 5px;
      border-radius: 3px;
      text-transform: uppercase;
      flex-shrink: 0;
    }
    .diag-warn { background: var(--warn-soft); color: var(--warn); }
    .diag-info { background: var(--accent-soft); color: var(--accent); }
    .diag-msg { flex: 1; color: var(--text); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .diag-loc { color: var(--text-tertiary); flex-shrink: 0; }

    .output-log {
      font-family: var(--font-mono);
      font-size: 11.8px;
      line-height: 1.65;
      color: var(--text);
      white-space: pre-wrap;
      margin: 0;
    }

    .stats-table {
      width: 100%;
      border-collapse: collapse;
      font-size: 12px;
    }

    .stats-table th,
    .stats-table td {
      padding: 5px 8px;
      border-bottom: 1px solid var(--border);
      text-align: left;
    }

    .stats-table th {
      color: var(--text-muted);
      font-size: 11px;
      text-transform: uppercase;
    }

    .stats-bar-wrap {
      width: 100%;
      max-width: 180px;
      height: 6px;
      border-radius: 99px;
      background: var(--sidebar-hover);
      overflow: hidden;
    }

    .stats-bar-fill {
      height: 100%;
      background: var(--accent);
      border-radius: 99px;
    }

    /* Context Menu */
    .ctx-menu {
      position: fixed;
      min-width: 190px;
      background: var(--widget-bg);
      border: 1px solid var(--widget-border);
      border-radius: 6px;
      box-shadow: var(--widget-shadow);
      padding: 4px 0;
      z-index: 150;
      user-select: none;
    }

    .ctx-item {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 16px;
      padding: 5px 14px;
      font-size: 12.5px;
      color: var(--text);
      cursor: pointer;
    }

    .ctx-item:hover {
      background: var(--sidebar-selected);
      color: var(--sidebar-selected-fg);
    }

    .ctx-sep {
      height: 1px;
      background: var(--border);
      margin: 4px 0;
    }

    /* Settings Popover */
    .settings-popover {
      position: fixed;
      left: 54px;
      bottom: 30px;
      width: 260px;
      background: var(--widget-bg);
      border: 1px solid var(--widget-border);
      border-radius: 6px;
      box-shadow: var(--widget-shadow);
      padding: 10px 12px;
      z-index: 140;
      user-select: none;
    }

    .settings-title {
      font-size: 11px;
      font-weight: 700;
      text-transform: uppercase;
      letter-spacing: 0.05em;
      color: var(--text-muted);
      margin-bottom: 8px;
    }

    .setting-row {
      display: flex;
      align-items: center;
      justify-content: space-between;
      padding: 5px 0;
      font-size: 12.5px;
      color: var(--text);
    }

    .toggle-pill {
      border: 1px solid var(--border-strong);
      background: var(--input-bg);
      color: var(--text-muted);
      font: inherit;
      font-size: 11px;
      font-weight: 600;
      padding: 2px 9px;
      border-radius: 99px;
      cursor: pointer;
    }

    .toggle-pill.on {
      background: var(--accent);
      border-color: var(--accent);
      color: #fff;
    }

    /* Recent Files on Overview */
    .recent-list {
      display: flex;
      flex-direction: column;
      gap: 2px;
    }

    .recent-item {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 10px;
      padding: 5px 8px;
      border-radius: 4px;
      cursor: pointer;
      font-size: 12.5px;
      color: var(--text);
    }

    .recent-item:hover { background: var(--sidebar-hover); color: var(--text-strong); }
    .recent-left { display: flex; align-items: center; gap: 7px; min-width: 0; }
    .recent-name { font-weight: 500; white-space: nowrap; }
    .recent-path {
      font-family: var(--font-mono);
      font-size: 11px;
      color: var(--text-tertiary);
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }

    .hidden { display: none !important; }

    @media (max-width: 820px) {
      .titlebar { grid-template-columns: auto 1fr auto; }
      .command-center-kbd { display: none; }
      .sidebar { width: 220px; }
      .sb-hide-sm { display: none; }
      .overview { padding: 20px; }
    }
  </style>
</head>
<body>
  <div class="app">
    <!-- Title Bar -->
    <header class="titlebar">
      <div class="titlebar-left">
        <div class="brand" id="brandBtn" title="Welcome / Overview">
          <span class="brand-icon">W</span>
          <span>Wayfinder</span>
        </div>
      </div>

      <div class="titlebar-center">
        <button class="command-center" id="commandCenterBtn" title="Quick Open files, symbols, or commands (Ctrl/Cmd+P)">
          <span class="command-center-label" id="commandCenterLabel">Wayfinder Explorer</span>
          <span class="command-center-kbd">Ctrl+P</span>
        </button>
      </div>

      <div class="titlebar-right">
        <button class="tb-btn" id="btnNavBack" title="Go Back (Alt+Left)" disabled>
          <svg viewBox="0 0 16 16" fill="currentColor"><path d="M10.5 3.5L6 8l4.5 4.5-.7.7L4.6 8l5.2-5.2.7.7z"/></svg>
        </button>
        <button class="tb-btn" id="btnNavFwd" title="Go Forward (Alt+Right)" disabled>
          <svg viewBox="0 0 16 16" fill="currentColor"><path d="M5.5 3.5L10 8l-4.5 4.5.7.7L11.4 8 6.2 2.8l-.7.7z"/></svg>
        </button>
        <button class="tb-btn active" id="toggleSidebarBtn" title="Toggle Primary Side Bar (Ctrl/Cmd+B)">
          <svg viewBox="0 0 16 16" fill="currentColor"><path d="M2 2.5A1.5 1.5 0 0 1 3.5 1h9A1.5 1.5 0 0 1 14 2.5v11a1.5 1.5 0 0 1-1.5 1.5h-9A1.5 1.5 0 0 1 2 13.5v-11zM6 2v12h6.5a.5.5 0 0 0 .5-.5v-11a.5.5 0 0 0-.5-.5H6zM3.5 2a.5.5 0 0 0-.5.5v11a.5.5 0 0 0 .5.5H5V2H3.5z"/></svg>
        </button>
        <button class="tb-btn" id="togglePanelBtn" title="Toggle Bottom Panel (Ctrl/Cmd+J)">
          <svg viewBox="0 0 16 16" fill="currentColor"><path d="M2 2.5A1.5 1.5 0 0 1 3.5 1h9A1.5 1.5 0 0 1 14 2.5v11a1.5 1.5 0 0 1-1.5 1.5h-9A1.5 1.5 0 0 1 2 13.5v-11zM3.5 2a.5.5 0 0 0-.5.5V10h10V2.5a.5.5 0 0 0-.5-.5h-9zM3 11v2.5a.5.5 0 0 0 .5.5h9a.5.5 0 0 0 .5-.5V11H3z"/></svg>
        </button>
        <button class="tb-btn" id="toggleSplitBtn" title="Split Editor Right (Ctrl/Cmd+\)">
          <svg viewBox="0 0 16 16" fill="currentColor"><path d="M2 2.5A1.5 1.5 0 0 1 3.5 1h9A1.5 1.5 0 0 1 14 2.5v11a1.5 1.5 0 0 1-1.5 1.5h-9A1.5 1.5 0 0 1 2 13.5v-11zM3.5 2a.5.5 0 0 0-.5.5v11a.5.5 0 0 0 .5.5H7.5V2h-4zM8.5 2v12h4a.5.5 0 0 0 .5-.5v-11a.5.5 0 0 0-.5-.5h-4z"/></svg>
        </button>
        <button class="tb-btn" id="themeToggle" title="Toggle Light / Dark Theme">Light</button>
      </div>
    </header>

    <!-- Workbench -->
    <div class="workbench">
      <!-- Activity Bar -->
      <nav class="activitybar" aria-label="Activity Bar">
        <div class="activity-group">
          <button class="act-btn active" id="actExplorer" data-act="explorer" title="Explorer (Files)">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/></svg>
          </button>
          <button class="act-btn" id="actSearch" data-act="search" title="Search across files (Ctrl/Cmd+Shift+F)">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="7"/><line x1="21" y1="21" x2="16.65" y2="16.65"/></svg>
          </button>
          <button class="act-btn" id="actOutline" data-act="outline" title="Outline (Symbols)">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><line x1="8" y1="6" x2="21" y2="6"/><line x1="8" y1="12" x2="21" y2="12"/><line x1="8" y1="18" x2="21" y2="18"/><circle cx="4" cy="6" r="1"/><circle cx="4" cy="12" r="1"/><circle cx="4" cy="18" r="1"/></svg>
          </button>
          <button class="act-btn" id="actRoutes" data-act="routes" title="Routes Explorer">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><circle cx="6" cy="6" r="3"/><circle cx="18" cy="18" r="3"/><path d="M6 9v6a3 3 0 0 0 3 3h6"/><circle cx="18" cy="6" r="3"/><path d="M9 6h6"/></svg>
            <span class="act-badge" id="actRoutesCount">0</span>
          </button>
        </div>

        <div class="activity-group">
          <button class="act-btn" id="actHome" title="Overview / Welcome">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M3 10.5L12 3l9 7.5"/><path d="M5 9.5V20h14V9.5"/></svg>
          </button>
          <button class="act-btn" id="actSettings" title="Editor Settings">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/></svg>
          </button>
        </div>
      </nav>

      <!-- Side Bar -->
      <aside class="sidebar" id="sidebar">
        <div class="sidebar-header">
          <span id="sidebarTitle">Explorer</span>
          <div class="sidebar-actions" id="explorerHeaderActions">
            <button class="tb-btn" id="btnExpandAll" title="Expand All Folders">
              <svg viewBox="0 0 16 16" fill="currentColor"><path d="M3 2h10v1H3V2zm0 11h10v1H3v-1zm5-8L5 8h6L8 5zm0 6l3-3H5l3 3z"/></svg>
            </button>
            <button class="tb-btn" id="btnCollapseAll" title="Collapse All Folders">
              <svg viewBox="0 0 16 16" fill="currentColor"><path d="M9 9H4v1h5V9z"/><path fill-rule="evenodd" clip-rule="evenodd" d="M5 3l1-1h7l1 1v7l-1 1h-2v2l-1 1H3l-1-1V6l1-1h2V3zm1 2h4l1 1v4h2V3H6v2zm4 1H3v7h7V6z"/></svg>
            </button>
          </div>
        </div>

        <!-- Explorer Sidebar Pane -->
        <div class="sidebar-pane" id="paneExplorer">
          <div class="cat-bar" id="catBar"></div>
          <div class="tree-scroll" id="fileTree"></div>
          <div class="pane-section-header open" id="miniOutlineToggle">
            <span class="chev">&#x25B6;</span>
            <span>Outline</span>
          </div>
          <div class="outline-mini" id="miniOutlineList"></div>
        </div>

        <!-- Search Sidebar Pane -->
        <div class="sidebar-pane hidden" id="paneSearch">
          <div class="search-panel-top">
            <div class="search-box">
              <input type="text" id="globalSearchInput" placeholder="Search in files..." autocomplete="off" />
              <button class="search-opt" id="optMatchCase" title="Match Case">Aa</button>
              <button class="search-opt" id="optRegex" title="Use Regular Expression">.*</button>
            </div>
            <div class="search-summary" id="searchSummary">Type to search across generated files.</div>
          </div>
          <div class="search-results" id="searchResults"></div>
        </div>

        <!-- Full Outline Sidebar Pane -->
        <div class="sidebar-pane hidden" id="paneOutline">
          <div class="search-panel-top">
            <div class="search-box">
              <input type="text" id="outlineFilterInput" placeholder="Filter symbols..." autocomplete="off" />
            </div>
          </div>
          <div class="outline-list" id="fullOutlineList"></div>
        </div>
      </aside>

      <div class="sidebar-resizer" id="sidebarResizer" title="Drag to resize side bar"></div>

      <!-- Main Editor Area -->
      <main class="editor-area">
        <!-- Routes View -->
        <div class="routes-view hidden" id="routesView">
          <div class="routes-toolbar" id="routesToolbar"></div>
          <div class="routes-scroll">
            <table class="routes-table">
              <thead>
                <tr>
                  <th>Methods</th>
                  <th>URL</th>
                  <th>Name</th>
                  <th>Handler</th>
                  <th>Types (Req &rarr; Res)</th>
                  <th>Files</th>
                </tr>
              </thead>
              <tbody id="routesBody"></tbody>
            </table>
          </div>
        </div>

        <!-- Explorer Editor View -->
        <div class="editor-area" id="explorerView">
          <section class="overview" id="overviewPane"></section>

          <section class="editor-area hidden" id="fileViewerPane">
            <div class="tabs-bar">
              <div class="editor-tabs" id="editorTabs"></div>
              <div class="editor-actions">
                <button class="tb-btn" id="btnFind" title="Find in file (Ctrl/Cmd+F)">Find</button>
                <button class="tb-btn" id="btnWrap" title="Toggle word wrap">Wrap</button>
                <button class="tb-btn active" id="btnMinimap" title="Toggle minimap">Map</button>
                <button class="tb-btn" id="btnFontDec" title="Decrease font size">A-</button>
                <button class="tb-btn" id="btnFontInc" title="Increase font size">A+</button>
                <button class="tb-btn" id="btnCopyImport" title="Copy TypeScript import statement">Import</button>
                <button class="tb-btn" id="btnCopyPath" title="Copy file path">Path</button>
                <button class="tb-btn" id="btnCopyCode" title="Copy file contents">Copy</button>
              </div>
            </div>
            <div class="breadcrumbs" id="breadcrumbs">
              <div class="bc-path" id="bcPath"></div>
              <div class="bc-meta" id="viewerMeta"></div>
            </div>
            <div class="editors-split" id="editorsSplit">
              <div class="editor-pane" id="primaryEditorPane">
                <div class="monaco-wrap hidden" id="monacoContainer"></div>
                <div class="code-scroll" id="codeScroll">
                  <table class="code-table"><tbody id="codeBody"></tbody></table>
                </div>
              </div>
              <div class="split-resizer hidden" id="splitResizer" title="Drag to resize split editor"></div>
              <div class="editor-pane hidden" id="splitEditorPane">
                <div class="split-header">
                  <div class="split-title" id="splitTitle"></div>
                  <button class="tb-btn" id="btnCloseSplit" title="Close Split Editor">&times;</button>
                </div>
                <div class="monaco-wrap hidden" id="splitMonacoContainer"></div>
                <div class="code-scroll" id="splitCodeScroll">
                  <table class="code-table"><tbody id="splitCodeBody"></tbody></table>
                </div>
              </div>
            </div>
          </section>
        </div>

        <!-- Bottom Panel -->
        <div class="panel-resizer hidden" id="panelResizer" title="Drag to resize panel"></div>
        <section class="bottom-panel hidden" id="bottomPanel">
          <div class="panel-tabs-bar">
            <div class="panel-tabs">
              <button class="panel-tab active" data-panel="problems" id="ptProblems">Problems <span class="panel-count" id="problemsCount">0</span></button>
              <button class="panel-tab" data-panel="output" id="ptOutput">Output</button>
              <button class="panel-tab" data-panel="stats" id="ptStats">Stats</button>
            </div>
            <div class="sidebar-actions">
              <button class="tb-btn" id="btnPanelMax" title="Maximize / Restore Panel">&#x25A1;</button>
              <button class="tb-btn" id="btnPanelClose" title="Close Panel (Ctrl/Cmd+J)">&times;</button>
            </div>
          </div>
          <div class="panel-body" id="panelBody"></div>
        </section>
      </main>
    </div>

    <!-- Global Status Bar -->
    <footer class="statusbar" id="statusBar">
      <div class="statusbar-group">
        <span class="sb-item" id="statusEngine"><span class="status-dot"></span>Loading Monaco...</span>
        <span class="sb-item sb-hide-sm" id="statusPrefix"></span>
        <button class="sb-item clickable" id="statusProblemsBtn" title="Toggle Problems Panel (Ctrl/Cmd+J)">0 issues</button>
        <button class="sb-item clickable" id="statusRoutesBtn" title="Open Routes Explorer">0 routes</button>
      </div>
      <div class="statusbar-group">
        <span class="sb-item" id="statusCursor">Ln 1, Col 1</span>
        <span class="sb-item sb-hide-sm">UTF-8</span>
        <span class="sb-item sb-hide-sm">TypeScript</span>
        <button class="sb-item clickable" id="statusPaletteBtn" title="Open Command Palette (Ctrl/Cmd+Shift+P)">Commands</button>
      </div>
    </footer>
  </div>

  <!-- Breadcrumb Dropdown -->
  <div class="bc-dropdown hidden" id="bcDropdown"></div>

  <!-- Context Menu -->
  <div class="ctx-menu hidden" id="ctxMenu"></div>

  <!-- Settings Popover -->
  <div class="settings-popover hidden" id="settingsPopover">
    <div class="settings-title">Editor Settings</div>
    <div class="setting-row"><span>Word Wrap</span><button class="toggle-pill" id="setWrap">Off</button></div>
    <div class="setting-row"><span>Minimap</span><button class="toggle-pill on" id="setMinimap">On</button></div>
    <div class="setting-row"><span>Sticky Scroll</span><button class="toggle-pill on" id="setSticky">On</button></div>
    <div class="setting-row"><span>Line Numbers</span><button class="toggle-pill on" id="setLineNums">On</button></div>
    <div class="setting-row"><span>Bottom Panel</span><button class="toggle-pill" id="setPanel">Off</button></div>
    <div class="setting-row"><span>Theme</span><button class="toggle-pill" id="setTheme">Dark</button></div>
    <div class="setting-row">
      <span>Font Size</span>
      <span style="display:flex;gap:4px;align-items:center;">
        <button class="tb-btn" id="setFontDec">A-</button>
        <span id="setFontVal" style="font-family:var(--font-mono);font-size:11.5px;min-width:26px;text-align:center;">13</span>
        <button class="tb-btn" id="setFontInc">A+</button>
      </span>
    </div>
  </div>

  <!-- Quick Open / Command Palette Modal -->
  <div class="qo-backdrop hidden" id="qoBackdrop">
    <div class="qo-modal" role="dialog" aria-label="Quick Open">
      <div class="qo-input-wrap">
        <input
          type="text"
          id="qoInput"
          class="qo-input"
          placeholder="Type file name, @ for symbols, or > for commands..."
          autocomplete="off"
        />
      </div>
      <div class="qo-list" id="qoList"></div>
    </div>
  </div>

  <script id="wayfinder-data" type="application/json">__WAYFINDER_DATA__</script>
  <script>
    (function () {
      var DATA = JSON.parse(document.getElementById("wayfinder-data").textContent || "{}");
      var FILES = DATA.files || [];
      var ROUTES = DATA.routes || [];
      var META = DATA.meta || {};
      var FILE_BY_PATH = {};
      FILES.forEach(function (f) { FILE_BY_PATH[f.path] = f; });

      var savedFontSize = 13;
      try {
        var fsVal = parseInt(localStorage.getItem("wayfinder-explorer-fontsize") || "13", 10);
        if (fsVal >= 10 && fsVal <= 22) savedFontSize = fsVal;
      } catch (e) {}

      var savedPrefs = {};
      try { savedPrefs = JSON.parse(localStorage.getItem("wayfinder-explorer-prefs") || "{}"); } catch (e) {}
      var savedRecent = [];
      try {
        var r = JSON.parse(localStorage.getItem("wayfinder-explorer-recent") || "[]");
        if (Array.isArray(r)) savedRecent = r.filter(function (fp) { return !!FILE_BY_PATH[fp]; }).slice(0, 8);
      } catch (e) {}

      var state = {
        view: "explorer", // "explorer" | "routes"
        sidebarView: "explorer", // "explorer" | "search" | "outline"
        sidebarOpen: true,
        miniOutlineOpen: true,
        category: "all",
        methodFilter: "ALL",
        routeQuery: "",
        searchQuery: "",
        matchCase: false,
        useRegex: false,
        outlineFilter: "",
        selectedFile: null,
        splitOpen: false,
        splitFile: null,
        openTabs: [],
        highlightLine: null,
        wordWrap: savedPrefs.wordWrap === "on" ? "on" : "off",
        minimap: savedPrefs.minimap !== false,
        stickyScroll: savedPrefs.stickyScroll !== false,
        lineNumbers: savedPrefs.lineNumbers !== false,
        panelOpen: false,
        panelTab: "problems", // "problems" | "output" | "stats"
        panelMaximized: false,
        fontSize: savedFontSize,
        recentFiles: savedRecent,
        history: [],
        historyIdx: -1,
        openDirs: {}
      };
      var splitMonacoEditor = null;

      var qoState = { open: false, items: [], activeIndex: 0 };

      var MONACO_CDN = "https://cdn.jsdelivr.net/npm/monaco-editor@0.52.2/min";
      var monacoState = "loading"; // "loading" | "ready" | "failed"
      var monacoEditor = null;
      var monacoModels = {};
      var monacoDecorations = [];

      // Open top-level directories by default.
      FILES.forEach(function (f) {
        var first = f.path.split("/")[0];
        if (first) state.openDirs[first] = true;
      });

      var CHEVRON_SVG = '<svg viewBox="0 0 16 16" fill="currentColor"><path d="M6 4l4 4-4 4V4z"/></svg>';
      var FOLDER_SVG = '<svg viewBox="0 0 16 16" fill="currentColor"><path d="M1.5 3.5A1.5 1.5 0 0 1 3 2h3.17a1.5 1.5 0 0 1 1.06.44l.83.83c.19.19.44.23.7.23H13a1.5 1.5 0 0 1 1.5 1.5v7A1.5 1.5 0 0 1 13 13.5H3A1.5 1.5 0 0 1 1.5 12V3.5z"/></svg>';

      var elBrandBtn = document.getElementById("brandBtn");
      var elCommandCenterBtn = document.getElementById("commandCenterBtn");
      var elCommandCenterLabel = document.getElementById("commandCenterLabel");
      var elToggleSidebarBtn = document.getElementById("toggleSidebarBtn");
      var elThemeToggle = document.getElementById("themeToggle");

      var elActExplorer = document.getElementById("actExplorer");
      var elActSearch = document.getElementById("actSearch");
      var elActOutline = document.getElementById("actOutline");
      var elActRoutes = document.getElementById("actRoutes");
      var elActRoutesCount = document.getElementById("actRoutesCount");
      var elActHome = document.getElementById("actHome");

      var elSidebar = document.getElementById("sidebar");
      var elSidebarTitle = document.getElementById("sidebarTitle");
      var elExplorerHeaderActions = document.getElementById("explorerHeaderActions");
      var elBtnExpandAll = document.getElementById("btnExpandAll");
      var elBtnCollapseAll = document.getElementById("btnCollapseAll");
      var elSidebarResizer = document.getElementById("sidebarResizer");

      var elPaneExplorer = document.getElementById("paneExplorer");
      var elPaneSearch = document.getElementById("paneSearch");
      var elPaneOutline = document.getElementById("paneOutline");

      var elCatBar = document.getElementById("catBar");
      var elFileTree = document.getElementById("fileTree");
      var elMiniOutlineToggle = document.getElementById("miniOutlineToggle");
      var elMiniOutlineList = document.getElementById("miniOutlineList");

      var elGlobalSearchInput = document.getElementById("globalSearchInput");
      var elOptMatchCase = document.getElementById("optMatchCase");
      var elOptRegex = document.getElementById("optRegex");
      var elSearchSummary = document.getElementById("searchSummary");
      var elSearchResults = document.getElementById("searchResults");

      var elOutlineFilterInput = document.getElementById("outlineFilterInput");
      var elFullOutlineList = document.getElementById("fullOutlineList");

      var elExplorerView = document.getElementById("explorerView");
      var elRoutesView = document.getElementById("routesView");
      var elOverviewPane = document.getElementById("overviewPane");
      var elFileViewerPane = document.getElementById("fileViewerPane");
      var elEditorTabs = document.getElementById("editorTabs");
      var elBcPath = document.getElementById("bcPath");
      var elViewerMeta = document.getElementById("viewerMeta");
      var elMonacoContainer = document.getElementById("monacoContainer");
      var elCodeScroll = document.getElementById("codeScroll");
      var elCodeBody = document.getElementById("codeBody");

      var elBtnFind = document.getElementById("btnFind");
      var elBtnWrap = document.getElementById("btnWrap");
      var elBtnMinimap = document.getElementById("btnMinimap");
      var elBtnFontDec = document.getElementById("btnFontDec");
      var elBtnFontInc = document.getElementById("btnFontInc");
      var elBtnCopyImport = document.getElementById("btnCopyImport");
      var elBtnCopyPath = document.getElementById("btnCopyPath");
      var elBtnCopyCode = document.getElementById("btnCopyCode");

      var elRoutesToolbar = document.getElementById("routesToolbar");
      var elRoutesBody = document.getElementById("routesBody");

      var elStatusBar = document.getElementById("statusBar");
      var elStatusEngine = document.getElementById("statusEngine");
      var elStatusPrefix = document.getElementById("statusPrefix");
      var elStatusRoutesBtn = document.getElementById("statusRoutesBtn");
      var elStatusCursor = document.getElementById("statusCursor");
      var elStatusPaletteBtn = document.getElementById("statusPaletteBtn");

      var elQoBackdrop = document.getElementById("qoBackdrop");
      var elQoInput = document.getElementById("qoInput");
      var elQoList = document.getElementById("qoList");
      var elBtnNavBack = document.getElementById("btnNavBack");
      var elBtnNavFwd = document.getElementById("btnNavFwd");
      var elTogglePanelBtn = document.getElementById("togglePanelBtn");
      var elToggleSplitBtn = document.getElementById("toggleSplitBtn");
      var elActSettings = document.getElementById("actSettings");
      var elSplitResizer = document.getElementById("splitResizer");
      var elSplitEditorPane = document.getElementById("splitEditorPane");
      var elSplitTitle = document.getElementById("splitTitle");
      var elBtnCloseSplit = document.getElementById("btnCloseSplit");
      var elSplitMonacoContainer = document.getElementById("splitMonacoContainer");
      var elSplitCodeScroll = document.getElementById("splitCodeScroll");
      var elSplitCodeBody = document.getElementById("splitCodeBody");
      var elPanelResizer = document.getElementById("panelResizer");
      var elBottomPanel = document.getElementById("bottomPanel");
      var elPanelBody = document.getElementById("panelBody");
      var elProblemsCount = document.getElementById("problemsCount");
      var elStatusProblemsBtn = document.getElementById("statusProblemsBtn");
      var elBtnPanelMax = document.getElementById("btnPanelMax");
      var elBtnPanelClose = document.getElementById("btnPanelClose");
      var elBcDropdown = document.getElementById("bcDropdown");
      var elCtxMenu = document.getElementById("ctxMenu");
      var elSettingsPopover = document.getElementById("settingsPopover");
      var elSetWrap = document.getElementById("setWrap");
      var elSetMinimap = document.getElementById("setMinimap");
      var elSetSticky = document.getElementById("setSticky");
      var elSetLineNums = document.getElementById("setLineNums");
      var elSetPanel = document.getElementById("setPanel");
      var elSetTheme = document.getElementById("setTheme");
      var elSetFontDec = document.getElementById("setFontDec");
      var elSetFontInc = document.getElementById("setFontInc");
      var elSetFontVal = document.getElementById("setFontVal");

      function savePrefs() {
        try {
          localStorage.setItem("wayfinder-explorer-prefs", JSON.stringify({
            wordWrap: state.wordWrap,
            minimap: state.minimap,
            stickyScroll: state.stickyScroll,
            lineNumbers: state.lineNumbers
          }));
        } catch (e) {}
      }

      function computeDiagnostics() {
        var list = [];
        var seenNames = {};
        ROUTES.forEach(function (r) {
          if (r.name) {
            if (seenNames[r.name]) {
              list.push({ sev: "warn", msg: "Duplicate route name: " + r.name, loc: (r.methods || []).join("/") + " " + r.url, file: r.routeFile || r.actionFile || null });
            }
            seenNames[r.name] = true;
          }
          if (!r.actionFile && !r.routeFile) {
            list.push({ sev: "info", msg: "Route has no linked generated file: " + r.url, loc: r.handler || "route", file: null });
          }
        });
        FILES.forEach(function (f) {
          if (f.category !== "runtime" && (!f.exports || f.exports.length === 0)) {
            list.push({ sev: "info", msg: "File has no detected top-level exports", loc: f.path, file: f.path });
          }
        });
        return list;
      }
      var DIAGNOSTICS = computeDiagnostics();
      elProblemsCount.textContent = String(DIAGNOSTICS.length);
      elStatusProblemsBtn.textContent = DIAGNOSTICS.length + (DIAGNOSTICS.length === 1 ? " issue" : " issues");

      elCommandCenterLabel.textContent = META.outputPath ? META.outputPath + " — Wayfinder" : "Wayfinder Explorer";
      elActRoutesCount.textContent = String(ROUTES.length);
      elStatusRoutesBtn.textContent = ROUTES.length + " routes";
      elStatusPrefix.textContent = META.modulePrefix ? META.modulePrefix : "";

      function escapeHTML(str) {
        return String(str)
          .replace(/&/g, "&amp;")
          .replace(/</g, "&lt;")
          .replace(/>/g, "&gt;")
          .replace(/"/g, "&quot;");
      }

      function formatBytes(n) {
        if (n < 1024) return n + " B";
        if (n < 1024 * 1024) return (n / 1024).toFixed(1) + " KB";
        return (n / (1024 * 1024)).toFixed(2) + " MB";
      }

      function fileIconHTML(category) {
        var map = {
          actions: "TS",
          routes: "RT",
          types: "DT",
          schemas: "ZD",
          runtime: "WF"
        };
        var label = map[category] || "TS";
        return '<span class="file-ts-icon fi-' + escapeHTML(category || "other") + '">' + label + "</span>";
      }

      function symIconHTML(kind) {
        var ch = {
          "function": "F",
          "interface": "I",
          "type": "T",
          "enum": "E",
          "class": "C",
          "const": "K"
        }[kind] || "S";
        return '<span class="sym-icon si-' + escapeHTML(kind || "const") + '">' + ch + "</span>";
      }

      function copyText(text, btn) {
        if (!navigator.clipboard) {
          var ta = document.createElement("textarea");
          ta.value = text;
          document.body.appendChild(ta);
          ta.select();
          document.execCommand("copy");
          document.body.removeChild(ta);
        } else {
          navigator.clipboard.writeText(text);
        }
        if (btn) {
          var prev = btn.textContent;
          btn.textContent = "Copied";
          setTimeout(function () { btn.textContent = prev; }, 1100);
        }
      }

      function buildImportSnippet(file) {
        var modPath = "@/" + file.path.replace(/\/index\.ts$/, "").replace(/\.ts$/, "");
        var names = (file.exports || []).slice(0, 4).map(function (s) { return s.name; });
        var isTypeOnly = file.category === "types";
        if (names.length > 0) {
          return "import " + (isTypeOnly ? "type " : "") + "{ " + names.join(", ") + " } from '" + modPath + "';";
        }
        return "import * as mod from '" + modPath + "';";
      }

      // Lightweight TypeScript line highlighter for fallback viewer.
      var TS_KEYWORDS = new Set([
        "import", "export", "from", "as", "default", "const", "let", "var",
        "function", "return", "if", "else", "for", "while", "switch", "case",
        "break", "continue", "new", "typeof", "keyof", "readonly", "interface",
        "type", "enum", "class", "extends", "implements", "async", "await",
        "try", "catch", "throw", "true", "false", "null", "undefined", "void",
        "in", "of", "declare"
      ]);
      var TS_TYPES = new Set([
        "string", "number", "boolean", "any", "unknown", "never", "object",
        "Record", "Array", "Promise", "Partial", "Required", "Omit", "Pick",
        "RouteDefinition", "RouteQueryOptions", "RouteFormDefinition",
        "RouteFetchOptions", "HttpClient", "HttpError", "FormData", "Headers", "URLSearchParams"
      ]);

      function highlightTSLine(line, query) {
        var out = "";
        var i = 0;
        var len = line.length;

        while (i < len) {
          var ch = line[i];

          if (ch === "/" && line[i + 1] === "/") {
            out += '<span class="hl-cmt">' + escapeHTML(line.slice(i)) + "</span>";
            break;
          }
          if (ch === "/" && line[i + 1] === "*") {
            var endIdx = line.indexOf("*/", i + 2);
            if (endIdx === -1) {
              out += '<span class="hl-cmt">' + escapeHTML(line.slice(i)) + "</span>";
              break;
            }
            out += '<span class="hl-cmt">' + escapeHTML(line.slice(i, endIdx + 2)) + "</span>";
            i = endIdx + 2;
            continue;
          }
          if (i === 0 && /^\s*\*/.test(line)) {
            out += '<span class="hl-cmt">' + escapeHTML(line) + "</span>";
            break;
          }

          if (ch === "'" || ch === '"' || ch === "\x60") {
            var quote = ch;
            var j = i + 1;
            while (j < len) {
              if (line[j] === "\\" && j + 1 < len) { j += 2; continue; }
              if (line[j] === quote) { j++; break; }
              j++;
            }
            out += '<span class="hl-str">' + escapeHTML(line.slice(i, j)) + "</span>";
            i = j;
            continue;
          }

          if (/[0-9]/.test(ch) && (i === 0 || !/[A-Za-z0-9_$]/.test(line[i - 1]))) {
            var k = i;
            while (k < len && /[0-9._xXa-fA-F]/.test(line[k])) k++;
            out += '<span class="hl-num">' + escapeHTML(line.slice(i, k)) + "</span>";
            i = k;
            continue;
          }

          if (/[A-Za-z_$]/.test(ch)) {
            var m = i;
            while (m < len && /[A-Za-z0-9_$]/.test(line[m])) m++;
            var word = line.slice(i, m);
            if (TS_KEYWORDS.has(word)) {
              out += '<span class="hl-kw">' + escapeHTML(word) + "</span>";
            } else if (TS_TYPES.has(word) || /^[A-Z][A-Za-z0-9_]*$/.test(word)) {
              out += '<span class="hl-typ">' + escapeHTML(word) + "</span>";
            } else if (line[m] === "(") {
              out += '<span class="hl-fn">' + escapeHTML(word) + "</span>";
            } else {
              out += escapeHTML(word);
            }
            i = m;
            continue;
          }

          out += escapeHTML(ch);
          i++;
        }

        if (query && query.length >= 2) {
          var safeQ = query.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
          var re = new RegExp("(" + safeQ + ")", "gi");
          out = out.replace(/(<[^>]+>)|([^<]+)/g, function (_, tag, text) {
            if (tag) return tag;
            return text.replace(re, '<mark class="hl-match">$1</mark>');
          });
        }
        return out;
      }

      function filteredFiles() {
        return FILES.filter(function (f) {
          return state.category === "all" || f.category === state.category;
        });
      }

      function renderCategoryBar() {
        var counts = { all: FILES.length, actions: 0, routes: 0, types: 0, schemas: 0, runtime: 0 };
        FILES.forEach(function (f) {
          if (counts[f.category] !== undefined) counts[f.category]++;
        });

        var cats = [
          { id: "all", label: "All" },
          { id: "actions", label: "Actions" },
          { id: "routes", label: "Routes" },
          { id: "types", label: "Types" },
          { id: "schemas", label: "Schemas" },
          { id: "runtime", label: "Runtime" }
        ];

        elCatBar.innerHTML = cats
          .filter(function (c) { return c.id === "all" || counts[c.id] > 0; })
          .map(function (c) {
            var active = state.category === c.id ? " active" : "";
            return '<button class="cat-pill' + active + '" data-cat="' + c.id + '">' +
              c.label + ' <span class="n">' + counts[c.id] + "</span></button>";
          })
          .join("");
      }

      function buildTree(files) {
        var root = { name: "", path: "", dirs: {}, files: [] };
        files.forEach(function (f) {
          var parts = f.path.split("/");
          var node = root;
          for (var i = 0; i < parts.length - 1; i++) {
            var seg = parts[i];
            var dirPath = node.path ? node.path + "/" + seg : seg;
            if (!node.dirs[seg]) {
              node.dirs[seg] = { name: seg, path: dirPath, dirs: {}, files: [] };
            }
            node = node.dirs[seg];
          }
          node.files.push({ name: parts[parts.length - 1], file: f });
        });
        return root;
      }

      function renderTreeNode(node) {
        var html = "";
        Object.keys(node.dirs).sort().forEach(function (dn) {
          var d = node.dirs[dn];
          var isOpen = !!state.openDirs[d.path];
          html += '<div class="tree-dir' + (isOpen ? " open" : "") + '" data-dir="' + escapeHTML(d.path) + '">' +
            '<div class="tree-dir-row">' +
              '<span class="tree-chevron">' + CHEVRON_SVG + "</span>" +
              '<span class="folder-icon">' + FOLDER_SVG + "</span>" +
              '<span class="tree-name">' + escapeHTML(d.name) + "</span>" +
            "</div>" +
            '<div class="tree-dir-children">' + renderTreeNode(d) + "</div>" +
          "</div>";
        });

        node.files
          .slice()
          .sort(function (a, b) { return a.name.localeCompare(b.name); })
          .forEach(function (item) {
            var active = state.selectedFile === item.file.path ? " active" : "";
            html += '<div class="tree-file-row' + active + '" data-file="' + escapeHTML(item.file.path) + '" title="' + escapeHTML(item.file.path) + '">' +
              fileIconHTML(item.file.category) +
              '<span class="tree-name">' + escapeHTML(item.name) + "</span>" +
            "</div>";
          });

        return html;
      }

      function renderTree() {
        var list = filteredFiles();
        if (list.length === 0) {
          elFileTree.innerHTML = '<div class="tree-empty">No generated files in this category.</div>';
          return;
        }
        elFileTree.innerHTML = renderTreeNode(buildTree(list));
      }

      function renderOutlineItems(container, filterText) {
        var file = state.selectedFile ? FILE_BY_PATH[state.selectedFile] : null;
        if (!file) {
          container.innerHTML = '<div class="tree-empty">Open a file to view symbols.</div>';
          return;
        }
        var q = (filterText || "").trim().toLowerCase();
        var syms = (file.exports || []).filter(function (s) {
          return !q || s.name.toLowerCase().indexOf(q) !== -1 || s.kind.toLowerCase().indexOf(q) !== -1;
        });
        if (syms.length === 0) {
          container.innerHTML = '<div class="tree-empty">No exported symbols found.</div>';
          return;
        }
        container.innerHTML = syms.map(function (sym) {
          return '<div class="outline-item" data-line="' + sym.line + '" title="' + escapeHTML(sym.kind + " " + sym.name + " (Ln " + sym.line + ")") + '">' +
            symIconHTML(sym.kind) +
            '<span class="outline-name">' + escapeHTML(sym.name) + "</span>" +
            '<span class="outline-ln">' + sym.line + "</span>" +
          "</div>";
        }).join("");
      }

      function renderSearchResults() {
        var rawQ = state.searchQuery;
        if (!rawQ || rawQ.trim().length === 0) {
          elSearchSummary.textContent = "Type to search across generated files.";
          elSearchResults.innerHTML = "";
          return;
        }

        var re;
        try {
          var pattern = state.useRegex ? rawQ : rawQ.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
          re = new RegExp(pattern, state.matchCase ? "g" : "gi");
        } catch (err) {
          elSearchSummary.textContent = "Invalid regex: " + err.message;
          elSearchResults.innerHTML = "";
          return;
        }

        var totalHits = 0;
        var matchedFiles = 0;
        var maxTotal = 250;
        var html = "";

        for (var i = 0; i < FILES.length && totalHits < maxTotal; i++) {
          var f = FILES[i];
          var lines = f.content.split("\n");
          var fileHits = [];
          for (var li = 0; li < lines.length && totalHits + fileHits.length < maxTotal; li++) {
            re.lastIndex = 0;
            if (re.test(lines[li])) {
              fileHits.push({ line: li + 1, text: lines[li] });
            }
          }
          if (fileHits.length === 0) continue;
          matchedFiles++;
          totalHits += fileHits.length;

          var shortName = f.path.split("/").pop();
          html += '<div class="sr-file" data-open-file="' + escapeHTML(f.path) + '" title="' + escapeHTML(f.path) + '">' +
            fileIconHTML(f.category) +
            '<span class="sr-file-name">' + escapeHTML(shortName) + "</span>" +
            '<span class="sr-file-count">' + fileHits.length + "</span>" +
          "</div>";

          fileHits.forEach(function (h) {
            re.lastIndex = 0;
            var snippet = escapeHTML(h.text.trim().slice(0, 140));
            try {
              var hlRe = new RegExp(state.useRegex ? rawQ : escapeHTML(rawQ).replace(/[.*+?^${}()|[\]\\]/g, "\\$&"), state.matchCase ? "g" : "gi");
              snippet = snippet.replace(hlRe, '<mark class="hl-match">$&</mark>');
            } catch (e) {}
            html += '<div class="sr-hit" data-open-file="' + escapeHTML(f.path) + '" data-open-line="' + h.line + '">' +
              '<span class="sr-ln">' + h.line + "</span>" +
              '<span class="sr-snippet">' + snippet + "</span>" +
            "</div>";
          });
        }

        if (totalHits === 0) {
          elSearchSummary.textContent = "No results found.";
          elSearchResults.innerHTML = "";
        } else {
          var suffix = totalHits >= maxTotal ? "+" : "";
          elSearchSummary.textContent = totalHits + suffix + " results in " + matchedFiles + " files";
          elSearchResults.innerHTML = html;
        }
      }

      function renderOverview() {
        var c = META.counts || {};
        var cards = [
          { label: "Total Files", val: FILES.length, cat: "all", dot: "runtime" },
          { label: "Controller Actions", val: c.actions || 0, cat: "actions", dot: "actions" },
          { label: "Named Routes", val: c.routes || 0, cat: "routes", dot: "routes" },
          { label: "TypeScript Types", val: c.Types || 0, cat: "types", dot: "types" },
          { label: "Zod Schemas", val: c.schemas || 0, cat: "schemas", dot: "schemas" }
        ];

        elOverviewPane.innerHTML =
          "<h1>Goravel Wayfinder Explorer</h1>" +
          '<p class="overview-sub">Browse generated TypeScript actions, named routes, models, Zod schemas, and runtime helpers.</p>' +
          '<div class="stat-grid">' +
          cards.map(function (card) {
            return '<div class="stat-card" data-jump-cat="' + card.cat + '">' +
              '<div class="stat-label"><span class="cat-dot cat-' + card.dot + '"></span>' + card.label + "</div>" +
              '<div class="stat-val">' + card.val + "</div>" +
            "</div>";
          }).join("") +
          "</div>" +
          '<div class="welcome-grid">' +
            '<div class="meta-card">' +
              "<h2>Generation Metadata</h2>" +
              '<div class="meta-grid">' +
                '<div class="meta-item"><span class="meta-key">Output Path</span><span class="meta-val">' + escapeHTML(META.outputPath || "-") + "</span></div>" +
                '<div class="meta-item"><span class="meta-key">Module Prefix</span><span class="meta-val">' + escapeHTML(META.modulePrefix || "-") + "</span></div>" +
                '<div class="meta-item"><span class="meta-key">Generated At (UTC)</span><span class="meta-val">' + escapeHTML(META.generatedAt || "-") + "</span></div>" +
                '<div class="meta-item"><span class="meta-key">Form Variants</span><span class="meta-val">' + (META.withForm ? "enabled" : "disabled") + "</span></div>" +
                '<div class="meta-item"><span class="meta-key">HTTP Helpers</span><span class="meta-val">' + (META.withHttp ? "enabled" : "disabled") + "</span></div>" +
                '<div class="meta-item"><span class="meta-key">Normalized Routes</span><span class="meta-val">' + ROUTES.length + "</span></div>" +
              "</div>" +
            "</div>" +
            '<div class="meta-card">' +
              "<h2>Keyboard Shortcuts</h2>" +
              '<div class="shortcut-row"><span>Quick Open File</span><kbd>Ctrl+P</kbd></div>' +
              '<div class="shortcut-row"><span>Command Palette</span><kbd>Ctrl+Shift+P</kbd></div>' +
              '<div class="shortcut-row"><span>Go to Symbol</span><kbd>Ctrl+Shift+O</kbd></div>' +
              '<div class="shortcut-row"><span>Search in All Files</span><kbd>Ctrl+Shift+F</kbd></div>' +
              '<div class="shortcut-row"><span>Toggle Side Bar</span><kbd>Ctrl+B</kbd></div>' +
              '<div class="shortcut-row"><span>Go to Definition</span><kbd>F12</kbd></div>' +
              '<div class="shortcut-row"><span>Split Editor Right</span><kbd>Ctrl+\\</kbd></div>' +
              '<div class="shortcut-row"><span>Toggle Bottom Panel</span><kbd>Ctrl+J</kbd></div>' +
            "</div>" +
          "</div>" +
          (state.recentFiles.length > 0
            ? '<div class="meta-card" style="margin-top:16px;"><h2>Recently Opened</h2><div class="recent-list">' +
              state.recentFiles.map(function (fp) {
                var f = FILE_BY_PATH[fp];
                if (!f) return "";
                return '<div class="recent-item" data-open-recent="' + escapeHTML(fp) + '">' +
                  '<div class="recent-left">' + fileIconHTML(f.category) + '<span class="recent-name">' + escapeHTML(fp.split("/").pop()) + "</span></div>" +
                  '<span class="recent-path">' + escapeHTML(fp) + "</span>" +
                "</div>";
              }).join("") +
              "</div></div>"
            : "");
      }

      function currentMonacoTheme() {
        return (document.documentElement.getAttribute("data-theme") || "dark") === "dark"
          ? "wayfinder-dark"
          : "wayfinder-light";
      }

      function resolveRelativeImport(fromPath, spec) {
        if (!spec || spec[0] !== ".") return null;
        var baseParts = fromPath.split("/").slice(0, -1);
        var relParts = spec.split("/");
        for (var i = 0; i < relParts.length; i++) {
          var p = relParts[i];
          if (!p || p === ".") continue;
          if (p === "..") {
            baseParts.pop();
          } else {
            baseParts.push(p);
          }
        }
        var base = baseParts.join("/");
        var candidates = [base, base + ".ts", base + "/index.ts"];
        for (var j = 0; j < candidates.length; j++) {
          if (FILE_BY_PATH[candidates[j]]) return candidates[j];
        }
        return null;
      }

      var FILE_IMPORTS_CACHE = {};
      var FILE_SYMBOLS_CACHE = {};
      var GLOBAL_EXPORTS = {};
      FILES.forEach(function (f) {
        var map = {};
        (f.exports || []).forEach(function (sym) {
          map[sym.name] = sym;
          if (!GLOBAL_EXPORTS[sym.name]) GLOBAL_EXPORTS[sym.name] = [];
          GLOBAL_EXPORTS[sym.name].push({ path: f.path, sym: sym });
        });
        FILE_SYMBOLS_CACHE[f.path] = map;
      });

      function getFileImports(filePath) {
        if (FILE_IMPORTS_CACHE[filePath]) return FILE_IMPORTS_CACHE[filePath];
        var file = FILE_BY_PATH[filePath];
        var map = {};
        if (file) {
          var content = file.content;
          var re = /import\s+(?:type\s+)?([\s\S]*?)\s+from\s+['"]([^'"]+)['"]/g;
          var match;
          while ((match = re.exec(content)) !== null) {
            var clause = match[1].trim();
            var spec = match[2].trim();
            var resolved = resolveRelativeImport(filePath, spec);
            if (!resolved) continue;

            var braceMatch = clause.match(/\{([\s\S]*?)\}/);
            if (braceMatch) {
              braceMatch[1].split(",").forEach(function (part) {
                var p = part.replace(/^type\s+/, "").trim();
                if (!p) return;
                var asParts = p.split(/\s+as\s+/);
                var origName = asParts[0].trim();
                var localName = (asParts[1] || origName).trim();
                if (localName) {
                  map[localName] = { path: resolved, origName: origName };
                }
              });
            }

            var nsMatch = clause.match(/\*\s+as\s+([A-Za-z_$][A-Za-z0-9_$]*)/);
            if (nsMatch) {
              map[nsMatch[1]] = { path: resolved, origName: null, isNamespace: true };
            }

            var defClause = clause.replace(/\{[\s\S]*?\}/, "").replace(/\*\s+as\s+[A-Za-z_$][A-Za-z0-9_$]*/, "").replace(/,/g, "").trim();
            if (/^[A-Za-z_$][A-Za-z0-9_$]*$/.test(defClause)) {
              map[defClause] = { path: resolved, origName: null, isDefault: true };
            }
          }
        }
        FILE_IMPORTS_CACHE[filePath] = map;
        return map;
      }

      function extractDeclarationSnippet(filePath, lineNum) {
        var file = FILE_BY_PATH[filePath];
        if (!file) return "";
        var lines = file.content.split("\n");
        var idx = Math.max(0, Math.min(lines.length - 1, (lineNum || 1) - 1));

        var start = idx;
        var scan = idx - 1;
        while (scan >= 0) {
          var t = lines[scan].trim();
          if (t === "" && scan < idx - 1) break;
          if (t.indexOf("//") === 0 || t.indexOf("/*") === 0 || t.indexOf("*") === 0 || t.indexOf("*/") !== -1) {
            start = scan;
            scan--;
          } else {
            break;
          }
        }

        var end = idx;
        var depth = 0;
        var sawOpen = false;
        var maxEnd = Math.min(lines.length - 1, idx + 18);
        for (var i = idx; i <= maxEnd; i++) {
          var l = lines[i];
          end = i;
          for (var c = 0; c < l.length; c++) {
            if (l[c] === "{" || l[c] === "(") { depth++; sawOpen = true; }
            else if (l[c] === "}" || l[c] === ")") { depth--; }
          }
          if (sawOpen && depth <= 0) break;
          if (!sawOpen && i > idx && l.trim() === "") { end = i - 1; break; }
          if (!sawOpen && /;\s*$/.test(l)) break;
        }

        var snippet = lines.slice(start, end + 1).join("\n");
        if (end < lines.length - 1 && sawOpen && depth > 0) {
          snippet += "\n    // ...";
        }
        return snippet;
      }

      function resolveSymbolAtPosition(model, position) {
        var wordInfo = model.getWordAtPosition(position);
        if (!wordInfo || !wordInfo.word) return null;
        var word = wordInfo.word;
        var curPath = model.uri.path.replace(/^\/+/, "");
        var lineText = model.getLineContent(position.lineNumber);
        var imports = getFileImports(curPath);

        var beforeWord = lineText.slice(0, wordInfo.startColumn - 1);
        var nsMatch = beforeWord.match(/([A-Za-z_$][A-Za-z0-9_$]*)\.\s*$/);
        if (nsMatch) {
          var nsName = nsMatch[1];
          var nsImp = imports[nsName];
          if (nsImp && FILE_BY_PATH[nsImp.path]) {
            var targetSyms = FILE_SYMBOLS_CACHE[nsImp.path] || {};
            if (targetSyms[word]) {
              return { path: nsImp.path, sym: targetSyms[word], wordInfo: wordInfo };
            }
            return { path: nsImp.path, sym: null, wordInfo: wordInfo };
          }
        }

        if (imports[word]) {
          var imp = imports[word];
          if (imp.origName) {
            var syms = FILE_SYMBOLS_CACHE[imp.path] || {};
            return { path: imp.path, sym: syms[imp.origName] || null, wordInfo: wordInfo };
          }
          return { path: imp.path, sym: null, wordInfo: wordInfo };
        }

        var localSyms = FILE_SYMBOLS_CACHE[curPath] || {};
        if (localSyms[word]) {
          return { path: curPath, sym: localSyms[word], wordInfo: wordInfo };
        }

        var globalHits = GLOBAL_EXPORTS[word];
        if (globalHits && globalHits.length === 1) {
          return { path: globalHits[0].path, sym: globalHits[0].sym, wordInfo: wordInfo };
        }
        return null;
      }

      function getOrCreateMonacoModel(filePath) {
        if (!window.monaco || !FILE_BY_PATH[filePath]) return null;
        var model = monacoModels[filePath];
        if (!model) {
          var uri = window.monaco.Uri.parse("file:///" + filePath);
          model = window.monaco.editor.getModel(uri) ||
            window.monaco.editor.createModel(FILE_BY_PATH[filePath].content, "typescript", uri);
          monacoModels[filePath] = model;
        }
        return model;
      }

      function updateStatusEngine() {
        if (!elStatusEngine) return;
        if (monacoState === "ready") {
          elStatusEngine.innerHTML = '<span class="status-dot ready"></span>Monaco Ready';
          elStatusBar.classList.remove("offline");
        } else if (monacoState === "failed") {
          elStatusEngine.innerHTML = '<span class="status-dot fallback"></span>Offline Viewer';
          elStatusBar.classList.add("offline");
        } else {
          elStatusEngine.innerHTML = '<span class="status-dot"></span>Loading Monaco...';
          elStatusBar.classList.remove("offline");
        }
      }

      function renderEditorTabs() {
        elEditorTabs.innerHTML = state.openTabs.map(function (fp) {
          var f = FILE_BY_PATH[fp];
          if (!f) return "";
          var parts = fp.split("/");
          var label = parts[parts.length - 1];
          if (label === "index.ts" && parts.length > 1) {
            label = parts[parts.length - 2] + "/index.ts";
          }
          var active = state.selectedFile === fp ? " active" : "";
          return '<div class="editor-tab' + active + '" data-tab-file="' + escapeHTML(fp) + '" title="' + escapeHTML(fp) + '">' +
            fileIconHTML(f.category) +
            '<span class="editor-tab-name">' + escapeHTML(label) + "</span>" +
            '<button class="editor-tab-close" data-close-tab="' + escapeHTML(fp) + '" title="Close tab">&times;</button>' +
          "</div>";
        }).join("");
      }

      function renderBreadcrumbs(file) {
        var parts = file.path.split("/");
        elBcPath.innerHTML = parts.map(function (seg, idx) {
          var isLast = idx === parts.length - 1;
          var cls = "bc-seg" + (isLast ? " last clickable" : "");
          var attr = isLast ? ' data-bc-action="siblings"' : "";
          return (idx > 0 ? '<span class="bc-sep">&#x203A;</span>' : "") +
            '<span class="' + cls + '"' + attr + ">" + escapeHTML(seg) + "</span>";
        }).join("") +
          ((file.exports && file.exports.length > 0)
            ? '<span class="bc-sep">&#x203A;</span><span class="bc-seg clickable" data-bc-action="symbols">symbols (' + file.exports.length + ")</span>"
            : "");
        elViewerMeta.textContent = file.lines + " lines · " + formatBytes(file.size);
      }

      function closeTab(filePath) {
        var idx = state.openTabs.indexOf(filePath);
        if (idx === -1) return;
        state.openTabs.splice(idx, 1);
        if (state.selectedFile === filePath) {
          var next = state.openTabs[idx] || state.openTabs[idx - 1] || null;
          selectFile(next);
        } else {
          renderEditorTabs();
        }
      }

      function initMonaco() {
        window.MonacoEnvironment = {
          getWorkerUrl: function () {
            var workerSrc =
              "self.MonacoEnvironment = { baseUrl: '" + MONACO_CDN + "/' };" +
              "importScripts('" + MONACO_CDN + "/vs/base/worker/workerMain.js');";
            return URL.createObjectURL(new Blob([workerSrc], { type: "text/javascript" }));
          }
        };

        var loader = document.createElement("script");
        loader.src = MONACO_CDN + "/vs/loader.js";
        loader.async = true;
        loader.onerror = function () {
          monacoState = "failed";
          updateStatusEngine();
        };
        loader.onload = function () {
          if (typeof window.require !== "function") {
            monacoState = "failed";
            updateStatusEngine();
            return;
          }
          window.require.config({ paths: { vs: MONACO_CDN + "/vs" } });
          window.require(["vs/editor/editor.main"], function () {
            if (!window.monaco) {
              monacoState = "failed";
              updateStatusEngine();
              return;
            }
            var m = window.monaco;

            m.editor.defineTheme("wayfinder-light", {
              base: "vs",
              inherit: true,
              rules: [],
              colors: {
                "editor.background": "#ffffff",
                "editorGutter.background": "#ffffff",
                "editor.lineHighlightBackground": "#005fb80d"
              }
            });
            m.editor.defineTheme("wayfinder-dark", {
              base: "vs-dark",
              inherit: true,
              rules: [],
              colors: {
                "editor.background": "#1f1f1f",
                "editorGutter.background": "#1f1f1f",
                "editor.lineHighlightBackground": "#2a2d2e80"
              }
            });

            var tsDefaults = m.languages.typescript.typescriptDefaults;
            tsDefaults.setCompilerOptions({
              target: m.languages.typescript.ScriptTarget.ESNext,
              module: m.languages.typescript.ModuleKind.ESNext,
              moduleResolution: m.languages.typescript.ModuleResolutionKind.NodeJs,
              allowNonTsExtensions: true,
              noEmit: true,
              esModuleInterop: true
            });
            tsDefaults.setDiagnosticsOptions({
              noSemanticValidation: true,
              noSyntaxValidation: false
            });

            var BT = "\x60";
            var BT3 = BT + BT + BT;
            m.languages.registerHoverProvider("typescript", {
              provideHover: function (model, position) {
                var resolved = resolveSymbolAtPosition(model, position);
                if (!resolved || !FILE_BY_PATH[resolved.path]) return null;
                var file = FILE_BY_PATH[resolved.path];
                var range = new m.Range(
                  position.lineNumber,
                  resolved.wordInfo.startColumn,
                  position.lineNumber,
                  resolved.wordInfo.endColumn
                );
                if (resolved.sym) {
                  var snippet = extractDeclarationSnippet(resolved.path, resolved.sym.line);
                  return {
                    range: range,
                    contents: [
                      { value: "**" + resolved.sym.kind + "** " + BT + resolved.sym.name + BT + " — " + BT + resolved.path + ":" + resolved.sym.line + BT },
                      { value: BT3 + "typescript\n" + snippet + "\n" + BT3 }
                    ]
                  };
                }
                var exportNames = (file.exports || []).slice(0, 8).map(function (s) { return s.name; });
                return {
                  range: range,
                  contents: [
                    { value: "**module** " + BT + resolved.path + BT + " (" + file.category + ")" },
                    { value: exportNames.length ? "Exports: " + exportNames.map(function (n) { return BT + n + BT; }).join(", ") : file.lines + " lines" }
                  ]
                };
              }
            });

            m.languages.registerDefinitionProvider("typescript", {
              provideDefinition: function (model, position) {
                var resolved = resolveSymbolAtPosition(model, position);
                if (!resolved || !FILE_BY_PATH[resolved.path]) return null;
                var targetModel = getOrCreateMonacoModel(resolved.path);
                if (!targetModel) return null;
                var line = resolved.sym ? resolved.sym.line : 1;
                var col = 1;
                var endCol = 1;
                if (resolved.sym) {
                  var lineStr = targetModel.getLineContent(line);
                  var idx = lineStr.indexOf(resolved.sym.name);
                  if (idx !== -1) {
                    col = idx + 1;
                    endCol = col + resolved.sym.name.length;
                  }
                }
                return {
                  uri: targetModel.uri,
                  range: new m.Range(line, col, line, endCol)
                };
              }
            });

            m.languages.registerReferenceProvider("typescript", {
              provideReferences: function (model, position) {
                var wordInfo = model.getWordAtPosition(position);
                if (!wordInfo || !wordInfo.word || wordInfo.word.length < 2) return [];
                var word = wordInfo.word;
                var escaped = word.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
                var re = new RegExp("\\b" + escaped + "\\b", "g");
                var refs = [];
                for (var fi = 0; fi < FILES.length && refs.length < 100; fi++) {
                  var f = FILES[fi];
                  if (f.content.indexOf(word) === -1) continue;
                  var fLines = f.content.split("\n");
                  var targetModel = null;
                  for (var li = 0; li < fLines.length && refs.length < 100; li++) {
                    if (fLines[li].indexOf(word) === -1) continue;
                    re.lastIndex = 0;
                    var match;
                    while ((match = re.exec(fLines[li])) !== null && refs.length < 100) {
                      if (!targetModel) targetModel = getOrCreateMonacoModel(f.path);
                      if (!targetModel) break;
                      refs.push({
                        uri: targetModel.uri,
                        range: new m.Range(li + 1, match.index + 1, li + 1, match.index + 1 + word.length)
                      });
                    }
                  }
                }
                return refs;
              }
            });

            m.languages.registerDocumentSymbolProvider("typescript", {
              provideDocumentSymbols: function (model) {
                var curPath = model.uri.path.replace(/^\/+/, "");
                var file = FILE_BY_PATH[curPath];
                if (!file || !file.exports) return [];
                var kindMap = {
                  "function": m.languages.SymbolKind.Function,
                  "interface": m.languages.SymbolKind.Interface,
                  "type": m.languages.SymbolKind.TypeParameter,
                  "enum": m.languages.SymbolKind.Enum,
                  "class": m.languages.SymbolKind.Class,
                  "const": m.languages.SymbolKind.Constant
                };
                return file.exports.map(function (sym) {
                  var ln = Math.min(sym.line, model.getLineCount());
                  var endCol = model.getLineMaxColumn(ln);
                  var r = new m.Range(ln, 1, ln, endCol);
                  return {
                    name: sym.name,
                    detail: sym.kind,
                    kind: kindMap[sym.kind] || m.languages.SymbolKind.Variable,
                    tags: [],
                    range: r,
                    selectionRange: r
                  };
                });
              }
            });

            m.languages.registerLinkProvider("typescript", {
              provideLinks: function (model) {
                var curPath = model.uri.path.replace(/^\/+/, "");
                var links = [];
                var importRe = /(?:from|import)\s+['"](\.[^'"]+)['"]/g;
                var lineCount = model.getLineCount();
                for (var ln = 1; ln <= lineCount; ln++) {
                  var line = model.getLineContent(ln);
                  importRe.lastIndex = 0;
                  var match;
                  while ((match = importRe.exec(line)) !== null) {
                    var spec = match[1];
                    var resolved = resolveRelativeImport(curPath, spec);
                    if (!resolved) continue;
                    var specIdx = line.indexOf(spec, match.index);
                    if (specIdx === -1) continue;
                    links.push({
                      range: new m.Range(ln, specIdx + 1, ln, specIdx + 1 + spec.length),
                      tooltip: "Open " + resolved,
                      url: "wayfinder://open/" + encodeURIComponent(resolved)
                    });
                  }
                }
                return { links: links };
              },
              resolveLink: function (link) { return link; }
            });

            if (typeof m.editor.registerEditorOpener === "function") {
              m.editor.registerEditorOpener({
                openCodeEditor: function (_source, resource, selectionOrPosition) {
                  var targetPath = resource.path.replace(/^\/+/, "");
                  if (resource.scheme === "wayfinder") {
                    targetPath = decodeURIComponent(resource.path.replace(/^\/+/, ""));
                  }
                  if (!FILE_BY_PATH[targetPath]) return false;
                  var line = null;
                  if (selectionOrPosition) {
                    line = selectionOrPosition.startLineNumber || selectionOrPosition.lineNumber || null;
                  }
                  selectFile(targetPath, line);
                  return true;
                }
              });
            }

            monacoEditor = m.editor.create(elMonacoContainer, {
              value: "",
              language: "typescript",
              theme: currentMonacoTheme(),
              readOnly: true,
              automaticLayout: true,
              minimap: { enabled: state.minimap },
              stickyScroll: { enabled: state.stickyScroll },
              lineNumbers: state.lineNumbers ? "on" : "off",
              scrollBeyondLastLine: false,
              renderLineHighlight: "line",
              fontSize: state.fontSize,
              lineHeight: Math.round(state.fontSize * 1.58),
              tabSize: 4,
              wordWrap: state.wordWrap,
              padding: { top: 8, bottom: 20 },
              smoothScrolling: true,
              bracketPairColorization: { enabled: true },
              links: true,
              folding: true,
              guides: { indentation: true, bracketPairs: true }
            });

            monacoEditor.onDidChangeCursorPosition(function (e) {
              if (elStatusCursor && e.position) {
                elStatusCursor.textContent = "Ln " + e.position.lineNumber + ", Col " + e.position.column;
              }
            });

            monacoEditor.onMouseDown(function (e) {
              if (
                e.target &&
                e.target.type === m.editor.MouseTargetType.GUTTER_LINE_NUMBERS &&
                e.target.position &&
                state.selectedFile
              ) {
                selectFile(state.selectedFile, e.target.position.lineNumber);
              }
            });

            var origOpener = monacoEditor.getContribution("editor.linkDetector");
            if (origOpener && origOpener.openerService && typeof origOpener.openerService.open === "function") {
              var prevOpen = origOpener.openerService.open.bind(origOpener.openerService);
              origOpener.openerService.open = function (target) {
                var targetStr = String(target || "");
                if (targetStr.indexOf("wayfinder://open/") === 0) {
                  var fp = decodeURIComponent(targetStr.slice("wayfinder://open/".length));
                  if (FILE_BY_PATH[fp]) {
                    selectFile(fp);
                    return Promise.resolve(true);
                  }
                }
                return prevOpen(target);
              };
            }

            setTimeout(function () {
              var libs = FILES.map(function (f) {
                return { content: f.content, filePath: "file:///" + f.path };
              });
              tsDefaults.setExtraLibs(libs);
            }, 250);

            monacoState = "ready";
            updateStatusEngine();
            if (state.view === "explorer" && state.selectedFile) {
              renderFileViewer();
            }
          }, function () {
            monacoState = "failed";
            updateStatusEngine();
          });
        };
        document.head.appendChild(loader);
      }

      function renderFileViewer() {
        var file = state.selectedFile ? FILE_BY_PATH[state.selectedFile] : null;
        if (!file) {
          elOverviewPane.classList.remove("hidden");
          elFileViewerPane.classList.add("hidden");
          renderOverview();
          return;
        }

        elOverviewPane.classList.add("hidden");
        elFileViewerPane.classList.remove("hidden");
        renderEditorTabs();
        renderBreadcrumbs(file);

        if (monacoState === "ready" && monacoEditor && window.monaco) {
          elCodeScroll.classList.add("hidden");
          elMonacoContainer.classList.remove("hidden");

          var model = getOrCreateMonacoModel(file.path);
          if (monacoEditor.getModel() !== model) {
            monacoEditor.setModel(model);
          }

          monacoEditor.layout();
          if (state.highlightLine) {
            var ln = state.highlightLine;
            monacoDecorations = monacoEditor.deltaDecorations(monacoDecorations, [
              {
                range: new window.monaco.Range(ln, 1, ln, 1),
                options: { isWholeLine: true, className: "monaco-line-hl" }
              }
            ]);
            monacoEditor.setPosition({ lineNumber: ln, column: 1 });
            monacoEditor.revealLineInCenter(ln);
          } else {
            monacoDecorations = monacoEditor.deltaDecorations(monacoDecorations, []);
            monacoEditor.setScrollTop(0);
          }
          return;
        }

        elMonacoContainer.classList.add("hidden");
        elCodeScroll.classList.remove("hidden");
        elCodeScroll.classList.toggle("wrap", state.wordWrap === "on");

        var lines = file.content.split("\n");
        if (lines.length > 1 && lines[lines.length - 1] === "") lines.pop();
        var q = state.searchQuery.trim();
        var rows = new Array(lines.length);
        for (var i = 0; i < lines.length; i++) {
          var lineNum = i + 1;
          var cls = state.highlightLine === lineNum ? "code-line highlight" : "code-line";
          rows[i] = '<tr class="' + cls + '" id="L' + lineNum + '">' +
            '<td class="code-ln" data-line="' + lineNum + '">' + lineNum + "</td>" +
            '<td class="code-src">' + highlightTSLine(lines[i], q) + "</td>" +
          "</tr>";
        }
        elCodeBody.innerHTML = rows.join("");
        elCodeBody.style.fontSize = state.fontSize + "px";

        if (state.highlightLine) {
          var row = document.getElementById("L" + state.highlightLine);
          if (row) row.scrollIntoView({ block: "center" });
        } else {
          elCodeScroll.scrollTop = 0;
        }
      }

      function highlightURLParams(url) {
        return escapeHTML(url).replace(/(\{[^}]+\}|\*[A-Za-z0-9_]+)/g, '<span class="url-param">$1</span>');
      }

      function renderRoutesToolbar() {
        var methodCounts = { ALL: ROUTES.length };
        ROUTES.forEach(function (r) {
          (r.methods || []).forEach(function (m) {
            methodCounts[m] = (methodCounts[m] || 0) + 1;
          });
        });

        var order = ["ALL", "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"];
        var buttonsHTML = order
          .filter(function (m) { return m === "ALL" || methodCounts[m] > 0; })
          .map(function (m) {
            var active = state.methodFilter === m ? " active" : "";
            return '<button class="cat-pill' + active + '" data-method="' + m + '">' +
              m + ' <span class="n">' + (methodCounts[m] || 0) + "</span></button>";
          })
          .join("");

        var existingInput = document.getElementById("routesSearchInput");
        var keepFocus = existingInput && document.activeElement === existingInput;
        var selStart = keepFocus ? existingInput.selectionStart : null;

        elRoutesToolbar.innerHTML = buttonsHTML +
          '<input type="search" id="routesSearchInput" class="routes-search" placeholder="Filter routes by path, name, handler..." value="' + escapeHTML(state.routeQuery) + '" />';

        var nextInput = document.getElementById("routesSearchInput");
        nextInput.addEventListener("input", function () {
          state.routeQuery = nextInput.value;
          renderRoutesRows();
        });
        if (keepFocus) {
          nextInput.focus();
          if (selStart !== null) nextInput.setSelectionRange(selStart, selStart);
        }
      }

      function renderRoutesRows() {
        var q = state.routeQuery.trim().toLowerCase();
        var rows = ROUTES.filter(function (r) {
          if (state.methodFilter !== "ALL" && (r.methods || []).indexOf(state.methodFilter) === -1) {
            return false;
          }
          if (!q) return true;
          var hay = [
            (r.methods || []).join(" "),
            r.url || "",
            r.name || "",
            r.handler || "",
            r.domain || "",
            r.requestType || "",
            r.responseType || ""
          ].join(" ").toLowerCase();
          return hay.indexOf(q) !== -1;
        });

        if (rows.length === 0) {
          elRoutesBody.innerHTML = '<tr><td colspan="6" class="tree-empty">No routes match your filter.</td></tr>';
          return;
        }

        elRoutesBody.innerHTML = rows.map(function (r) {
          var methodsHTML = '<div class="method-list">' +
            (r.methods || []).map(function (m) {
              return '<span class="method-badge m-' + escapeHTML(m) + '">' + escapeHTML(m) + "</span>";
            }).join("") +
          "</div>";

          var urlDisplay = (r.domain ? "//" + r.domain : "") + (r.url || "");
          var typesDisplay = (r.requestType || r.responseType)
            ? escapeHTML(r.requestType || "void") + " &rarr; " + escapeHTML(r.responseType || "unknown")
            : "&mdash;";

          var links = "";
          if (r.actionFile) {
            links += '<button class="jump-btn" data-open-file="' + escapeHTML(r.actionFile) + '">Action</button>';
          }
          if (r.routeFile) {
            links += '<button class="jump-btn" data-open-file="' + escapeHTML(r.routeFile) + '">Route</button>';
          }

          return "<tr>" +
            "<td>" + methodsHTML + "</td>" +
            '<td class="url-cell">' + highlightURLParams(urlDisplay) + "</td>" +
            '<td class="mono-muted">' + escapeHTML(r.name || "-") + "</td>" +
            '<td class="mono-muted">' + escapeHTML(r.handler || "-") + "</td>" +
            '<td class="mono-muted">' + typesDisplay + "</td>" +
            '<td><div class="jump-links">' + (links || "&mdash;") + "</div></td>" +
          "</tr>";
        }).join("");
      }

      function renderRoutesTable() {
        renderRoutesToolbar();
        renderRoutesRows();
      }

      function expandAncestors(filePath) {
        var parts = filePath.split("/");
        var acc = "";
        for (var i = 0; i < parts.length - 1; i++) {
          acc = acc ? acc + "/" + parts[i] : parts[i];
          state.openDirs[acc] = true;
        }
      }

      var isNavigatingHistory = false;
      function updateNavButtons() {
        elBtnNavBack.disabled = state.historyIdx <= 0;
        elBtnNavFwd.disabled = state.historyIdx >= state.history.length - 1;
      }

      function selectFile(filePath, line) {
        state.view = "explorer";
        state.selectedFile = FILE_BY_PATH[filePath] ? filePath : null;
        state.highlightLine = line || null;
        if (state.selectedFile) {
          if (state.openTabs.indexOf(state.selectedFile) === -1) {
            state.openTabs.push(state.selectedFile);
          }
          state.recentFiles = [state.selectedFile].concat(
            state.recentFiles.filter(function (fp) { return fp !== state.selectedFile; })
          ).slice(0, 8);
          try { localStorage.setItem("wayfinder-explorer-recent", JSON.stringify(state.recentFiles)); } catch (e) {}

          if (!isNavigatingHistory) {
            var entry = { file: state.selectedFile, line: state.highlightLine };
            var cur = state.history[state.historyIdx];
            if (!cur || cur.file !== entry.file || cur.line !== entry.line) {
              state.history = state.history.slice(0, state.historyIdx + 1);
              state.history.push(entry);
              if (state.history.length > 50) state.history.shift();
              state.historyIdx = state.history.length - 1;
            }
          }

          expandAncestors(state.selectedFile);
          var hash = "#file=" + encodeURIComponent(state.selectedFile);
          if (line) hash += "&L=" + line;
          history.replaceState(null, "", hash);
        } else {
          history.replaceState(null, "", "#overview");
        }
        updateNavButtons();
        render();
      }

      function setView(view) {
        state.view = view;
        if (view === "routes") {
          history.replaceState(null, "", "#routes");
        } else if (state.selectedFile) {
          history.replaceState(null, "", "#file=" + encodeURIComponent(state.selectedFile));
        } else {
          history.replaceState(null, "", "#overview");
        }
        render();
      }

      function toggleSidebar(forceState) {
        state.sidebarOpen = typeof forceState === "boolean" ? forceState : !state.sidebarOpen;
        elSidebar.classList.toggle("collapsed", !state.sidebarOpen);
        elToggleSidebarBtn.classList.toggle("active", state.sidebarOpen);
        if (monacoState === "ready" && monacoEditor) {
          setTimeout(function () { monacoEditor.layout(); }, 0);
        }
      }

      function setSidebarView(sv) {
        if (state.view === "explorer" && state.sidebarView === sv && state.sidebarOpen) {
          toggleSidebar(false);
          return;
        }
        state.view = "explorer";
        state.sidebarView = sv;
        toggleSidebar(true);
        render();
        if (sv === "search") {
          setTimeout(function () { elGlobalSearchInput.focus(); elGlobalSearchInput.select(); }, 0);
        } else if (sv === "outline") {
          setTimeout(function () { elOutlineFilterInput.focus(); }, 0);
        }
      }

      function renderSplitEditor() {
        elToggleSplitBtn.classList.toggle("active", state.splitOpen);
        elSplitResizer.classList.toggle("hidden", !state.splitOpen);
        elSplitEditorPane.classList.toggle("hidden", !state.splitOpen);
        if (!state.splitOpen) return;

        var fp = state.splitFile && FILE_BY_PATH[state.splitFile] ? state.splitFile : state.selectedFile;
        state.splitFile = fp;
        var file = fp ? FILE_BY_PATH[fp] : null;
        if (!file) {
          elSplitTitle.textContent = "No file selected";
          elSplitMonacoContainer.classList.add("hidden");
          elSplitCodeScroll.classList.remove("hidden");
          elSplitCodeBody.innerHTML = '<tr><td class="tree-empty">Select a file to compare side by side.</td></tr>';
          return;
        }
        elSplitTitle.innerHTML = fileIconHTML(file.category) + '<span>' + escapeHTML(file.path) + "</span>";

        if (monacoState === "ready" && window.monaco) {
          elSplitCodeScroll.classList.add("hidden");
          elSplitMonacoContainer.classList.remove("hidden");
          if (!splitMonacoEditor) {
            splitMonacoEditor = window.monaco.editor.create(elSplitMonacoContainer, {
              value: "",
              language: "typescript",
              theme: currentMonacoTheme(),
              readOnly: true,
              automaticLayout: true,
              minimap: { enabled: false },
              stickyScroll: { enabled: state.stickyScroll },
              lineNumbers: state.lineNumbers ? "on" : "off",
              scrollBeyondLastLine: false,
              fontSize: state.fontSize,
              lineHeight: Math.round(state.fontSize * 1.58),
              wordWrap: state.wordWrap,
              padding: { top: 8, bottom: 20 }
            });
          }
          var model = getOrCreateMonacoModel(file.path);
          if (model && splitMonacoEditor.getModel() !== model) splitMonacoEditor.setModel(model);
          splitMonacoEditor.layout();
          return;
        }

        elSplitMonacoContainer.classList.add("hidden");
        elSplitCodeScroll.classList.remove("hidden");
        elSplitCodeScroll.classList.toggle("wrap", state.wordWrap === "on");
        var lines = file.content.split("\n");
        if (lines.length > 1 && lines[lines.length - 1] === "") lines.pop();
        elSplitCodeBody.innerHTML = lines.map(function (l, i) {
          return '<tr class="code-line"><td class="code-ln">' + (i + 1) + '</td><td class="code-src">' + highlightTSLine(l, "") + "</td></tr>";
        }).join("");
        elSplitCodeBody.style.fontSize = state.fontSize + "px";
      }

      function toggleSplitEditor(targetFile) {
        if (targetFile && FILE_BY_PATH[targetFile]) {
          state.splitOpen = true;
          state.splitFile = targetFile;
        } else {
          state.splitOpen = !state.splitOpen;
          if (state.splitOpen && !state.splitFile) state.splitFile = state.selectedFile;
        }
        renderSplitEditor();
        if (monacoState === "ready" && monacoEditor) setTimeout(function () { monacoEditor.layout(); }, 0);
      }

      function renderBottomPanel() {
        elTogglePanelBtn.classList.toggle("active", state.panelOpen);
        elPanelResizer.classList.toggle("hidden", !state.panelOpen);
        elBottomPanel.classList.toggle("hidden", !state.panelOpen);
        elBottomPanel.classList.toggle("maximized", state.panelMaximized);
        if (!state.panelOpen) return;

        ["problems", "output", "stats"].forEach(function (t) {
          var btn = document.getElementById("pt" + t.charAt(0).toUpperCase() + t.slice(1));
          if (btn) btn.classList.toggle("active", state.panelTab === t);
        });

        if (state.panelTab === "problems") {
          if (DIAGNOSTICS.length === 0) {
            elPanelBody.innerHTML = '<div class="tree-empty">No issues detected in generated Wayfinder output.</div>';
          } else {
            elPanelBody.innerHTML = DIAGNOSTICS.map(function (d) {
              return '<div class="diag-row"' + (d.file ? ' data-diag-file="' + escapeHTML(d.file) + '"' : "") + ">" +
                '<span class="diag-sev diag-' + d.sev + '">' + d.sev + "</span>" +
                '<span class="diag-msg">' + escapeHTML(d.msg) + "</span>" +
                '<span class="diag-loc">' + escapeHTML(d.loc) + "</span>" +
              "</div>";
            }).join("");
          }
        } else if (state.panelTab === "output") {
          var c = META.counts || {};
          var log = [
            "[wayfinder] Explorer initialized",
            "[wayfinder] Output path:   " + (META.outputPath || "-"),
            "[wayfinder] Module prefix: " + (META.modulePrefix || "-"),
            "[wayfinder] Generated at:  " + (META.generatedAt || "-"),
            "[wayfinder] Flags:         withForm=" + (!!META.withForm) + ", withHttp=" + (!!META.withHttp),
            "[wayfinder] Totals:        files=" + FILES.length + ", actions=" + (c.actions || 0) + ", routes=" + (c.routes || 0) + ", types=" + (c.Types || 0) + ", schemas=" + (c.schemas || 0),
            "[wayfinder] Normalized routes: " + ROUTES.length,
            "[wayfinder] Monaco engine: " + monacoState
          ].join("\n");
          elPanelBody.innerHTML = '<pre class="output-log">' + escapeHTML(log) + "</pre>";
        } else {
          var byCat = {};
          var totalSize = 0;
          FILES.forEach(function (f) {
            if (!byCat[f.category]) byCat[f.category] = { count: 0, size: 0, lines: 0 };
            byCat[f.category].count++;
            byCat[f.category].size += f.size;
            byCat[f.category].lines += f.lines;
            totalSize += f.size;
          });
          var catRows = Object.keys(byCat).sort().map(function (cat) {
            var st = byCat[cat];
            var pct = totalSize > 0 ? Math.round((st.size / totalSize) * 100) : 0;
            return "<tr><td><strong>" + escapeHTML(cat) + "</strong></td><td>" + st.count + "</td><td>" + st.lines + "</td><td>" + formatBytes(st.size) + '</td><td><div class="stats-bar-wrap"><div class="stats-bar-fill" style="width:' + pct + '%"></div></div></td></tr>';
          }).join("");
          var topFiles = FILES.slice().sort(function (a, b) { return b.size - a.size; }).slice(0, 5).map(function (f) {
            return '<div class="diag-row" data-diag-file="' + escapeHTML(f.path) + '"><span class="diag-msg">' + escapeHTML(f.path) + '</span><span class="diag-loc">' + f.lines + " ln · " + formatBytes(f.size) + "</span></div>";
          }).join("");
          elPanelBody.innerHTML = '<table class="stats-table"><thead><tr><th>Category</th><th>Files</th><th>Lines</th><th>Size</th><th>Share</th></tr></thead><tbody>' + catRows + '</tbody></table><div style="margin-top:10px;font-size:11px;font-weight:700;text-transform:uppercase;color:var(--text-muted);">Largest Files</div>' + topFiles;
        }
      }

      function togglePanel(tab) {
        if (tab && state.panelOpen && state.panelTab === tab) {
          state.panelOpen = false;
        } else if (tab) {
          state.panelOpen = true;
          state.panelTab = tab;
        } else {
          state.panelOpen = !state.panelOpen;
        }
        renderBottomPanel();
        syncSettingsUI();
        if (monacoState === "ready" && monacoEditor) setTimeout(function () { monacoEditor.layout(); }, 0);
        if (monacoState === "ready" && splitMonacoEditor) setTimeout(function () { splitMonacoEditor.layout(); }, 0);
      }

      function syncSettingsUI() {
        var curTheme = document.documentElement.getAttribute("data-theme") || "dark";
        elSetWrap.textContent = state.wordWrap === "on" ? "On" : "Off";
        elSetWrap.classList.toggle("on", state.wordWrap === "on");
        elSetMinimap.textContent = state.minimap ? "On" : "Off";
        elSetMinimap.classList.toggle("on", state.minimap);
        elSetSticky.textContent = state.stickyScroll ? "On" : "Off";
        elSetSticky.classList.toggle("on", state.stickyScroll);
        elSetLineNums.textContent = state.lineNumbers ? "On" : "Off";
        elSetLineNums.classList.toggle("on", state.lineNumbers);
        elSetPanel.textContent = state.panelOpen ? "On" : "Off";
        elSetPanel.classList.toggle("on", state.panelOpen);
        elSetTheme.textContent = curTheme === "dark" ? "Dark" : "Light";
        elSetFontVal.textContent = String(state.fontSize);
      }

      function hideContextMenu() { elCtxMenu.classList.add("hidden"); }
      function hideBcDropdown() { elBcDropdown.classList.add("hidden"); }

      function showContextMenu(x, y, items) {
        elCtxMenu.innerHTML = items.map(function (it, idx) {
          if (it.sep) return '<div class="ctx-sep"></div>';
          return '<div class="ctx-item" data-ctx-idx="' + idx + '"><span>' + escapeHTML(it.label) + "</span></div>";
        }).join("");
        elCtxMenu._items = items;
        elCtxMenu.classList.remove("hidden");
        var rect = elCtxMenu.getBoundingClientRect();
        elCtxMenu.style.left = Math.min(x, window.innerWidth - rect.width - 8) + "px";
        elCtxMenu.style.top = Math.min(y, window.innerHeight - rect.height - 8) + "px";
      }

      function render() {
        var isRoutes = state.view === "routes";
        elActRoutes.classList.toggle("active", isRoutes);
        elActExplorer.classList.toggle("active", !isRoutes && state.sidebarOpen && state.sidebarView === "explorer");
        elActSearch.classList.toggle("active", !isRoutes && state.sidebarOpen && state.sidebarView === "search");
        elActOutline.classList.toggle("active", !isRoutes && state.sidebarOpen && state.sidebarView === "outline");

        elSidebar.classList.toggle("collapsed", !state.sidebarOpen);
        elToggleSidebarBtn.classList.toggle("active", state.sidebarOpen);

        elPaneExplorer.classList.toggle("hidden", state.sidebarView !== "explorer");
        elPaneSearch.classList.toggle("hidden", state.sidebarView !== "search");
        elPaneOutline.classList.toggle("hidden", state.sidebarView !== "outline");
        elExplorerHeaderActions.classList.toggle("hidden", state.sidebarView !== "explorer");

        var titleMap = { explorer: "Explorer", search: "Search", outline: "Outline" };
        elSidebarTitle.textContent = titleMap[state.sidebarView] || "Explorer";

        elExplorerView.classList.toggle("hidden", isRoutes);
        elRoutesView.classList.toggle("hidden", !isRoutes);

        if (state.sidebarView === "explorer") {
          renderCategoryBar();
          renderTree();
          elMiniOutlineToggle.classList.toggle("open", state.miniOutlineOpen);
          elMiniOutlineList.classList.toggle("hidden", !state.miniOutlineOpen);
          if (state.miniOutlineOpen) renderOutlineItems(elMiniOutlineList, "");
        } else if (state.sidebarView === "search") {
          renderSearchResults();
        } else if (state.sidebarView === "outline") {
          renderOutlineItems(elFullOutlineList, state.outlineFilter);
        }

        if (isRoutes) {
          renderRoutesTable();
        } else {
          renderFileViewer();
          renderSplitEditor();
        }
        renderBottomPanel();
        syncSettingsUI();
      }

      function updateThemeButton() {
        var cur = document.documentElement.getAttribute("data-theme") || "dark";
        elThemeToggle.textContent = cur === "dark" ? "Light" : "Dark";
      }

      function toggleTheme() {
        var cur = document.documentElement.getAttribute("data-theme") || "dark";
        var next = cur === "dark" ? "light" : "dark";
        document.documentElement.setAttribute("data-theme", next);
        try { localStorage.setItem("wayfinder-explorer-theme", next); } catch (e) {}
        updateThemeButton();
        if (monacoState === "ready" && window.monaco) {
          window.monaco.editor.setTheme(currentMonacoTheme());
        }
        syncSettingsUI();
      }

      function setEditorFontSize(nextSize) {
        state.fontSize = Math.max(10, Math.min(22, nextSize));
        try { localStorage.setItem("wayfinder-explorer-fontsize", String(state.fontSize)); } catch (e) {}
        if (monacoState === "ready" && monacoEditor) {
          monacoEditor.updateOptions({
            fontSize: state.fontSize,
            lineHeight: Math.round(state.fontSize * 1.58)
          });
        }
        if (monacoState === "ready" && splitMonacoEditor) {
          splitMonacoEditor.updateOptions({
            fontSize: state.fontSize,
            lineHeight: Math.round(state.fontSize * 1.58)
          });
        }
        elCodeBody.style.fontSize = state.fontSize + "px";
        syncSettingsUI();
      }

      function toggleWordWrap() {
        state.wordWrap = state.wordWrap === "on" ? "off" : "on";
        elBtnWrap.classList.toggle("active", state.wordWrap === "on");
        if (monacoState === "ready" && monacoEditor) {
          monacoEditor.updateOptions({ wordWrap: state.wordWrap });
        }
        if (monacoState === "ready" && splitMonacoEditor) {
          splitMonacoEditor.updateOptions({ wordWrap: state.wordWrap });
        }
        elCodeScroll.classList.toggle("wrap", state.wordWrap === "on");
        savePrefs();
        syncSettingsUI();
      }

      function toggleMinimap() {
        state.minimap = !state.minimap;
        elBtnMinimap.classList.toggle("active", state.minimap);
        if (monacoState === "ready" && monacoEditor) {
          monacoEditor.updateOptions({ minimap: { enabled: state.minimap } });
        }
        savePrefs();
        syncSettingsUI();
      }

      // Quick Open / Command Palette
      var COMMANDS = [
        { title: "View: Toggle Primary Side Bar", sub: "Ctrl+B", run: function () { toggleSidebar(); } },
        { title: "View: Toggle Light / Dark Theme", sub: "theme", run: toggleTheme },
        { title: "View: Toggle Word Wrap", sub: "editor", run: toggleWordWrap },
        { title: "View: Toggle Minimap", sub: "editor", run: toggleMinimap },
        { title: "View: Increase Font Size", sub: "editor", run: function () { setEditorFontSize(state.fontSize + 1); } },
        { title: "View: Decrease Font Size", sub: "editor", run: function () { setEditorFontSize(state.fontSize - 1); } },
        { title: "Go to: Routes Explorer", sub: ROUTES.length + " routes", run: function () { setView("routes"); } },
        { title: "Go to: Overview / Welcome", sub: "home", run: function () { selectFile(null); } },
        { title: "Go to: Search in All Files", sub: "Ctrl+Shift+F", run: function () { setSidebarView("search"); } },
        { title: "Go to: Outline (Symbols)", sub: "outline", run: function () { setSidebarView("outline"); } },
        { title: "Explorer: Expand All Folders", sub: "tree", run: function () { FILES.forEach(function (f) { expandAncestors(f.path); }); renderTree(); } },
        { title: "Explorer: Collapse All Folders", sub: "tree", run: function () { state.openDirs = {}; renderTree(); } },
        { title: "Copy: Current File Import", sub: "clipboard", run: function () { var f = FILE_BY_PATH[state.selectedFile]; if (f) copyText(buildImportSnippet(f)); } },
        { title: "Copy: Current File Path", sub: "clipboard", run: function () { if (state.selectedFile) copyText(state.selectedFile); } },
        { title: "Copy: Current File Code", sub: "clipboard", run: function () { var f = FILE_BY_PATH[state.selectedFile]; if (f) copyText(f.content); } },
        { title: "View: Toggle Split Editor Right", sub: "Ctrl+\\", run: function () { toggleSplitEditor(); } },
        { title: "View: Toggle Bottom Panel", sub: "Ctrl+J", run: function () { togglePanel(); } },
        { title: "View: Show Problems Panel", sub: DIAGNOSTICS.length + " issues", run: function () { state.panelOpen = true; state.panelTab = "problems"; renderBottomPanel(); } },
        { title: "View: Show Output Panel", sub: "panel", run: function () { state.panelOpen = true; state.panelTab = "output"; renderBottomPanel(); } },
        { title: "View: Show Stats Panel", sub: "panel", run: function () { state.panelOpen = true; state.panelTab = "stats"; renderBottomPanel(); } },
        { title: "Editor: Close Other Tabs", sub: "tabs", run: function () { state.openTabs = state.selectedFile ? [state.selectedFile] : []; renderEditorTabs(); } },
        { title: "Editor: Close All Tabs", sub: "tabs", run: function () { state.openTabs = []; selectFile(null); } }
      ];

      function buildQuickOpenItems(raw) {
        var val = (raw || "").trim();
        if (val.indexOf(">") === 0) {
          var cq = val.slice(1).trim().toLowerCase();
          return COMMANDS.filter(function (cmd) {
            return !cq || cmd.title.toLowerCase().indexOf(cq) !== -1 || cmd.sub.toLowerCase().indexOf(cq) !== -1;
          }).map(function (cmd) {
            return { kind: "cmd", title: cmd.title, sub: cmd.sub, run: cmd.run };
          });
        }
        if (val.indexOf("@") === 0) {
          var sq = val.slice(1).trim().toLowerCase();
          var file = state.selectedFile ? FILE_BY_PATH[state.selectedFile] : null;
          if (!file) return [];
          return (file.exports || []).filter(function (s) {
            return !sq || s.name.toLowerCase().indexOf(sq) !== -1 || s.kind.toLowerCase().indexOf(sq) !== -1;
          }).map(function (s) {
            return {
              kind: "sym",
              symKind: s.kind,
              title: s.name,
              sub: "Ln " + s.line,
              run: function () { selectFile(file.path, s.line); }
            };
          });
        }
        var fq = val.toLowerCase();
        var items = [];
        for (var i = 0; i < FILES.length && items.length < 60; i++) {
          var f = FILES[i];
          var name = f.path.split("/").pop();
          var symHit = !fq ? false : (f.exports || []).some(function (s) { return s.name.toLowerCase().indexOf(fq) !== -1; });
          if (!fq || f.path.toLowerCase().indexOf(fq) !== -1 || symHit) {
            items.push({
              kind: "file",
              category: f.category,
              title: name,
              sub: f.path,
              run: (function (fp) { return function () { selectFile(fp); }; })(f.path)
            });
          }
        }
        return items;
      }

      function renderQuickOpenList() {
        if (qoState.items.length === 0) {
          elQoList.innerHTML = '<div class="tree-empty">No matching results.</div>';
          return;
        }
        elQoList.innerHTML = qoState.items.map(function (item, idx) {
          var active = idx === qoState.activeIndex ? " active" : "";
          var icon = "";
          if (item.kind === "file") icon = fileIconHTML(item.category);
          else if (item.kind === "sym") icon = symIconHTML(item.symKind);
          else icon = '<span class="sym-icon si-type">&gt;</span>';
          return '<div class="qo-item' + active + '" data-qo-idx="' + idx + '">' +
            '<div class="qo-item-left">' + icon + '<span class="qo-item-title">' + escapeHTML(item.title) + "</span></div>" +
            '<span class="qo-item-sub">' + escapeHTML(item.sub) + "</span>" +
          "</div>";
        }).join("");
        var activeEl = elQoList.querySelector(".qo-item.active");
        if (activeEl) activeEl.scrollIntoView({ block: "nearest" });
      }

      function openQuickOpen(prefix) {
        qoState.open = true;
        elQoBackdrop.classList.remove("hidden");
        elQoInput.value = prefix || "";
        qoState.items = buildQuickOpenItems(elQoInput.value);
        qoState.activeIndex = 0;
        renderQuickOpenList();
        setTimeout(function () {
          elQoInput.focus();
          elQoInput.setSelectionRange(elQoInput.value.length, elQoInput.value.length);
        }, 0);
      }

      function closeQuickOpen() {
        qoState.open = false;
        elQoBackdrop.classList.add("hidden");
      }

      // Wire events
      elBrandBtn.addEventListener("click", function () { selectFile(null); });
      elActHome.addEventListener("click", function () { selectFile(null); });
      elActExplorer.addEventListener("click", function () { setSidebarView("explorer"); });
      elActSearch.addEventListener("click", function () { setSidebarView("search"); });
      elActOutline.addEventListener("click", function () { setSidebarView("outline"); });
      elActRoutes.addEventListener("click", function () { setView("routes"); });
      elStatusRoutesBtn.addEventListener("click", function () { setView("routes"); });
      elToggleSidebarBtn.addEventListener("click", function () { toggleSidebar(); });
      elThemeToggle.addEventListener("click", toggleTheme);

      elCommandCenterBtn.addEventListener("click", function () { openQuickOpen(""); });
      elStatusPaletteBtn.addEventListener("click", function () { openQuickOpen(">"); });

      elBtnExpandAll.addEventListener("click", function () {
        FILES.forEach(function (f) { expandAncestors(f.path); });
        renderTree();
      });

      elBtnCollapseAll.addEventListener("click", function () {
        state.openDirs = {};
        renderTree();
      });

      elMiniOutlineToggle.addEventListener("click", function () {
        state.miniOutlineOpen = !state.miniOutlineOpen;
        elMiniOutlineToggle.classList.toggle("open", state.miniOutlineOpen);
        elMiniOutlineList.classList.toggle("hidden", !state.miniOutlineOpen);
        if (state.miniOutlineOpen) renderOutlineItems(elMiniOutlineList, "");
      });

      elMiniOutlineList.addEventListener("click", function (e) {
        var item = e.target.closest("[data-line]");
        if (item && state.selectedFile) selectFile(state.selectedFile, parseInt(item.getAttribute("data-line"), 10));
      });

      elFullOutlineList.addEventListener("click", function (e) {
        var item = e.target.closest("[data-line]");
        if (item && state.selectedFile) selectFile(state.selectedFile, parseInt(item.getAttribute("data-line"), 10));
      });

      elOutlineFilterInput.addEventListener("input", function () {
        state.outlineFilter = elOutlineFilterInput.value;
        renderOutlineItems(elFullOutlineList, state.outlineFilter);
      });

      elGlobalSearchInput.addEventListener("input", function () {
        state.searchQuery = elGlobalSearchInput.value;
        renderSearchResults();
      });

      elOptMatchCase.addEventListener("click", function () {
        state.matchCase = !state.matchCase;
        elOptMatchCase.classList.toggle("active", state.matchCase);
        renderSearchResults();
      });

      elOptRegex.addEventListener("click", function () {
        state.useRegex = !state.useRegex;
        elOptRegex.classList.toggle("active", state.useRegex);
        renderSearchResults();
      });

      elSearchResults.addEventListener("click", function (e) {
        var hit = e.target.closest("[data-open-file]");
        if (!hit) return;
        var fp = hit.getAttribute("data-open-file");
        var ln = parseInt(hit.getAttribute("data-open-line") || "0", 10);
        selectFile(fp, ln > 0 ? ln : null);
      });

      elBtnFind.addEventListener("click", function () {
        if (monacoState === "ready" && monacoEditor) {
          monacoEditor.focus();
          var act = monacoEditor.getAction("actions.find");
          if (act) act.run();
        } else {
          setSidebarView("search");
        }
      });
      elBtnWrap.addEventListener("click", toggleWordWrap);
      elBtnMinimap.addEventListener("click", toggleMinimap);
      elBtnFontDec.addEventListener("click", function () { setEditorFontSize(state.fontSize - 1); });
      elBtnFontInc.addEventListener("click", function () { setEditorFontSize(state.fontSize + 1); });

      elBtnCopyPath.addEventListener("click", function () {
        if (state.selectedFile) copyText(state.selectedFile, this);
      });
      elBtnCopyCode.addEventListener("click", function () {
        var f = FILE_BY_PATH[state.selectedFile];
        if (f) copyText(f.content, this);
      });
      elBtnCopyImport.addEventListener("click", function () {
        var f = FILE_BY_PATH[state.selectedFile];
        if (f) copyText(buildImportSnippet(f), this);
      });

      elEditorTabs.addEventListener("click", function (e) {
        var closeBtn = e.target.closest("[data-close-tab]");
        if (closeBtn) {
          e.stopPropagation();
          closeTab(closeBtn.getAttribute("data-close-tab"));
          return;
        }
        var tab = e.target.closest("[data-tab-file]");
        if (tab) selectFile(tab.getAttribute("data-tab-file"));
      });

      elEditorTabs.addEventListener("auxclick", function (e) {
        if (e.button !== 1) return;
        var tab = e.target.closest("[data-tab-file]");
        if (tab) {
          e.preventDefault();
          closeTab(tab.getAttribute("data-tab-file"));
        }
      });

      // Resizable sidebar drag handle.
      (function () {
        var dragging = false;
        elSidebarResizer.addEventListener("mousedown", function (e) {
          e.preventDefault();
          dragging = true;
          elSidebarResizer.classList.add("dragging");
          document.body.style.cursor = "col-resize";
        });
        document.addEventListener("mousemove", function (e) {
          if (!dragging) return;
          var w = Math.max(180, Math.min(580, e.clientX - 48));
          elSidebar.style.width = w + "px";
          if (monacoState === "ready" && monacoEditor) monacoEditor.layout();
        });
        document.addEventListener("mouseup", function () {
          if (!dragging) return;
          dragging = false;
          elSidebarResizer.classList.remove("dragging");
          document.body.style.cursor = "";
        });
      })();

      elCatBar.addEventListener("click", function (e) {
        var btn = e.target.closest("[data-cat]");
        if (!btn) return;
        state.category = btn.getAttribute("data-cat");
        render();
      });

      elOverviewPane.addEventListener("click", function (e) {
        var card = e.target.closest("[data-jump-cat]");
        if (!card) return;
        state.category = card.getAttribute("data-jump-cat");
        var matching = filteredFiles();
        if (matching.length > 0) selectFile(matching[0].path);
        else render();
      });

      elFileTree.addEventListener("click", function (e) {
        var fileRow = e.target.closest("[data-file]");
        if (fileRow) {
          selectFile(fileRow.getAttribute("data-file"));
          return;
        }
        var dirEl = e.target.closest("[data-dir]");
        if (dirEl) {
          var dirPath = dirEl.getAttribute("data-dir");
          state.openDirs[dirPath] = !state.openDirs[dirPath];
          renderTree();
        }
      });

      elCodeBody.addEventListener("click", function (e) {
        var td = e.target.closest(".code-ln");
        if (!td) return;
        var ln = parseInt(td.getAttribute("data-line"), 10);
        if (ln > 0 && state.selectedFile) selectFile(state.selectedFile, ln);
      });

      elRoutesToolbar.addEventListener("click", function (e) {
        var btn = e.target.closest("[data-method]");
        if (!btn) return;
        state.methodFilter = btn.getAttribute("data-method");
        renderRoutesTable();
      });

      elRoutesBody.addEventListener("click", function (e) {
        var btn = e.target.closest("[data-open-file]");
        if (!btn) return;
        state.category = "all";
        selectFile(btn.getAttribute("data-open-file"));
      });

      // Quick Open events
      elQoBackdrop.addEventListener("click", function (e) {
        if (e.target === elQoBackdrop) closeQuickOpen();
      });
      elQoInput.addEventListener("input", function () {
        qoState.items = buildQuickOpenItems(elQoInput.value);
        qoState.activeIndex = 0;
        renderQuickOpenList();
      });
      elQoInput.addEventListener("keydown", function (e) {
        if (e.key === "ArrowDown") {
          e.preventDefault();
          if (qoState.items.length > 0) {
            qoState.activeIndex = (qoState.activeIndex + 1) % qoState.items.length;
            renderQuickOpenList();
          }
        } else if (e.key === "ArrowUp") {
          e.preventDefault();
          if (qoState.items.length > 0) {
            qoState.activeIndex = (qoState.activeIndex - 1 + qoState.items.length) % qoState.items.length;
            renderQuickOpenList();
          }
        } else if (e.key === "Enter") {
          e.preventDefault();
          var item = qoState.items[qoState.activeIndex];
          closeQuickOpen();
          if (item && item.run) item.run();
        } else if (e.key === "Escape") {
          e.preventDefault();
          closeQuickOpen();
        }
      });
      elQoList.addEventListener("click", function (e) {
        var row = e.target.closest("[data-qo-idx]");
        if (!row) return;
        var item = qoState.items[parseInt(row.getAttribute("data-qo-idx"), 10)];
        closeQuickOpen();
        if (item && item.run) item.run();
      });

      // Global keyboard shortcuts
      document.addEventListener("keydown", function (e) {
        var mod = e.metaKey || e.ctrlKey;
        var key = e.key.toLowerCase();
        var activeTag = document.activeElement ? document.activeElement.tagName : "";
        var isTyping = activeTag === "INPUT" || activeTag === "TEXTAREA";

        if (mod && e.shiftKey && key === "p") {
          e.preventDefault();
          openQuickOpen(">");
        } else if (mod && e.shiftKey && key === "f") {
          e.preventDefault();
          setSidebarView("search");
        } else if (mod && e.shiftKey && key === "o") {
          e.preventDefault();
          openQuickOpen("@");
        } else if (mod && !e.shiftKey && (key === "p" || key === "k")) {
          e.preventDefault();
          openQuickOpen("");
        } else if (mod && !e.shiftKey && key === "b") {
          e.preventDefault();
          toggleSidebar();
        } else if (e.key === "/" && !isTyping && !qoState.open) {
          e.preventDefault();
          openQuickOpen("");
        } else if (e.key === "Escape" && qoState.open) {
          closeQuickOpen();
        }
      });

      // New VS Code feature event bindings
      elBtnNavBack.addEventListener("click", function () {
        if (state.historyIdx <= 0) return;
        state.historyIdx--;
        var entry = state.history[state.historyIdx];
        isNavigatingHistory = true;
        selectFile(entry.file, entry.line);
        isNavigatingHistory = false;
      });
      elBtnNavFwd.addEventListener("click", function () {
        if (state.historyIdx >= state.history.length - 1) return;
        state.historyIdx++;
        var entry = state.history[state.historyIdx];
        isNavigatingHistory = true;
        selectFile(entry.file, entry.line);
        isNavigatingHistory = false;
      });
      elTogglePanelBtn.addEventListener("click", function () { togglePanel(); });
      elStatusProblemsBtn.addEventListener("click", function () { togglePanel("problems"); });
      elToggleSplitBtn.addEventListener("click", function () { toggleSplitEditor(); });
      elBtnCloseSplit.addEventListener("click", function () { state.splitOpen = false; renderSplitEditor(); });

      elBottomPanel.addEventListener("click", function (e) {
        var tab = e.target.closest("[data-panel]");
        if (tab) {
          state.panelTab = tab.getAttribute("data-panel");
          renderBottomPanel();
          return;
        }
        var diag = e.target.closest("[data-diag-file]");
        if (diag) {
          selectFile(diag.getAttribute("data-diag-file"));
        }
      });
      elBtnPanelMax.addEventListener("click", function () {
        state.panelMaximized = !state.panelMaximized;
        renderBottomPanel();
        if (monacoState === "ready" && monacoEditor) setTimeout(function () { monacoEditor.layout(); }, 0);
      });
      elBtnPanelClose.addEventListener("click", function () { togglePanel(); });

      // Bottom panel vertical resizer
      (function () {
        var dragging = false;
        elPanelResizer.addEventListener("mousedown", function (e) {
          e.preventDefault();
          dragging = true;
          elPanelResizer.classList.add("dragging");
          document.body.style.cursor = "row-resize";
        });
        document.addEventListener("mousemove", function (e) {
          if (!dragging) return;
          var h = Math.max(110, Math.min(window.innerHeight * 0.7, window.innerHeight - e.clientY - 24));
          state.panelMaximized = false;
          elBottomPanel.style.height = h + "px";
          if (monacoState === "ready" && monacoEditor) monacoEditor.layout();
          if (monacoState === "ready" && splitMonacoEditor) splitMonacoEditor.layout();
        });
        document.addEventListener("mouseup", function () {
          if (!dragging) return;
          dragging = false;
          elPanelResizer.classList.remove("dragging");
          document.body.style.cursor = "";
        });
      })();

      // Split editor horizontal resizer
      (function () {
        var dragging = false;
        elSplitResizer.addEventListener("mousedown", function (e) {
          e.preventDefault();
          dragging = true;
          elSplitResizer.classList.add("dragging");
          document.body.style.cursor = "col-resize";
        });
        document.addEventListener("mousemove", function (e) {
          if (!dragging) return;
          var splitEl = document.getElementById("editorsSplit");
          var rect = splitEl.getBoundingClientRect();
          var pct = Math.max(20, Math.min(80, ((e.clientX - rect.left) / rect.width) * 100));
          document.getElementById("primaryEditorPane").style.flex = "0 0 " + pct + "%";
          elSplitEditorPane.style.flex = "1";
          if (monacoState === "ready" && monacoEditor) monacoEditor.layout();
          if (monacoState === "ready" && splitMonacoEditor) splitMonacoEditor.layout();
        });
        document.addEventListener("mouseup", function () {
          if (!dragging) return;
          dragging = false;
          elSplitResizer.classList.remove("dragging");
          document.body.style.cursor = "";
        });
      })();

      // Breadcrumb dropdown
      elBcPath.addEventListener("click", function (e) {
        var seg = e.target.closest("[data-bc-action]");
        if (!seg || !state.selectedFile) return;
        e.stopPropagation();
        var action = seg.getAttribute("data-bc-action");
        var file = FILE_BY_PATH[state.selectedFile];
        if (!file) return;
        var html = "";
        if (action === "siblings") {
          var dir = file.path.split("/").slice(0, -1).join("/");
          var siblings = FILES.filter(function (f) {
            return f.path.split("/").slice(0, -1).join("/") === dir;
          });
          html = siblings.map(function (f) {
            var active = f.path === file.path ? " active" : "";
            return '<div class="bc-dd-item' + active + '" data-bc-file="' + escapeHTML(f.path) + '"><span>' + escapeHTML(f.path.split("/").pop()) + "</span></div>";
          }).join("");
        } else if (action === "symbols") {
          html = (file.exports || []).map(function (s) {
            return '<div class="bc-dd-item" data-bc-line="' + s.line + '"><span>' + escapeHTML(s.name) + '</span><span class="outline-ln">' + s.line + "</span></div>";
          }).join("");
        }
        elBcDropdown.innerHTML = html;
        var rect = seg.getBoundingClientRect();
        elBcDropdown.style.left = Math.min(rect.left, window.innerWidth - 240) + "px";
        elBcDropdown.style.top = (rect.bottom + 2) + "px";
        elBcDropdown.classList.remove("hidden");
      });

      elBcDropdown.addEventListener("click", function (e) {
        var item = e.target.closest(".bc-dd-item");
        if (!item) return;
        hideBcDropdown();
        if (item.hasAttribute("data-bc-file")) selectFile(item.getAttribute("data-bc-file"));
        else if (item.hasAttribute("data-bc-line")) selectFile(state.selectedFile, parseInt(item.getAttribute("data-bc-line"), 10));
      });

      // Context menu on file tree & editor tabs
      elFileTree.addEventListener("contextmenu", function (e) {
        var row = e.target.closest("[data-file]");
        if (!row) return;
        e.preventDefault();
        var fp = row.getAttribute("data-file");
        var f = FILE_BY_PATH[fp];
        showContextMenu(e.clientX, e.clientY, [
          { label: "Open", run: function () { selectFile(fp); } },
          { label: "Open to the Side", run: function () { toggleSplitEditor(fp); } },
          { sep: true },
          { label: "Copy Path", run: function () { copyText(fp); } },
          { label: "Copy Relative Import", run: function () { if (f) copyText(buildImportSnippet(f)); } },
          { label: "Copy File Contents", run: function () { if (f) copyText(f.content); } }
        ]);
      });

      elEditorTabs.addEventListener("contextmenu", function (e) {
        var tab = e.target.closest("[data-tab-file]");
        if (!tab) return;
        e.preventDefault();
        var fp = tab.getAttribute("data-tab-file");
        var f = FILE_BY_PATH[fp];
        showContextMenu(e.clientX, e.clientY, [
          { label: "Open to the Side", run: function () { toggleSplitEditor(fp); } },
          { sep: true },
          { label: "Copy Path", run: function () { copyText(fp); } },
          { label: "Copy Relative Import", run: function () { if (f) copyText(buildImportSnippet(f)); } },
          { sep: true },
          { label: "Close", run: function () { closeTab(fp); } },
          { label: "Close Others", run: function () { state.openTabs = [fp]; selectFile(fp); } },
          { label: "Close All", run: function () { state.openTabs = []; selectFile(null); } }
        ]);
      });

      elCtxMenu.addEventListener("click", function (e) {
        var row = e.target.closest("[data-ctx-idx]");
        if (!row) return;
        var items = elCtxMenu._items || [];
        var it = items[parseInt(row.getAttribute("data-ctx-idx"), 10)];
        hideContextMenu();
        if (it && it.run) it.run();
      });

      // Settings popover
      elActSettings.addEventListener("click", function (e) {
        e.stopPropagation();
        elSettingsPopover.classList.toggle("hidden");
        syncSettingsUI();
      });
      elSetWrap.addEventListener("click", toggleWordWrap);
      elSetMinimap.addEventListener("click", toggleMinimap);
      elSetSticky.addEventListener("click", function () {
        state.stickyScroll = !state.stickyScroll;
        if (monacoState === "ready" && monacoEditor) monacoEditor.updateOptions({ stickyScroll: { enabled: state.stickyScroll } });
        if (monacoState === "ready" && splitMonacoEditor) splitMonacoEditor.updateOptions({ stickyScroll: { enabled: state.stickyScroll } });
        savePrefs();
        syncSettingsUI();
      });
      elSetLineNums.addEventListener("click", function () {
        state.lineNumbers = !state.lineNumbers;
        if (monacoState === "ready" && monacoEditor) monacoEditor.updateOptions({ lineNumbers: state.lineNumbers ? "on" : "off" });
        if (monacoState === "ready" && splitMonacoEditor) splitMonacoEditor.updateOptions({ lineNumbers: state.lineNumbers ? "on" : "off" });
        savePrefs();
        syncSettingsUI();
      });
      elSetPanel.addEventListener("click", function () { togglePanel(); });
      elSetTheme.addEventListener("click", toggleTheme);
      elSetFontDec.addEventListener("click", function () { setEditorFontSize(state.fontSize - 1); });
      elSetFontInc.addEventListener("click", function () { setEditorFontSize(state.fontSize + 1); });

      // Recently Opened click
      elOverviewPane.addEventListener("click", function (e) {
        var r = e.target.closest("[data-open-recent]");
        if (r) selectFile(r.getAttribute("data-open-recent"));
      });

      // Dismiss popovers on outside click
      document.addEventListener("click", function (e) {
        if (!elCtxMenu.contains(e.target)) hideContextMenu();
        if (!elBcDropdown.contains(e.target)) hideBcDropdown();
        if (!elSettingsPopover.contains(e.target) && e.target !== elActSettings && !elActSettings.contains(e.target)) {
          elSettingsPopover.classList.add("hidden");
        }
      });

      // Extra keyboard shortcuts: Ctrl+J (panel), Ctrl+\ (split), Alt+Left/Right (history)
      document.addEventListener("keydown", function (e) {
        var mod = e.metaKey || e.ctrlKey;
        if (mod && !e.shiftKey && e.key.toLowerCase() === "j") {
          e.preventDefault();
          togglePanel();
        } else if (mod && !e.shiftKey && e.key === "\\") {
          e.preventDefault();
          toggleSplitEditor();
        } else if (e.altKey && e.key === "ArrowLeft") {
          e.preventDefault();
          elBtnNavBack.click();
        } else if (e.altKey && e.key === "ArrowRight") {
          e.preventDefault();
          elBtnNavFwd.click();
        } else if (e.key === "Escape") {
          hideContextMenu();
          hideBcDropdown();
          elSettingsPopover.classList.add("hidden");
        }
      });

      function restoreFromHash() {
        var hash = window.location.hash || "";
        if (hash === "#routes") {
          state.view = "routes";
        } else if (hash.indexOf("#file=") === 0) {
          var params = new URLSearchParams(hash.slice(1));
          var fp = params.get("file");
          var ln = parseInt(params.get("L") || "0", 10);
          if (fp && FILE_BY_PATH[fp]) {
            state.selectedFile = fp;
            state.highlightLine = ln > 0 ? ln : null;
            if (state.openTabs.indexOf(fp) === -1) state.openTabs.push(fp);
            expandAncestors(fp);
          }
        }
      }

      updateThemeButton();
      restoreFromHash();
      render();
      initMonaco();
    })();
  </script>
</body>
</html>`
