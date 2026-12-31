package explorer

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

// buildGoWasmArtifactsFn can be overridden in tests to avoid compiling WASM repeatedly.
var buildGoWasmArtifactsFn = buildOrLoadCachedGoWasm

func writeGoWasmRuntime(outputPath string) ([]string, error) {
	wasmExecJS, wasmGzBytes, err := buildGoWasmArtifactsFn()
	if err != nil {
		return nil, err
	}

	runtimeDir := filepath.Join(outputPath, runtimeDirName)
	markerPath := filepath.Join(runtimeDir, runtimeMarkerFile)
	if err := target.WriteFileWithDirs(markerPath, "goravel-wayfinder-runtime\n"); err != nil {
		return nil, err
	}

	wasmExecPath := filepath.Join(runtimeDir, "wasm_exec.js")
	if err := target.WriteFileWithDirs(wasmExecPath, string(wasmExecJS)); err != nil {
		return nil, err
	}

	b64 := base64.StdEncoding.EncodeToString(wasmGzBytes)
	wasmJS := fmt.Sprintf("(function(g){g.__WAYFINDER_YAEGI_WASM_GZ_B64__=%q;})(typeof window!==\"undefined\"?window:globalThis);\n", b64)
	wasmJSPath := filepath.Join(runtimeDir, "yaegi.wasm.js")
	if err := target.WriteFileWithDirs(wasmJSPath, wasmJS); err != nil {
		return nil, err
	}

	return []string{wasmExecPath, wasmJSPath}, nil
}

func buildOrLoadCachedGoWasm() ([]byte, []byte, error) {
	wasmExecJS, err := readGoWasmExecJS()
	if err != nil {
		return nil, nil, err
	}

	runnerDir, err := locateWasmRunnerDir()
	if err != nil {
		return nil, nil, err
	}

	runnerMain, err := os.ReadFile(filepath.Join(runnerDir, "main.go"))
	if err != nil {
		return nil, nil, fmt.Errorf("wayfinder: failed to read wasmrunner/main.go: %w", err)
	}

	cacheKey := computeWasmCacheKey(runtime.Version(), runnerMain)
	cacheDir, err := os.UserCacheDir()
	if err != nil || strings.TrimSpace(cacheDir) == "" {
		cacheDir = os.TempDir()
	}
	cachePath := filepath.Join(cacheDir, "goravel-wayfinder", "yaegi-"+cacheKey+".wasm.gz")

	if cached, readErr := os.ReadFile(cachePath); readErr == nil && len(cached) > 0 {
		return wasmExecJS, cached, nil
	}

	tmpWasm := filepath.Join(os.TempDir(), "wayfinder-yaegi-"+cacheKey+".wasm")
	defer os.Remove(tmpWasm)

	cmd := exec.Command("go", "build", "-ldflags=-s -w", "-o", tmpWasm, ".")
	cmd.Dir = runnerDir
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, nil, fmt.Errorf("wayfinder: failed to compile Go WASM playground runtime: %w\n%s", err, strings.TrimSpace(string(out)))
	}

	rawWasm, err := os.ReadFile(tmpWasm)
	if err != nil {
		return nil, nil, fmt.Errorf("wayfinder: failed to read compiled Go WASM binary: %w", err)
	}

	var gzBuf bytes.Buffer
	gz, err := gzip.NewWriterLevel(&gzBuf, gzip.BestCompression)
	if err != nil {
		return nil, nil, err
	}
	if _, err := gz.Write(rawWasm); err != nil {
		_ = gz.Close()
		return nil, nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, nil, err
	}
	gzBytes := gzBuf.Bytes()

	// Best-effort cache write (atomic via temp file).
	if mkErr := os.MkdirAll(filepath.Dir(cachePath), 0o755); mkErr == nil {
		tmpCache := cachePath + ".tmp"
		if wErr := os.WriteFile(tmpCache, gzBytes, 0o644); wErr == nil {
			_ = os.Rename(tmpCache, cachePath)
		}
	}

	return wasmExecJS, gzBytes, nil
}

func locateWasmRunnerDir() (string, error) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("wayfinder: unable to determine explorer package directory")
	}
	dir := filepath.Join(filepath.Dir(thisFile), "wasmrunner")
	if _, err := os.Stat(filepath.Join(dir, "main.go")); err != nil {
		return "", fmt.Errorf("wayfinder: wasmrunner source not found at %s: %w", dir, err)
	}
	return dir, nil
}

func readGoWasmExecJS() ([]byte, error) {
	goroot := strings.TrimSpace(runtime.GOROOT())
	if goroot == "" {
		if out, err := exec.Command("go", "env", "GOROOT").Output(); err == nil {
			goroot = strings.TrimSpace(string(out))
		}
	}
	candidates := []string{
		filepath.Join(goroot, "lib", "wasm", "wasm_exec.js"),
		filepath.Join(goroot, "misc", "wasm", "wasm_exec.js"),
	}
	for _, p := range candidates {
		if raw, err := os.ReadFile(p); err == nil && len(raw) > 0 {
			return raw, nil
		}
	}
	return nil, fmt.Errorf("wayfinder: wasm_exec.js not found under GOROOT (%s)", goroot)
}

func computeWasmCacheKey(goVersion string, runnerSrc []byte) string {
	h := sha256.New()
	h.Write([]byte(goVersion))
	h.Write([]byte("|yaegi-v1|"))
	h.Write(runnerSrc)
	return hex.EncodeToString(h.Sum(nil))[:16]
}
