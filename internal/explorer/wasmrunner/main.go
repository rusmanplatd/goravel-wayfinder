//go:build js && wasm

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"io/fs"
	"path"
	"strings"
	"syscall/js"
	"testing/fstest"
	"time"
	"unicode"

	"github.com/traefik/yaegi/interp"
	"github.com/traefik/yaegi/stdlib"
)

type runRequest struct {
	EntryFile  string            `json:"entryFile"`
	ModulePath string            `json:"modulePath"`
	BaseURL    string            `json:"baseUrl"`
	Files      map[string]string `json:"files"`
}

type runResponse struct {
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	Error      string `json:"error,omitempty"`
	DurationMs int64  `json:"durationMs"`
}

func main() {
	js.Global().Set("__wayfinderRunGo", js.FuncOf(func(this js.Value, args []js.Value) any {
		var reqStr string
		if len(args) > 0 {
			reqStr = args[0].String()
		}

		handler := js.FuncOf(func(this js.Value, promiseArgs []js.Value) any {
			resolve := promiseArgs[0]
			go func() {
				resp := executeGo(reqStr)
				raw, _ := json.Marshal(resp)
				resolve.Invoke(string(raw))
			}()
			return nil
		})

		promiseCtor := js.Global().Get("Promise")
		return promiseCtor.New(handler)
	}))

	js.Global().Set("__wayfinderGoReady", true)
	select {}
}

func executeGo(reqJSON string) (resp runResponse) {
	start := time.Now()
	defer func() {
		if r := recover(); r != nil {
			resp.Error = fmt.Sprintf("panic: %v", r)
		}
		resp.DurationMs = time.Since(start).Milliseconds()
	}()

	var req runRequest
	if err := json.Unmarshal([]byte(reqJSON), &req); err != nil {
		resp.Error = fmt.Sprintf("invalid run request: %v", err)
		return resp
	}

	entrySrc, ok := req.Files[req.EntryFile]
	if !ok {
		resp.Error = fmt.Sprintf("entry file not found: %s", req.EntryFile)
		return resp
	}

	modPath := strings.TrimSpace(req.ModulePath)
	if modPath == "" {
		modPath = parseGoModPath(req.Files["go.mod"])
	}
	if modPath == "" {
		modPath = "wayfinder"
	}

	memFS := buildVirtualFS(modPath, entrySrc, req.Files)

	var stdoutBuf, stderrBuf bytes.Buffer
	env := []string{}
	if strings.TrimSpace(req.BaseURL) != "" {
		env = append(env, "WAYFINDER_BASE_URL="+strings.TrimSpace(req.BaseURL))
	}

	i := interp.New(interp.Options{
		GoPath:               "go",
		SourcecodeFilesystem: memFS,
		Stdout:               &stdoutBuf,
		Stderr:               &stderrBuf,
		Env:                  env,
	})

	if err := i.Use(stdlib.Symbols); err != nil {
		resp.Stdout = stdoutBuf.String()
		resp.Stderr = stderrBuf.String()
		resp.Error = fmt.Sprintf("failed to load Go stdlib: %v", err)
		return resp
	}

	_, err := i.Eval(entrySrc)
	resp.Stdout = stdoutBuf.String()
	resp.Stderr = stderrBuf.String()
	if err != nil {
		resp.Error = err.Error()
		return resp
	}

	return resp
}

// buildVirtualFS mounts only the packages and declarations reachable from entrySrc
// so large generated SDKs (hundreds of controllers / thousands of models) execute
// in milliseconds inside browser WASM instead of stalling the main thread.
func buildVirtualFS(modPath, entrySrc string, files map[string]string) fs.FS {
	cleaned := make(map[string]string, len(files))
	byDir := make(map[string][]string)

	for rel, content := range files {
		clean := strings.TrimPrefix(path.Clean(strings.ReplaceAll(rel, "\\", "/")), "/")
		if clean == "" || clean == "." || strings.HasPrefix(clean, "..") {
			continue
		}
		if strings.HasPrefix(clean, "playground/") {
			continue
		}
		cleaned[clean] = content
		if strings.HasSuffix(clean, ".go") {
			dir := path.Dir(clean)
			byDir[dir] = append(byDir[dir], clean)
		}
	}

	neededIdents := make(map[string]bool)
	extractIdents(entrySrc, neededIdents)

	kept := make(map[string]string)
	if goMod, ok := cleaned["go.mod"]; ok {
		kept["go.mod"] = goMod
	}

	// Always include wayfinder/ runtime files.
	for _, rel := range byDir["wayfinder"] {
		kept[rel] = cleaned[rel]
	}

	// Include imported actions/ and routes/ directories, pruning unreferenced controller files.
	importedDirs := make(map[string]bool)
	collectModuleImports(modPath, entrySrc, importedDirs)

	for dir := range importedDirs {
		dirFiles := byDir[dir]
		if len(dirFiles) == 0 {
			continue
		}
		if strings.HasPrefix(dir, "actions") {
			matched := 0
			for _, rel := range dirFiles {
				base := strings.TrimSuffix(path.Base(rel), ".go")
				if strings.Contains(entrySrc, snakeToPascal(base)) {
					kept[rel] = cleaned[rel]
					extractIdents(cleaned[rel], neededIdents)
					collectModuleImports(modPath, cleaned[rel], importedDirs)
					matched++
				}
			}
			if matched == 0 {
				for _, rel := range dirFiles {
					kept[rel] = cleaned[rel]
					extractIdents(cleaned[rel], neededIdents)
					collectModuleImports(modPath, cleaned[rel], importedDirs)
				}
			}
		} else if !strings.HasPrefix(dir, "types") {
			for _, rel := range dirFiles {
				kept[rel] = cleaned[rel]
				extractIdents(cleaned[rel], neededIdents)
				collectModuleImports(modPath, cleaned[rel], importedDirs)
			}
		}
	}

	// Transitively resolve and AST-prune only the types/ packages actually imported.
	processedTypeDirs := make(map[string]bool)
	for pass := 0; pass < 6; pass++ {
		progress := false
		for dir := range importedDirs {
			if !strings.HasPrefix(dir, "types") {
				continue
			}
			for _, rel := range byDir[dir] {
				raw := cleaned[rel]
				var out string
				var added bool
				if len(raw) > 4096 {
					out, added = pruneTypesFile(raw, neededIdents)
				} else {
					out = raw
					if !processedTypeDirs[dir] {
						extractIdents(raw, neededIdents)
						added = true
					}
				}
				if kept[rel] != out {
					kept[rel] = out
					progress = true
				}
				if added || !processedTypeDirs[dir] {
					before := len(importedDirs)
					collectModuleImports(modPath, out, importedDirs)
					if len(importedDirs) > before {
						progress = true
					}
				}
			}
			processedTypeDirs[dir] = true
		}
		if !progress {
			break
		}
	}

	m := fstest.MapFS{}
	for rel, content := range kept {
		targetPath := path.Join("go/src", modPath, rel)
		m[targetPath] = &fstest.MapFile{
			Data: []byte(content),
			Mode: 0o644,
		}
	}
	return m
}

func collectModuleImports(modPath, src string, out map[string]bool) {
	prefix := `"` + modPath + `/`
	idx := 0
	for {
		pos := strings.Index(src[idx:], prefix)
		if pos == -1 {
			return
		}
		start := idx + pos + len(prefix)
		end := strings.IndexByte(src[start:], '"')
		if end == -1 {
			return
		}
		relDir := strings.Trim(src[start:start+end], "/")
		if relDir != "" {
			out[relDir] = true
		}
		idx = start + end + 1
	}
}

func extractIdents(src string, out map[string]bool) {
	var cur []byte
	for i := 0; i < len(src); i++ {
		c := src[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' {
			cur = append(cur, c)
		} else if len(cur) > 0 {
			out[string(cur)] = true
			cur = cur[:0]
		}
	}
	if len(cur) > 0 {
		out[string(cur)] = true
	}
}

func snakeToPascal(s string) string {
	var b strings.Builder
	for _, p := range strings.Split(s, "_") {
		if p == "" {
			continue
		}
		r := []rune(p)
		b.WriteRune(unicode.ToUpper(r[0]))
		b.WriteString(string(r[1:]))
	}
	return b.String()
}

func pruneTypesFile(content string, needed map[string]bool) (string, bool) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "types.go", content, 0)
	if err != nil {
		return content, false
	}

	type declItem struct {
		decl  ast.Decl
		names []string
		refs  []string
		keep  bool
	}

	var items []*declItem
	var importDecls []*ast.GenDecl

	for _, d := range file.Decls {
		if gd, ok := d.(*ast.GenDecl); ok && gd.Tok == token.IMPORT {
			importDecls = append(importDecls, gd)
			continue
		}
		it := &declItem{decl: d}
		switch td := d.(type) {
		case *ast.GenDecl:
			for _, spec := range td.Specs {
				switch sp := spec.(type) {
				case *ast.TypeSpec:
					it.names = append(it.names, sp.Name.Name)
				case *ast.ValueSpec:
					for _, n := range sp.Names {
						it.names = append(it.names, n.Name)
					}
				}
			}
		case *ast.FuncDecl:
			it.names = append(it.names, td.Name.Name)
		}
		ast.Inspect(d, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				it.refs = append(it.refs, id.Name)
			}
			return true
		})
		items = append(items, it)
	}

	changed := true
	addedAny := false
	for changed {
		changed = false
		for _, it := range items {
			if it.keep {
				continue
			}
			for _, name := range it.names {
				if needed[name] {
					it.keep = true
					changed = true
					addedAny = true
					for _, ref := range it.refs {
						needed[ref] = true
					}
					break
				}
			}
		}
	}

	usedRefs := make(map[string]bool)
	var keptDecls []ast.Decl
	for _, it := range items {
		if it.keep {
			keptDecls = append(keptDecls, it.decl)
			for _, r := range it.refs {
				usedRefs[r] = true
			}
		}
	}

	var finalDecls []ast.Decl
	for _, gd := range importDecls {
		var keptSpecs []ast.Spec
		for _, sp := range gd.Specs {
			imp := sp.(*ast.ImportSpec)
			alias := ""
			if imp.Name != nil {
				alias = imp.Name.Name
			} else {
				alias = path.Base(strings.Trim(imp.Path.Value, `"`))
			}
			if alias == "_" || alias == "." || usedRefs[alias] {
				keptSpecs = append(keptSpecs, sp)
			}
		}
		if len(keptSpecs) > 0 {
			clone := *gd
			clone.Specs = keptSpecs
			finalDecls = append(finalDecls, &clone)
		}
	}
	finalDecls = append(finalDecls, keptDecls...)
	file.Decls = finalDecls

	var buf bytes.Buffer
	if err := printer.Fprint(&buf, fset, file); err != nil {
		return content, false
	}
	return buf.String(), addedAny
}

func parseGoModPath(goMod string) string {
	for _, line := range strings.Split(goMod, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, "module "))
		}
	}
	return ""
}
