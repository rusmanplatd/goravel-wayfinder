//go:build js && wasm

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"syscall/js"
	"testing/fstest"
	"time"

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

	memFS := buildVirtualFS(modPath, req.Files)

	var stdoutBuf, stderrBuf bytes.Buffer
	env := []string{}
	if strings.TrimSpace(req.BaseURL) != "" {
		env = append(env, "WAYFINDER_BASE_URL="+strings.TrimSpace(req.BaseURL))
	}

	i := interp.New(interp.Options{
		GoPath:               "/go",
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

func buildVirtualFS(modPath string, files map[string]string) fs.FS {
	m := fstest.MapFS{}
	for rel, content := range files {
		clean := strings.TrimPrefix(path.Clean(strings.ReplaceAll(rel, "\\", "/")), "/")
		if clean == "" || clean == "." || strings.HasPrefix(clean, "..") {
			continue
		}
		if strings.HasPrefix(clean, "playground/") {
			continue
		}
		targetPath := path.Join("go/src", modPath, clean)
		m[targetPath] = &fstest.MapFile{
			Data: []byte(content),
			Mode: 0o644,
		}
	}
	return m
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
