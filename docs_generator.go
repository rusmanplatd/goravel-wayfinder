package wayfinder

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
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
	Routes         []*Route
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
	if err := writeFileWithDirs(docsPath, html); err != nil {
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

func formatEndpointTypeRef(ref *EndpointTypeRef) string {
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

func routeActionFilePath(r *Route) string {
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

func routeNamedFilePath(r *Route) string {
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
		parts = append(parts, sanitizeDirSegment(cleanParts[i]))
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
    [data-theme="light"] {
      color-scheme: light;
      --bg: #ffffff;
      --bg-secondary: #f5f5f7;
      --bg-sidebar: #fbfbfd;
      --bg-elevated: rgba(255, 255, 255, 0.86);
      --bg-card: #f5f5f7;
      --bg-card-hover: #ececf1;
      --bg-code: #fafafa;
      --bg-line-hl: rgba(0, 113, 227, 0.12);
      --border: rgba(0, 0, 0, 0.09);
      --border-strong: rgba(0, 0, 0, 0.16);
      --text: #1d1d1f;
      --text-muted: #6e6e73;
      --text-tertiary: #86868b;
      --accent: #0071e3;
      --accent-soft: rgba(0, 113, 227, 0.11);
      --accent-border: rgba(0, 113, 227, 0.28);
      --success: #248a3d;
      --success-soft: rgba(36, 138, 61, 0.12);
      --warn: #b25000;
      --warn-soft: rgba(178, 80, 0, 0.12);
      --danger: #c93400;
      --danger-soft: rgba(201, 52, 0, 0.12);
      --purple: #7a3db8;
      --purple-soft: rgba(122, 61, 184, 0.12);
      --teal: #0b6e78;
      --teal-soft: rgba(11, 110, 120, 0.12);
      --hl-keyword: #9b2393;
      --hl-string: #c41a16;
      --hl-comment: #6c7986;
      --hl-number: #1c00cf;
      --hl-type: #0b4f79;
      --hl-function: #326d74;
      --hl-mark-bg: rgba(255, 214, 10, 0.45);
      --font-sans: -apple-system, BlinkMacSystemFont, "SF Pro Text", "Inter", system-ui, "Segoe UI", Roboto, sans-serif;
      --font-mono: ui-monospace, "SF Mono", SFMono-Regular, Menlo, Monaco, Consolas, monospace;
      --header-h: 54px;
      --sidebar-w: 310px;
      --radius: 10px;
    }

    [data-theme="dark"] {
      color-scheme: dark;
      --bg: #0c0c0e;
      --bg-secondary: #161618;
      --bg-sidebar: #111113;
      --bg-elevated: rgba(22, 22, 24, 0.88);
      --bg-card: #1c1c1e;
      --bg-card-hover: #252528;
      --bg-code: #141416;
      --bg-line-hl: rgba(41, 151, 255, 0.18);
      --border: rgba(255, 255, 255, 0.1);
      --border-strong: rgba(255, 255, 255, 0.18);
      --text: #f5f5f7;
      --text-muted: #a1a1a6;
      --text-tertiary: #7c7c82;
      --accent: #2997ff;
      --accent-soft: rgba(41, 151, 255, 0.16);
      --accent-border: rgba(41, 151, 255, 0.35);
      --success: #30d158;
      --success-soft: rgba(48, 209, 88, 0.16);
      --warn: #ff9f0a;
      --warn-soft: rgba(255, 159, 10, 0.16);
      --danger: #ff453a;
      --danger-soft: rgba(255, 69, 58, 0.16);
      --purple: #bf5af2;
      --purple-soft: rgba(191, 90, 242, 0.16);
      --teal: #5ac8fa;
      --teal-soft: rgba(90, 200, 250, 0.16);
      --hl-keyword: #fc5fa3;
      --hl-string: #fc6a5d;
      --hl-comment: #7f8c98;
      --hl-number: #d0bf69;
      --hl-type: #5dd8ff;
      --hl-function: #67b7a4;
      --hl-mark-bg: rgba(255, 214, 10, 0.3);
    }

    * { box-sizing: border-box; }
    html, body {
      margin: 0;
      padding: 0;
      height: 100%;
      background: var(--bg);
      color: var(--text);
      font-family: var(--font-sans);
      font-size: 14px;
      line-height: 1.5;
      -webkit-font-smoothing: antialiased;
    }

    .app {
      display: flex;
      flex-direction: column;
      height: 100vh;
      overflow: hidden;
    }

    /* Header */
    .header {
      height: var(--header-h);
      flex-shrink: 0;
      display: flex;
      align-items: center;
      gap: 12px;
      padding: 0 16px;
      background: var(--bg-elevated);
      border-bottom: 1px solid var(--border);
      backdrop-filter: blur(16px);
      z-index: 20;
    }

    .brand {
      display: flex;
      align-items: center;
      gap: 9px;
      font-weight: 600;
      font-size: 14px;
      letter-spacing: -0.01em;
      cursor: pointer;
      white-space: nowrap;
      user-select: none;
    }

    .brand-icon {
      width: 26px;
      height: 26px;
      border-radius: 7px;
      background: var(--accent);
      color: #fff;
      display: grid;
      place-items: center;
      font-weight: 700;
      font-size: 13px;
      font-family: var(--font-mono);
    }

    .brand-sub {
      color: var(--text-muted);
      font-weight: 400;
      font-size: 12px;
      padding-left: 8px;
      border-left: 1px solid var(--border-strong);
    }

    .nav-tabs {
      display: flex;
      background: var(--bg-secondary);
      padding: 3px;
      border-radius: 9px;
      border: 1px solid var(--border);
      gap: 2px;
    }

    .nav-tab {
      border: none;
      background: transparent;
      color: var(--text-muted);
      font: inherit;
      font-size: 12.5px;
      font-weight: 500;
      padding: 5px 12px;
      border-radius: 7px;
      cursor: pointer;
      display: inline-flex;
      align-items: center;
      gap: 6px;
      transition: background 0.15s, color 0.15s;
    }

    .nav-tab:hover { color: var(--text); }
    .nav-tab.active {
      background: var(--bg);
      color: var(--text);
      box-shadow: 0 1px 2px rgba(0, 0, 0, 0.08);
    }

    .tab-count {
      font-size: 11px;
      padding: 1px 6px;
      border-radius: 99px;
      background: var(--bg-secondary);
      color: var(--text-muted);
      font-family: var(--font-mono);
    }
    .nav-tab.active .tab-count {
      background: var(--accent-soft);
      color: var(--accent);
    }

    .search-wrap {
      flex: 1;
      max-width: 440px;
      margin-left: auto;
      position: relative;
      display: flex;
      align-items: center;
    }

    .search-icon {
      position: absolute;
      left: 10px;
      color: var(--text-tertiary);
      pointer-events: none;
      font-size: 13px;
    }

    .search-input {
      width: 100%;
      height: 32px;
      padding: 0 56px 0 30px;
      border-radius: 8px;
      border: 1px solid var(--border);
      background: var(--bg-secondary);
      color: var(--text);
      font: inherit;
      font-size: 13px;
      outline: none;
      transition: border-color 0.15s, background 0.15s;
    }

    .search-input:focus {
      border-color: var(--accent);
      background: var(--bg);
    }

    .search-kbd {
      position: absolute;
      right: 8px;
      font-family: var(--font-mono);
      font-size: 11px;
      color: var(--text-tertiary);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: 5px;
      padding: 1px 5px;
      pointer-events: none;
    }

    .icon-btn {
      height: 32px;
      padding: 0 10px;
      border-radius: 8px;
      border: 1px solid var(--border);
      background: var(--bg-secondary);
      color: var(--text);
      font: inherit;
      font-size: 12.5px;
      font-weight: 500;
      cursor: pointer;
      display: inline-flex;
      align-items: center;
      gap: 6px;
      transition: background 0.15s, border-color 0.15s;
      white-space: nowrap;
    }

    .icon-btn:hover {
      background: var(--bg-card-hover);
      border-color: var(--border-strong);
    }

    /* Main Workspace */
    .workspace {
      flex: 1;
      display: flex;
      min-height: 0;
      overflow: hidden;
    }

    /* Sidebar */
    .sidebar {
      width: var(--sidebar-w);
      flex-shrink: 0;
      background: var(--bg-sidebar);
      border-right: 1px solid var(--border);
      display: flex;
      flex-direction: column;
      min-height: 0;
    }

    .cat-bar {
      display: flex;
      flex-wrap: wrap;
      gap: 5px;
      padding: 10px 12px;
      border-bottom: 1px solid var(--border);
    }

    .cat-pill {
      border: 1px solid var(--border);
      background: var(--bg);
      color: var(--text-muted);
      font: inherit;
      font-size: 11.5px;
      font-weight: 500;
      padding: 3px 8px;
      border-radius: 99px;
      cursor: pointer;
      display: inline-flex;
      align-items: center;
      gap: 5px;
      transition: all 0.12s;
    }

    .cat-pill:hover {
      color: var(--text);
      border-color: var(--border-strong);
    }

    .cat-pill.active {
      background: var(--accent-soft);
      color: var(--accent);
      border-color: var(--accent-border);
    }

    .cat-pill .n {
      font-family: var(--font-mono);
      font-size: 10.5px;
      opacity: 0.8;
    }

    .tree-scroll {
      flex: 1;
      overflow-y: auto;
      padding: 8px 6px 18px;
    }

    .tree-dir-row,
    .tree-file-row {
      display: flex;
      align-items: center;
      gap: 6px;
      padding: 5px 8px;
      border-radius: 7px;
      cursor: pointer;
      user-select: none;
      font-size: 13px;
      color: var(--text);
      white-space: nowrap;
      overflow: hidden;
      text-overflow: ellipsis;
    }

    .tree-dir-row:hover,
    .tree-file-row:hover {
      background: var(--bg-card);
    }

    .tree-file-row.active {
      background: var(--accent-soft);
      color: var(--accent);
      font-weight: 500;
    }

    .tree-chevron {
      width: 14px;
      text-align: center;
      font-size: 10px;
      color: var(--text-tertiary);
      flex-shrink: 0;
      transition: transform 0.12s;
    }

    .tree-dir.open > .tree-dir-row .tree-chevron {
      transform: rotate(90deg);
    }

    .tree-dir-children {
      display: none;
      padding-left: 14px;
    }

    .tree-dir.open > .tree-dir-children {
      display: block;
    }

    .tree-name {
      overflow: hidden;
      text-overflow: ellipsis;
      flex: 1;
      font-family: var(--font-mono);
      font-size: 12.2px;
    }

    .tree-dir-row .tree-name {
      font-family: var(--font-sans);
      font-size: 12.8px;
      font-weight: 500;
      color: var(--text-muted);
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

    .tree-empty {
      padding: 24px 14px;
      text-align: center;
      color: var(--text-muted);
      font-size: 13px;
    }

    /* Main Content */
    .main {
      flex: 1;
      min-width: 0;
      display: flex;
      flex-direction: column;
      overflow: hidden;
      background: var(--bg);
    }

    /* Overview Panel */
    .overview {
      flex: 1;
      overflow-y: auto;
      padding: 28px 32px 48px;
      max-width: 1080px;
      width: 100%;
      margin: 0 auto;
    }

    .overview h1 {
      margin: 0 0 6px;
      font-size: 24px;
      letter-spacing: -0.02em;
    }

    .overview-sub {
      margin: 0 0 24px;
      color: var(--text-muted);
      font-size: 14px;
    }

    .stat-grid {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(160px, 1fr));
      gap: 12px;
      margin-bottom: 24px;
    }

    .stat-card {
      background: var(--bg-card);
      border: 1px solid var(--border);
      border-radius: var(--radius);
      padding: 14px 16px;
      cursor: pointer;
      transition: background 0.15s, border-color 0.15s;
    }

    .stat-card:hover {
      background: var(--bg-card-hover);
      border-color: var(--border-strong);
    }

    .stat-label {
      font-size: 12px;
      color: var(--text-muted);
      display: flex;
      align-items: center;
      gap: 6px;
      margin-bottom: 6px;
    }

    .stat-val {
      font-size: 26px;
      font-weight: 700;
      letter-spacing: -0.02em;
      font-family: var(--font-mono);
    }

    .meta-card {
      background: var(--bg-card);
      border: 1px solid var(--border);
      border-radius: var(--radius);
      padding: 16px 18px;
      margin-bottom: 20px;
    }

    .meta-card h2 {
      margin: 0 0 12px;
      font-size: 13px;
      text-transform: uppercase;
      letter-spacing: 0.04em;
      color: var(--text-muted);
    }

    .meta-grid {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(210px, 1fr));
      gap: 10px 18px;
    }

    .meta-item {
      display: flex;
      flex-direction: column;
      gap: 2px;
    }

    .meta-key {
      font-size: 11.5px;
      color: var(--text-tertiary);
    }

    .meta-val {
      font-family: var(--font-mono);
      font-size: 12.5px;
      color: var(--text);
      word-break: break-all;
    }

    /* File Viewer */
    .file-header {
      padding: 12px 18px;
      border-bottom: 1px solid var(--border);
      background: var(--bg-sidebar);
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 10px;
      flex-shrink: 0;
    }

    .file-path {
      font-family: var(--font-mono);
      font-size: 13px;
      font-weight: 600;
      color: var(--text);
      word-break: break-all;
    }

    .file-meta {
      font-size: 12px;
      color: var(--text-muted);
      font-family: var(--font-mono);
    }

    .file-actions {
      margin-left: auto;
      display: flex;
      gap: 6px;
      flex-wrap: wrap;
    }

    .badge {
      display: inline-flex;
      align-items: center;
      padding: 2px 8px;
      border-radius: 99px;
      font-size: 11px;
      font-weight: 600;
      text-transform: uppercase;
      letter-spacing: 0.03em;
    }

    .badge-actions { background: var(--accent-soft); color: var(--accent); }
    .badge-routes  { background: var(--success-soft); color: var(--success); }
    .badge-types   { background: var(--purple-soft); color: var(--purple); }
    .badge-schemas { background: var(--warn-soft); color: var(--warn); }
    .badge-runtime { background: var(--teal-soft); color: var(--teal); }
    .badge-other   { background: var(--bg-card); color: var(--text-muted); }

    .symbols-bar {
      display: flex;
      align-items: center;
      gap: 6px;
      padding: 8px 18px;
      border-bottom: 1px solid var(--border);
      background: var(--bg);
      overflow-x: auto;
      flex-shrink: 0;
    }

    .symbols-label {
      font-size: 11.5px;
      color: var(--text-tertiary);
      white-space: nowrap;
      margin-right: 4px;
    }

    .sym-pill {
      border: 1px solid var(--border);
      background: var(--bg-secondary);
      color: var(--text);
      font-family: var(--font-mono);
      font-size: 11.5px;
      padding: 2px 8px;
      border-radius: 6px;
      cursor: pointer;
      white-space: nowrap;
      display: inline-flex;
      align-items: center;
      gap: 5px;
    }

    .sym-pill:hover {
      border-color: var(--accent-border);
      background: var(--accent-soft);
      color: var(--accent);
    }

    .sym-kind {
      font-size: 10px;
      color: var(--text-tertiary);
    }

    .sidebar-resizer {
      width: 4px;
      flex-shrink: 0;
      cursor: col-resize;
      background: transparent;
      transition: background 0.15s;
      z-index: 5;
    }

    .sidebar-resizer:hover,
    .sidebar-resizer.dragging {
      background: var(--accent);
    }

    .editor-tabs {
      display: flex;
      align-items: center;
      background: var(--bg-secondary);
      border-bottom: 1px solid var(--border);
      overflow-x: auto;
      flex-shrink: 0;
      min-height: 34px;
    }

    .editor-tab {
      display: inline-flex;
      align-items: center;
      gap: 6px;
      padding: 6px 10px 6px 12px;
      border-right: 1px solid var(--border);
      background: transparent;
      color: var(--text-muted);
      font-family: var(--font-mono);
      font-size: 12px;
      cursor: pointer;
      white-space: nowrap;
      user-select: none;
      max-width: 220px;
    }

    .editor-tab:hover {
      background: var(--bg-card-hover);
      color: var(--text);
    }

    .editor-tab.active {
      background: var(--bg-code);
      color: var(--text);
      font-weight: 500;
      box-shadow: inset 0 2px 0 var(--accent);
    }

    .editor-tab-name {
      overflow: hidden;
      text-overflow: ellipsis;
    }

    .editor-tab-close {
      border: none;
      background: transparent;
      color: var(--text-tertiary);
      font-size: 14px;
      line-height: 1;
      padding: 0 3px;
      border-radius: 4px;
      cursor: pointer;
    }

    .editor-tab-close:hover {
      background: var(--border);
      color: var(--text);
    }

    .editor-statusbar {
      height: 26px;
      flex-shrink: 0;
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 12px;
      padding: 0 14px;
      background: var(--bg-sidebar);
      border-top: 1px solid var(--border);
      font-family: var(--font-mono);
      font-size: 11px;
      color: var(--text-muted);
      user-select: none;
    }

    .statusbar-group {
      display: flex;
      align-items: center;
      gap: 12px;
    }

    .status-dot {
      display: inline-block;
      width: 6px;
      height: 6px;
      border-radius: 50%;
      margin-right: 5px;
      background: var(--text-tertiary);
    }

    .status-dot.ready { background: var(--success); }
    .status-dot.fallback { background: var(--warn); }

    .monaco-wrap {
      flex: 1;
      min-height: 0;
      width: 100%;
      position: relative;
      background: var(--bg-code);
    }

    .monaco-line-hl {
      background: var(--bg-line-hl);
    }

    .icon-btn.active {
      background: var(--accent-soft);
      color: var(--accent);
      border-color: var(--accent-border);
    }

    .code-scroll {
      flex: 1;
      overflow: auto;
      background: var(--bg-code);
      padding: 12px 0 32px;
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

    .code-line.highlight {
      background: var(--bg-line-hl);
    }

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

    .hl-kw  { color: var(--hl-keyword); font-weight: 500; }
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

    /* Routes View */
    .routes-view {
      flex: 1;
      display: flex;
      flex-direction: column;
      min-height: 0;
      overflow: hidden;
    }

    .routes-toolbar {
      padding: 10px 18px;
      border-bottom: 1px solid var(--border);
      background: var(--bg-sidebar);
      display: flex;
      align-items: center;
      gap: 6px;
      flex-wrap: wrap;
      flex-shrink: 0;
    }

    .routes-scroll {
      flex: 1;
      overflow: auto;
    }

    .routes-table {
      width: 100%;
      border-collapse: collapse;
      font-size: 13px;
    }

    .routes-table th {
      position: sticky;
      top: 0;
      background: var(--bg-secondary);
      color: var(--text-muted);
      font-weight: 600;
      font-size: 11.5px;
      text-transform: uppercase;
      letter-spacing: 0.04em;
      text-align: left;
      padding: 10px 14px;
      border-bottom: 1px solid var(--border);
      z-index: 2;
    }

    .routes-table td {
      padding: 10px 14px;
      border-bottom: 1px solid var(--border);
      vertical-align: middle;
    }

    .routes-table tbody tr:hover {
      background: var(--bg-secondary);
    }

    .method-list {
      display: flex;
      flex-wrap: wrap;
      gap: 4px;
    }

    .method-badge {
      font-family: var(--font-mono);
      font-size: 10.5px;
      font-weight: 700;
      padding: 2px 6px;
      border-radius: 5px;
      letter-spacing: 0.02em;
    }

    .m-GET     { background: var(--accent-soft); color: var(--accent); }
    .m-POST    { background: var(--success-soft); color: var(--success); }
    .m-PUT     { background: var(--warn-soft); color: var(--warn); }
    .m-PATCH   { background: var(--warn-soft); color: var(--warn); }
    .m-DELETE  { background: var(--danger-soft); color: var(--danger); }
    .m-HEAD,
    .m-OPTIONS { background: var(--bg-card); color: var(--text-muted); }

    .url-cell {
      font-family: var(--font-mono);
      font-size: 12.5px;
      word-break: break-all;
    }

    .url-param {
      color: var(--accent);
      font-weight: 600;
    }

    .mono-muted {
      font-family: var(--font-mono);
      font-size: 12px;
      color: var(--text-muted);
      word-break: break-all;
    }

    .jump-links {
      display: flex;
      gap: 6px;
      flex-wrap: wrap;
    }

    .jump-btn {
      border: 1px solid var(--border);
      background: var(--bg);
      color: var(--accent);
      font: inherit;
      font-size: 11.5px;
      font-weight: 500;
      padding: 3px 8px;
      border-radius: 6px;
      cursor: pointer;
    }

    .jump-btn:hover {
      background: var(--accent-soft);
      border-color: var(--accent-border);
    }

    .hidden { display: none !important; }

    @media (max-width: 820px) {
      .brand-sub { display: none; }
      .sidebar { width: 240px; }
      .search-kbd { display: none; }
    }
  </style>
</head>
<body>
  <div class="app">
    <header class="header">
      <div class="brand" id="brandBtn" title="Back to Overview">
        <span class="brand-icon">W</span>
        <span>Wayfinder Explorer</span>
        <span class="brand-sub" id="outputPathBadge"></span>
      </div>

      <nav class="nav-tabs" aria-label="Views">
        <button class="nav-tab active" data-view="explorer" id="tabExplorer">
          Files <span class="tab-count" id="tabFilesCount">0</span>
        </button>
        <button class="nav-tab" data-view="routes" id="tabRoutes">
          Routes <span class="tab-count" id="tabRoutesCount">0</span>
        </button>
      </nav>

      <div class="search-wrap">
        <span class="search-icon">&#x2315;</span>
        <input
          type="search"
          id="searchInput"
          class="search-input"
          placeholder="Search files, symbols, or routes..."
          autocomplete="off"
        />
        <span class="search-kbd">/</span>
      </div>

      <button class="icon-btn" id="themeToggle" title="Toggle light/dark theme">Theme</button>
    </header>

    <div class="workspace" id="explorerView">
      <aside class="sidebar" id="sidebar">
        <div class="cat-bar" id="catBar"></div>
        <div class="tree-scroll" id="fileTree"></div>
      </aside>
      <div class="sidebar-resizer" id="sidebarResizer" title="Drag to resize sidebar"></div>

      <main class="main">
        <section class="overview" id="overviewPane"></section>

        <section class="main hidden" id="fileViewerPane">
          <div class="editor-tabs hidden" id="editorTabs"></div>
          <div class="file-header">
            <span class="badge" id="viewerBadge"></span>
            <span class="file-path" id="viewerPath"></span>
            <span class="file-meta" id="viewerMeta"></span>
            <div class="file-actions">
              <button class="icon-btn" id="btnFind" title="Find in file (Ctrl/Cmd+F)">Find</button>
              <button class="icon-btn" id="btnWrap" title="Toggle word wrap">Wrap</button>
              <button class="icon-btn active" id="btnMinimap" title="Toggle minimap">Minimap</button>
              <button class="icon-btn" id="btnFontDec" title="Decrease font size">A-</button>
              <button class="icon-btn" id="btnFontInc" title="Increase font size">A+</button>
              <button class="icon-btn" id="btnCopyImport">Copy Import</button>
              <button class="icon-btn" id="btnCopyPath">Copy Path</button>
              <button class="icon-btn" id="btnCopyCode">Copy Code</button>
            </div>
          </div>
          <div class="symbols-bar hidden" id="symbolsBar"></div>
          <div class="monaco-wrap hidden" id="monacoContainer"></div>
          <div class="code-scroll" id="codeScroll">
            <table class="code-table"><tbody id="codeBody"></tbody></table>
          </div>
          <div class="editor-statusbar" id="editorStatusBar">
            <div class="statusbar-group">
              <span id="statusEngine"><span class="status-dot"></span>Loading Monaco...</span>
              <span id="statusHint">Hover for docs &middot; F12 / Cmd+Click to jump &middot; Shift+F12 references &middot; Cmd+Shift+O outline</span>
            </div>
            <div class="statusbar-group">
              <span id="statusCursor">Ln 1, Col 1</span>
              <span>TypeScript</span>
              <span>UTF-8</span>
            </div>
          </div>
        </section>
      </main>
    </div>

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

      var state = {
        view: "explorer",
        category: "all",
        methodFilter: "ALL",
        query: "",
        selectedFile: null,
        openTabs: [],
        highlightLine: null,
        wordWrap: "off",
        minimap: true,
        fontSize: savedFontSize,
        openDirs: {}
      };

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

      var elOutputBadge = document.getElementById("outputPathBadge");
      var elTabExplorer = document.getElementById("tabExplorer");
      var elTabRoutes = document.getElementById("tabRoutes");
      var elTabFilesCount = document.getElementById("tabFilesCount");
      var elTabRoutesCount = document.getElementById("tabRoutesCount");
      var elSearch = document.getElementById("searchInput");
      var elThemeToggle = document.getElementById("themeToggle");
      var elBrandBtn = document.getElementById("brandBtn");
      var elExplorerView = document.getElementById("explorerView");
      var elRoutesView = document.getElementById("routesView");
      var elCatBar = document.getElementById("catBar");
      var elFileTree = document.getElementById("fileTree");
      var elOverviewPane = document.getElementById("overviewPane");
      var elFileViewerPane = document.getElementById("fileViewerPane");
      var elViewerBadge = document.getElementById("viewerBadge");
      var elViewerPath = document.getElementById("viewerPath");
      var elViewerMeta = document.getElementById("viewerMeta");
      var elSymbolsBar = document.getElementById("symbolsBar");
      var elCodeBody = document.getElementById("codeBody");
      var elCodeScroll = document.getElementById("codeScroll");
      var elMonacoContainer = document.getElementById("monacoContainer");
      var elEditorTabs = document.getElementById("editorTabs");
      var elSidebar = document.getElementById("sidebar");
      var elSidebarResizer = document.getElementById("sidebarResizer");
      var elBtnFind = document.getElementById("btnFind");
      var elBtnWrap = document.getElementById("btnWrap");
      var elBtnMinimap = document.getElementById("btnMinimap");
      var elBtnFontDec = document.getElementById("btnFontDec");
      var elBtnFontInc = document.getElementById("btnFontInc");
      var elStatusEngine = document.getElementById("statusEngine");
      var elStatusCursor = document.getElementById("statusCursor");
      var elRoutesToolbar = document.getElementById("routesToolbar");
      var elRoutesBody = document.getElementById("routesBody");

      elOutputBadge.textContent = META.outputPath || "";
      elTabFilesCount.textContent = String(FILES.length);
      elTabRoutesCount.textContent = String(ROUTES.length);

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
        var prev = btn.textContent;
        btn.textContent = "Copied!";
        setTimeout(function () { btn.textContent = prev; }, 1200);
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

      // Lightweight single-pass TypeScript line syntax highlighter.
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

          // Line comment //
          if (ch === "/" && line[i + 1] === "/") {
            out += '<span class="hl-cmt">' + escapeHTML(line.slice(i)) + "</span>";
            break;
          }
          // Block comment start/continuation (/* or * )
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

          // String literal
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

          // Number
          if (/[0-9]/.test(ch) && (i === 0 || !/[A-Za-z0-9_$]/.test(line[i - 1]))) {
            var k = i;
            while (k < len && /[0-9._xXa-fA-F]/.test(line[k])) k++;
            out += '<span class="hl-num">' + escapeHTML(line.slice(i, k)) + "</span>";
            i = k;
            continue;
          }

          // Identifier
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
        var q = state.query.trim().toLowerCase();
        return FILES.filter(function (f) {
          if (state.category !== "all" && f.category !== state.category) return false;
          if (!q) return true;
          if (f.path.toLowerCase().indexOf(q) !== -1) return true;
          if (f.exports && f.exports.some(function (s) { return s.name.toLowerCase().indexOf(q) !== -1; })) {
            return true;
          }
          if (f.content.toLowerCase().indexOf(q) !== -1) return true;
          return false;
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

      function renderTreeNode(node, forceOpen) {
        var html = "";
        var dirNames = Object.keys(node.dirs).sort();
        dirNames.forEach(function (dn) {
          var d = node.dirs[dn];
          var isOpen = forceOpen || !!state.openDirs[d.path];
          html += '<div class="tree-dir' + (isOpen ? " open" : "") + '" data-dir="' + escapeHTML(d.path) + '">' +
            '<div class="tree-dir-row">' +
              '<span class="tree-chevron">&#x25B6;</span>' +
              '<span class="tree-name">' + escapeHTML(d.name) + "</span>" +
            "</div>" +
            '<div class="tree-dir-children">' + renderTreeNode(d, forceOpen) + "</div>" +
          "</div>";
        });

        node.files
          .slice()
          .sort(function (a, b) { return a.name.localeCompare(b.name); })
          .forEach(function (item) {
            var active = state.selectedFile === item.file.path ? " active" : "";
            html += '<div class="tree-file-row' + active + '" data-file="' + escapeHTML(item.file.path) + '" title="' + escapeHTML(item.file.path) + '">' +
              '<span class="cat-dot cat-' + item.file.category + '"></span>' +
              '<span class="tree-name">' + escapeHTML(item.name) + "</span>" +
            "</div>";
          });

        return html;
      }

      function renderTree() {
        var list = filteredFiles();
        if (list.length === 0) {
          elFileTree.innerHTML = '<div class="tree-empty">No generated files match your filter.</div>';
          return;
        }
        var tree = buildTree(list);
        var forceOpen = state.query.trim().length > 0;
        elFileTree.innerHTML = renderTreeNode(tree, forceOpen);
      }

      function renderOverview() {
        var c = META.counts || {};
        var cards = [
          { label: "Total Files", val: FILES.length, cat: "all", dot: "runtime" },
          { label: "Controller Actions", val: c.actions || 0, cat: "actions", dot: "actions" },
          { label: "Named Routes", val: c.routes || 0, cat: "routes", dot: "routes" },
          { label: "TypeScript Types", val: c.types || 0, cat: "types", dot: "types" },
          { label: "Zod Schemas", val: c.schemas || 0, cat: "schemas", dot: "schemas" }
        ];

        var html =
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
          '<div class="meta-card">' +
            "<h2>Generation Metadata</h2>" +
            '<div class="meta-grid">' +
              '<div class="meta-item"><span class="meta-key">Output Path</span><span class="meta-val">' + escapeHTML(META.outputPath || "-") + "</span></div>" +
              '<div class="meta-item"><span class="meta-key">Module Prefix</span><span class="meta-val">' + escapeHTML(META.modulePrefix || "-") + "</span></div>" +
              '<div class="meta-item"><span class="meta-key">Generated At (UTC)</span><span class="meta-val">' + escapeHTML(META.generatedAt || "-") + "</span></div>" +
              '<div class="meta-item"><span class="meta-key">Form Variants (--with-form)</span><span class="meta-val">' + (META.withForm ? "enabled" : "disabled") + "</span></div>" +
              '<div class="meta-item"><span class="meta-key">HTTP Helpers (--with-http)</span><span class="meta-val">' + (META.withHttp ? "enabled" : "disabled") + "</span></div>" +
              '<div class="meta-item"><span class="meta-key">Normalized Routes</span><span class="meta-val">' + ROUTES.length + "</span></div>" +
            "</div>" +
          "</div>";

        elOverviewPane.innerHTML = html;
      }

      function currentMonacoTheme() {
        return (document.documentElement.getAttribute("data-theme") || "light") === "dark"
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

            // Named imports: { A, B as C }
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

            // Namespace import: * as Name
            var nsMatch = clause.match(/\*\s+as\s+([A-Za-z_$][A-Za-z0-9_$]*)/);
            if (nsMatch) {
              map[nsMatch[1]] = { path: resolved, origName: null, isNamespace: true };
            }

            // Default import: Name or Name, { ... }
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

        // Walk upward to include preceding JSDoc or comment lines.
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

        // Walk downward up to 18 lines, stopping when braces balance back to 0.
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

        // Check for Member access: Namespace.member
        var beforeWord = lineText.slice(0, wordInfo.startColumn - 1);
        var nsMatch = beforeWord.match(/([A-Za-z_$][A-Za-z0-9_$]*)\.\s*$/);
        if (nsMatch) {
          var nsName = nsMatch[1];
          var nsImp = imports[nsName];
          if (nsImp && FILE_BY_PATH[nsImp.path]) {
            var targetSyms = FILE_SYMBOLS_CACHE[nsImp.path] || {};
            if (targetSyms[word]) {
              return {
                path: nsImp.path,
                sym: targetSyms[word],
                wordInfo: wordInfo
              };
            }
            return { path: nsImp.path, sym: null, wordInfo: wordInfo };
          }
        }

        // Check imported symbol directly
        if (imports[word]) {
          var imp = imports[word];
          if (imp.origName) {
            var syms = FILE_SYMBOLS_CACHE[imp.path] || {};
            return {
              path: imp.path,
              sym: syms[imp.origName] || null,
              wordInfo: wordInfo
            };
          }
          return { path: imp.path, sym: null, wordInfo: wordInfo };
        }

        // Check local file export
        var localSyms = FILE_SYMBOLS_CACHE[curPath] || {};
        if (localSyms[word]) {
          return { path: curPath, sym: localSyms[word], wordInfo: wordInfo };
        }

        // Fallback: unique global export match (e.g. runtime types)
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
        } else if (monacoState === "failed") {
          elStatusEngine.innerHTML = '<span class="status-dot fallback"></span>Offline Viewer';
        } else {
          elStatusEngine.innerHTML = '<span class="status-dot"></span>Loading Monaco...';
        }
      }

      function renderEditorTabs() {
        if (state.openTabs.length === 0) {
          elEditorTabs.classList.add("hidden");
          elEditorTabs.innerHTML = "";
          return;
        }
        elEditorTabs.classList.remove("hidden");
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
            '<span class="cat-dot cat-' + f.category + '"></span>' +
            '<span class="editor-tab-name">' + escapeHTML(label) + "</span>" +
            '<button class="editor-tab-close" data-close-tab="' + escapeHTML(fp) + '" title="Close tab">&times;</button>' +
          "</div>";
        }).join("");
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
                "editor.background": "#fafafa",
                "editorGutter.background": "#fafafa",
                "editor.lineHighlightBackground": "#0071e30f"
              }
            });
            m.editor.defineTheme("wayfinder-dark", {
              base: "vs-dark",
              inherit: true,
              rules: [],
              colors: {
                "editor.background": "#141416",
                "editorGutter.background": "#141416",
                "editor.lineHighlightBackground": "#2997ff18"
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

            // Hover provider: rich declaration & JSDoc preview across all generated files.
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

            // Definition provider: F12 / Cmd+Click / Alt+F12 Peek Definition across generated files.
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

            // Reference provider: Shift+F12 Find All References across generated files.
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

            // Document Symbol provider: Cmd/Ctrl+Shift+O outline for current file.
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

            // Make relative import paths clickable (Cmd/Ctrl+Click) across all generated files.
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
              resolveLink: function (link) {
                return link;
              }
            });

            // Intercept Go-to-Definition (F12 / Cmd+Click) and custom import links.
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
              stickyScroll: { enabled: true },
              scrollBeyondLastLine: false,
              renderLineHighlight: "line",
              fontSize: state.fontSize,
              lineHeight: Math.round(state.fontSize * 1.6),
              tabSize: 4,
              wordWrap: state.wordWrap,
              padding: { top: 12, bottom: 20 },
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

            // Intercept clicks on our custom wayfinder:// links.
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

            // Defer indexing all generated files into TypeScript extraLibs for rich hover types.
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

        elViewerBadge.className = "badge badge-" + file.category;
        elViewerBadge.textContent = file.category;
        elViewerPath.textContent = file.path;
        elViewerMeta.textContent = file.lines + " lines · " + formatBytes(file.size);

        if (file.exports && file.exports.length > 0) {
          elSymbolsBar.classList.remove("hidden");
          elSymbolsBar.innerHTML =
            '<span class="symbols-label">Exports:</span>' +
            file.exports.map(function (sym) {
              return '<button class="sym-pill" data-line="' + sym.line + '">' +
                '<span class="sym-kind">' + escapeHTML(sym.kind) + "</span>" +
                escapeHTML(sym.name) + "</button>";
            }).join("");
        } else {
          elSymbolsBar.classList.add("hidden");
          elSymbolsBar.innerHTML = "";
        }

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

        // Fallback viewer while Monaco loads or when offline.
        elMonacoContainer.classList.add("hidden");
        elCodeScroll.classList.remove("hidden");
        elCodeScroll.classList.toggle("wrap", state.wordWrap === "on");

        var lines = file.content.split("\n");
        if (lines.length > 1 && lines[lines.length - 1] === "") {
          lines.pop();
        }
        var q = state.query.trim();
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
        elRoutesToolbar.innerHTML = order
          .filter(function (m) { return m === "ALL" || methodCounts[m] > 0; })
          .map(function (m) {
            var active = state.methodFilter === m ? " active" : "";
            return '<button class="cat-pill' + active + '" data-method="' + m + '">' +
              m + ' <span class="n">' + (methodCounts[m] || 0) + "</span></button>";
          })
          .join("");
      }

      function renderRoutesTable() {
        renderRoutesToolbar();
        var q = state.query.trim().toLowerCase();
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
          var typesDisplay = "";
          if (r.requestType || r.responseType) {
            typesDisplay = escapeHTML(r.requestType || "void") + " &rarr; " + escapeHTML(r.responseType || "unknown");
          } else {
            typesDisplay = "&mdash;";
          }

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

      function expandAncestors(filePath) {
        var parts = filePath.split("/");
        var acc = "";
        for (var i = 0; i < parts.length - 1; i++) {
          acc = acc ? acc + "/" + parts[i] : parts[i];
          state.openDirs[acc] = true;
        }
      }

      function selectFile(filePath, line) {
        state.view = "explorer";
        state.selectedFile = FILE_BY_PATH[filePath] ? filePath : null;
        state.highlightLine = line || null;
        if (state.selectedFile) {
          if (state.openTabs.indexOf(state.selectedFile) === -1) {
            state.openTabs.push(state.selectedFile);
          }
          expandAncestors(state.selectedFile);
          var hash = "#file=" + encodeURIComponent(state.selectedFile);
          if (line) hash += "&L=" + line;
          history.replaceState(null, "", hash);
        } else {
          history.replaceState(null, "", "#overview");
        }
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

      function render() {
        elTabExplorer.classList.toggle("active", state.view === "explorer");
        elTabRoutes.classList.toggle("active", state.view === "routes");
        elExplorerView.classList.toggle("hidden", state.view !== "explorer");
        elRoutesView.classList.toggle("hidden", state.view !== "routes");

        if (state.view === "explorer") {
          renderCategoryBar();
          renderTree();
          renderFileViewer();
        } else {
          renderRoutesTable();
        }
      }

      function updateThemeButton() {
        var cur = document.documentElement.getAttribute("data-theme") || "light";
        elThemeToggle.textContent = cur === "dark" ? "Light" : "Dark";
      }

      // Events
      elBrandBtn.addEventListener("click", function () { selectFile(null); });
      elTabExplorer.addEventListener("click", function () { setView("explorer"); });
      elTabRoutes.addEventListener("click", function () { setView("routes"); });

      elThemeToggle.addEventListener("click", function () {
        var cur = document.documentElement.getAttribute("data-theme") || "light";
        var next = cur === "dark" ? "light" : "dark";
        document.documentElement.setAttribute("data-theme", next);
        try { localStorage.setItem("wayfinder-explorer-theme", next); } catch (e) {}
        updateThemeButton();
        if (monacoState === "ready" && window.monaco) {
          window.monaco.editor.setTheme(currentMonacoTheme());
        }
      });

      elBtnFind.addEventListener("click", function () {
        if (monacoState === "ready" && monacoEditor) {
          monacoEditor.focus();
          var act = monacoEditor.getAction("actions.find");
          if (act) act.run();
        } else {
          elSearch.focus();
          elSearch.select();
        }
      });

      elBtnWrap.addEventListener("click", function () {
        state.wordWrap = state.wordWrap === "on" ? "off" : "on";
        elBtnWrap.classList.toggle("active", state.wordWrap === "on");
        if (monacoState === "ready" && monacoEditor) {
          monacoEditor.updateOptions({ wordWrap: state.wordWrap });
        } else {
          elCodeScroll.classList.toggle("wrap", state.wordWrap === "on");
        }
      });

      elBtnMinimap.addEventListener("click", function () {
        state.minimap = !state.minimap;
        elBtnMinimap.classList.toggle("active", state.minimap);
        if (monacoState === "ready" && monacoEditor) {
          monacoEditor.updateOptions({ minimap: { enabled: state.minimap } });
        }
      });

      function setEditorFontSize(nextSize) {
        state.fontSize = Math.max(10, Math.min(22, nextSize));
        try { localStorage.setItem("wayfinder-explorer-fontsize", String(state.fontSize)); } catch (e) {}
        if (monacoState === "ready" && monacoEditor) {
          monacoEditor.updateOptions({
            fontSize: state.fontSize,
            lineHeight: Math.round(state.fontSize * 1.6)
          });
        }
        elCodeBody.style.fontSize = state.fontSize + "px";
      }

      elBtnFontDec.addEventListener("click", function () { setEditorFontSize(state.fontSize - 1); });
      elBtnFontInc.addEventListener("click", function () { setEditorFontSize(state.fontSize + 1); });

      elEditorTabs.addEventListener("click", function (e) {
        var closeBtn = e.target.closest("[data-close-tab]");
        if (closeBtn) {
          e.stopPropagation();
          closeTab(closeBtn.getAttribute("data-close-tab"));
          return;
        }
        var tab = e.target.closest("[data-tab-file]");
        if (tab) {
          selectFile(tab.getAttribute("data-tab-file"));
        }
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
          var w = Math.max(200, Math.min(560, e.clientX));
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

      elSearch.addEventListener("input", function () {
        state.query = elSearch.value;
        render();
      });

      document.addEventListener("keydown", function (e) {
        var activeTag = document.activeElement ? document.activeElement.tagName : "";
        var isTyping = activeTag === "INPUT" || activeTag === "TEXTAREA";
        if ((((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") || (e.key === "/" && !isTyping)) &&
            document.activeElement !== elSearch) {
          e.preventDefault();
          elSearch.focus();
          elSearch.select();
        } else if (e.key === "Escape" && document.activeElement === elSearch) {
          elSearch.value = "";
          state.query = "";
          elSearch.blur();
          render();
        }
      });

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
        if (matching.length > 0) {
          selectFile(matching[0].path);
        } else {
          render();
        }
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

      elSymbolsBar.addEventListener("click", function (e) {
        var pill = e.target.closest("[data-line]");
        if (!pill) return;
        var ln = parseInt(pill.getAttribute("data-line"), 10);
        if (ln > 0) selectFile(state.selectedFile, ln);
      });

      elCodeBody.addEventListener("click", function (e) {
        var td = e.target.closest(".code-ln");
        if (!td) return;
        var ln = parseInt(td.getAttribute("data-line"), 10);
        if (ln > 0) selectFile(state.selectedFile, ln);
      });

      document.getElementById("btnCopyPath").addEventListener("click", function () {
        if (state.selectedFile) copyText(state.selectedFile, this);
      });
      document.getElementById("btnCopyCode").addEventListener("click", function () {
        var f = FILE_BY_PATH[state.selectedFile];
        if (f) copyText(f.content, this);
      });
      document.getElementById("btnCopyImport").addEventListener("click", function () {
        var f = FILE_BY_PATH[state.selectedFile];
        if (f) copyText(buildImportSnippet(f), this);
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

      // Restore initial state from URL hash.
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
</html>
`
