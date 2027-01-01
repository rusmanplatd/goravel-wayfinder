package explorer

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

const (
	pyodideVersion = "0.27.5"
	pyodideCDNBase = "https://cdn.jsdelivr.net/pyodide/v" + pyodideVersion + "/full/"
)

var pyodideCoreFiles = []string{
	"pyodide.js",
	"pyodide.asm.js",
	"pyodide.asm.wasm",
	"python_stdlib.zip",
	"pyodide-lock.json",
}

// fetchPyodideArtifactsFn returns a gzip-compressed JSON bundle mapping asset filenames
// to base64-encoded bytes. Overridable in tests to avoid network access.
var fetchPyodideArtifactsFn = fetchOrLoadCachedPyodideBundle

func writePythonOfflineRuntime(outputPath string) ([]string, error) {
	bundleGzBytes, err := fetchPyodideArtifactsFn()
	if err != nil {
		return nil, err
	}

	runtimeDir := filepath.Join(outputPath, runtimeDirName)
	markerPath := filepath.Join(runtimeDir, runtimeMarkerFile)
	if err := target.WriteFileWithDirs(markerPath, "goravel-wayfinder-runtime\n"); err != nil {
		return nil, err
	}

	bridgePath := filepath.Join(runtimeDir, "python-bridge.js")
	if err := target.WriteFileWithDirs(bridgePath, pythonBridgeJS); err != nil {
		return nil, err
	}

	b64 := base64.StdEncoding.EncodeToString(bundleGzBytes)
	runtimeJS := fmt.Sprintf("(function(g){g.__WAYFINDER_PYODIDE_BUNDLE_GZ_B64__=%q;})(typeof window!==\"undefined\"?window:globalThis);\n", b64)
	runtimeJSPath := filepath.Join(runtimeDir, "pyodide-runtime.js")
	if err := target.WriteFileWithDirs(runtimeJSPath, runtimeJS); err != nil {
		return nil, err
	}

	return []string{bridgePath, runtimeJSPath}, nil
}

func resolvePyodideCacheDir() string {
	if override := strings.TrimSpace(os.Getenv("WAYFINDER_PYODIDE_CACHE_DIR")); override != "" {
		return override
	}
	cacheDir, err := os.UserCacheDir()
	if err != nil || strings.TrimSpace(cacheDir) == "" {
		cacheDir = os.TempDir()
	}
	return filepath.Join(cacheDir, "goravel-wayfinder", "pyodide-"+pyodideVersion)
}

func fetchOrLoadCachedPyodideBundle() ([]byte, error) {
	cacheDir := resolvePyodideCacheDir()
	bundleCachePath := filepath.Join(cacheDir, "wayfinder-pyodide-pydantic.bundle.json.gz")
	if cached, err := os.ReadFile(bundleCachePath); err == nil && len(cached) > 0 {
		return cached, nil
	}

	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return nil, fmt.Errorf("wayfinder: failed to create pyodide cache dir: %w", err)
	}

	assets := make(map[string]string)

	// 1. Ensure core Pyodide assets are cached.
	for _, name := range pyodideCoreFiles {
		raw, err := ensureCachedPyodideFile(cacheDir, name)
		if err != nil {
			return nil, err
		}
		assets[name] = base64.StdEncoding.EncodeToString(raw)
	}

	// 2. Parse pyodide-lock.json and resolve pydantic + transitive dependencies.
	lockRaw, err := os.ReadFile(filepath.Join(cacheDir, "pyodide-lock.json"))
	if err != nil {
		return nil, fmt.Errorf("wayfinder: failed to read pyodide-lock.json: %w", err)
	}
	wheelFiles, err := resolvePyodidePackageWheels(lockRaw, []string{"pydantic"})
	if err != nil {
		return nil, err
	}
	for _, wf := range wheelFiles {
		raw, err := ensureCachedPyodideFile(cacheDir, wf)
		if err != nil {
			return nil, err
		}
		assets[wf] = base64.StdEncoding.EncodeToString(raw)
	}

	jsonBytes, err := json.Marshal(assets)
	if err != nil {
		return nil, fmt.Errorf("wayfinder: failed to marshal pyodide offline bundle: %w", err)
	}

	var gzBuf bytes.Buffer
	gz, err := gzip.NewWriterLevel(&gzBuf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := gz.Write(jsonBytes); err != nil {
		_ = gz.Close()
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	gzBytes := gzBuf.Bytes()

	tmpPath := bundleCachePath + ".tmp"
	if wErr := os.WriteFile(tmpPath, gzBytes, 0o644); wErr == nil {
		_ = os.Rename(tmpPath, bundleCachePath)
	}
	return gzBytes, nil
}

func ensureCachedPyodideFile(cacheDir, filename string) ([]byte, error) {
	localPath := filepath.Join(cacheDir, filename)
	if data, err := os.ReadFile(localPath); err == nil && len(data) > 0 {
		return data, nil
	}

	client := &http.Client{Timeout: 120 * time.Second}
	url := pyodideCDNBase + filename
	resp, err := client.Get(url)
	if err != nil {
		return nil, fmt.Errorf("wayfinder: failed to download Pyodide asset %s (set WAYFINDER_PYODIDE_CACHE_DIR for air-gapped builds): %w", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("wayfinder: unexpected HTTP %d downloading Pyodide asset %s", resp.StatusCode, url)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("wayfinder: failed to read Pyodide asset %s: %w", url, err)
	}

	tmpPath := localPath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o644); err == nil {
		_ = os.Rename(tmpPath, localPath)
	}
	return data, nil
}

type pyodideLockFile struct {
	Packages map[string]struct {
		FileName string   `json:"file_name"`
		Depends  []string `json:"depends"`
	} `json:"packages"`
}

func resolvePyodidePackageWheels(lockRaw []byte, roots []string) ([]string, error) {
	var lock pyodideLockFile
	if err := json.Unmarshal(lockRaw, &lock); err != nil {
		return nil, fmt.Errorf("wayfinder: failed to parse pyodide-lock.json: %w", err)
	}

	visited := make(map[string]bool)
	queue := append([]string(nil), roots...)
	var files []string

	for len(queue) > 0 {
		name := strings.ToLower(strings.TrimSpace(queue[0]))
		queue = queue[1:]
		if name == "" || visited[name] {
			continue
		}
		visited[name] = true
		pkg, ok := lock.Packages[name]
		if !ok {
			// Try underscore/hyphen normalization.
			alt := strings.ReplaceAll(name, "_", "-")
			if p2, ok2 := lock.Packages[alt]; ok2 {
				pkg = p2
				ok = true
			} else {
				alt2 := strings.ReplaceAll(name, "-", "_")
				if p3, ok3 := lock.Packages[alt2]; ok3 {
					pkg = p3
					ok = true
				}
			}
		}
		if !ok {
			continue
		}
		if pkg.FileName != "" {
			files = append(files, pkg.FileName)
		}
		for _, dep := range pkg.Depends {
			if !visited[strings.ToLower(strings.TrimSpace(dep))] {
				queue = append(queue, dep)
			}
		}
	}

	sort.Strings(files)
	return files, nil
}

const pythonBridgeJS = `(function (global) {
  "use strict";

  var OFFLINE_ORIGIN = "https://wayfinder-offline.local/pyodide/";
  var assetMap = null;
  var pyodideInstance = null;
  var initPromise = null;
  var fetchPatched = false;

  function guessMime(name) {
    if (name.endsWith(".wasm")) return "application/wasm";
    if (name.endsWith(".js") || name.endsWith(".mjs")) return "application/javascript";
    if (name.endsWith(".json")) return "application/json";
    if (name.endsWith(".zip") || name.endsWith(".whl")) return "application/zip";
    return "application/octet-stream";
  }

  function decodeBase64(b64) {
    var bin = atob(b64);
    var out = new Uint8Array(bin.length);
    for (var i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
    return out;
  }

  async function gunzipBytes(gzBytes) {
    if (typeof DecompressionStream !== "function") {
      throw new Error("Browser does not support DecompressionStream('gzip') required to unpack offline Python runtime.");
    }
    var ds = new DecompressionStream("gzip");
    var stream = new Response(gzBytes).body.pipeThrough(ds);
    return new Uint8Array(await new Response(stream).arrayBuffer());
  }

  function installFetchInterceptor() {
    if (fetchPatched || typeof global.fetch !== "function") return;
    fetchPatched = true;
    var origFetch = global.fetch.bind(global);
    global.fetch = function (input, init) {
      var url = typeof input === "string"
        ? input
        : (input && typeof input.url === "string"
          ? input.url
          : (input && typeof input.href === "string" ? input.href : String(input || "")));
      if (url && url.indexOf(OFFLINE_ORIGIN) === 0 && assetMap) {
        var rel = url.slice(OFFLINE_ORIGIN.length).split("?")[0];
        var bytes = assetMap.get(rel);
        if (bytes) {
          return Promise.resolve(new Response(bytes, {
            status: 200,
            headers: { "Content-Type": guessMime(rel) }
          }));
        }
        return Promise.resolve(new Response("Offline Pyodide asset not found: " + rel, { status: 404 }));
      }
      return origFetch(input, init);
    };
  }

  function loadScriptText(jsText) {
    if (typeof document !== "undefined" && document.head) {
      var s = document.createElement("script");
      s.textContent = jsText;
      document.head.appendChild(s);
      s.remove();
      return;
    }
    var fn = new Function(jsText);
    fn.call(global);
  }

  async function ensurePyodideReady() {
    if (pyodideInstance) return pyodideInstance;
    if (initPromise) return initPromise;

    initPromise = (async function () {
      if (!global.__WAYFINDER_PYODIDE_BUNDLE_GZ_B64__) {
        throw new Error("Offline Python runtime bundle missing in ./wayfinder-runtime/pyodide-runtime.js");
      }
      var gzBytes = decodeBase64(global.__WAYFINDER_PYODIDE_BUNDLE_GZ_B64__);
      var jsonBytes = await gunzipBytes(gzBytes);
      var rawMap = JSON.parse(new TextDecoder().decode(jsonBytes));

      assetMap = new Map();
      Object.keys(rawMap).forEach(function (k) {
        assetMap.set(k, decodeBase64(rawMap[k]));
      });

      installFetchInterceptor();

      if (typeof global._createPyodideModule !== "function") {
        var pyodideAsmBytes = assetMap.get("pyodide.asm.js");
        if (!pyodideAsmBytes) {
          throw new Error("pyodide.asm.js missing from offline bundle");
        }
        loadScriptText(new TextDecoder().decode(pyodideAsmBytes));
      }

      if (typeof global.loadPyodide !== "function") {
        var pyodideJsBytes = assetMap.get("pyodide.js");
        if (!pyodideJsBytes) {
          throw new Error("pyodide.js missing from offline bundle");
        }
        loadScriptText(new TextDecoder().decode(pyodideJsBytes));
      }

      var py = await global.loadPyodide({
        indexURL: OFFLINE_ORIGIN,
        fullStdLib: false
      });

      try {
        await py.loadPackage("pydantic");
      } catch (pkgErr) {
        // Allow execution even if a minimal test bundle omits pydantic wheels.
        console.warn("Wayfinder Pyodide pydantic load warning:", pkgErr);
      }

      pyodideInstance = py;
      return py;
    })().catch(function (err) {
      initPromise = null;
      throw err;
    });

    return initPromise;
  }

  var PY_BOOTSTRAP = [
    "import asyncio, io, importlib, json, os, sys, types",
    "_wf_http_state = {'base_url': ''}",
    "def _wf_install_http_shims(default_base_url):",
    "    import js",
    "    _wf_http_state['base_url'] = default_base_url or ''",
    "    os.environ['WAYFINDER_BASE_URL'] = _wf_http_state['base_url']",
    "    def _resolve(url):",
    "        if url.startswith('http://') or url.startswith('https://'):",
    "            return url",
    "        base = _wf_http_state.get('base_url', '')",
    "        if base:",
    "            return base.rstrip('/') + ('/' + url.lstrip('/'))",
    "        return url",
    "    # Browser XHR shim for psf/requests",
    "    if 'requests' not in sys.modules:",
    "        req_mod = types.ModuleType('requests')",
    "        class _Response:",
    "            def __init__(self, status_code, reason, text, headers):",
    "                self.status_code = status_code",
    "                self.reason = reason",
    "                self.text = text",
    "                self.content = text.encode('utf-8')",
    "                self.headers = headers",
    "            def json(self):",
    "                return json.loads(self.text)",
    "        class Session:",
    "            def request(self, method, url, json=None, data=None, headers=None, timeout=None):",
    "                xhr = js.XMLHttpRequest.new()",
    "                xhr.open(method, _resolve(url), False)",
    "                hdrs = dict(headers or {})",
    "                body = None",
    "                if json is not None:",
    "                    import json as _j",
    "                    body = _j.dumps(json)",
    "                    hdrs.setdefault('Content-Type', 'application/json')",
    "                elif data is not None:",
    "                    body = data",
    "                for k, v in hdrs.items():",
    "                    xhr.setRequestHeader(str(k), str(v))",
    "                xhr.send(body)",
    "                return _Response(int(xhr.status), str(xhr.statusText or ''), str(xhr.responseText or ''), {})",
    "            def close(self): pass",
    "        req_mod.Session = Session",
    "        req_mod.Response = _Response",
    "        sys.modules['requests'] = req_mod",
    "    # Browser fetch shim for aio-libs/aiohttp",
    "    if 'aiohttp' not in sys.modules:",
    "        aio_mod = types.ModuleType('aiohttp')",
    "        class ClientTimeout:",
    "            def __init__(self, total=None):",
    "                self.total = total",
    "        class _ClientResponse:",
    "            def __init__(self, status, reason, body_text):",
    "                self.status = status",
    "                self.reason = reason",
    "                self._body_text = body_text",
    "            async def text(self):",
    "                return self._body_text",
    "            async def json(self):",
    "                return json.loads(self._body_text)",
    "            async def __aenter__(self): return self",
    "            async def __aexit__(self, *a): return None",
    "        class _RequestCtx:",
    "            def __init__(self, coro):",
    "                self._coro = coro",
    "                self._resp = None",
    "            async def __aenter__(self):",
    "                self._resp = await self._coro",
    "                return self._resp",
    "            async def __aexit__(self, *a): return None",
    "        class ClientSession:",
    "            def __init__(self, timeout=None):",
    "                self.timeout = timeout",
    "                self.closed = False",
    "            async def __aenter__(self): return self",
    "            async def __aexit__(self, *a): await self.close()",
    "            async def close(self): self.closed = True",
    "            def request(self, method, url, json=None, data=None, headers=None, timeout=None):",
    "                async def _do():",
    "                    import pyodide.http",
    "                    hdrs = dict(headers or {})",
    "                    kwargs = {'method': method, 'headers': hdrs}",
    "                    if json is not None:",
    "                        import json as _j",
    "                        kwargs['body'] = _j.dumps(json)",
    "                        hdrs.setdefault('Content-Type', 'application/json')",
    "                    elif data is not None:",
    "                        kwargs['body'] = data",
    "                    r = await pyodide.http.pyfetch(_resolve(url), **kwargs)",
    "                    txt = await r.string()",
    "                    return _ClientResponse(int(r.status), str(getattr(r, 'status_text', '') or ''), txt)",
    "                return _RequestCtx(_do())",
    "        aio_mod.ClientSession = ClientSession",
    "        aio_mod.ClientTimeout = ClientTimeout",
    "        sys.modules['aiohttp'] = aio_mod"
  ].join("\n");

  function mkdirpFS(FS, dirPath) {
    var parts = dirPath.split("/").filter(Boolean);
    var cur = "";
    for (var i = 0; i < parts.length; i++) {
      cur += "/" + parts[i];
      try { FS.mkdir(cur); } catch (e) {}
    }
  }

  global.__wayfinderRunPython = async function (reqJSON) {
    var started = Date.now();
    try {
      var req = JSON.parse(reqJSON || "{}");
      var py = await ensurePyodideReady();
      var FS = py.FS;
      var files = req.files || {};

      mkdirpFS(FS, "/wayfinder/src");
      Object.keys(files).forEach(function (rel) {
        var norm = String(rel).replace(/^\/+/, "");
        var full = "/wayfinder/" + norm;
        var idx = full.lastIndexOf("/");
        if (idx > 0) mkdirpFS(FS, full.slice(0, idx));
        FS.writeFile(full, String(files[rel] || ""), { encoding: "utf8" });
      });

      var entryPath = String(req.entryFile || "").replace(/^\/+/, "");
      var entryCode = files[req.entryFile] || "";

      py.globals.set("__wf_base_url", String(req.baseUrl || ""));
      py.globals.set("__wf_entry_code", String(entryCode));
      py.globals.set("__wf_entry_path", "/wayfinder/" + entryPath);

      await py.runPythonAsync(PY_BOOTSTRAP);
      var resultJSON = await py.runPythonAsync([
        "import contextlib, io, importlib, sys, traceback",
        "for _p in ['/wayfinder/src', '/wayfinder']:",
        "    if _p not in sys.path:",
        "        sys.path.insert(0, _p)",
        "importlib.invalidate_caches()",
        "_wf_install_http_shims(__wf_base_url)",
        "_out = io.StringIO()",
        "_err = io.StringIO()",
        "_err_msg = ''",
        "with contextlib.redirect_stdout(_out), contextlib.redirect_stderr(_err):",
        "    try:",
        "        _ns = {'__name__': '__main__', '__file__': __wf_entry_path}",
        "        import ast",
        "        _tree = ast.parse(__wf_entry_code, filename=__wf_entry_path)",
        "        _has_top_await = any(isinstance(n, (ast.Await, ast.AsyncWith, ast.AsyncFor)) for n in ast.walk(_tree))",
        "        if _has_top_await:",
        "            _indented = '\\n'.join('    ' + ln for ln in __wf_entry_code.splitlines())",
        "            _wrapped = 'async def __wf_async_entry__():\\n' + (_indented or '    pass') + '\\n'",
        "            exec(compile(_wrapped, __wf_entry_path, 'exec'), _ns)",
        "            await _ns['__wf_async_entry__']()",
        "        else:",
        "            exec(compile(__wf_entry_code, __wf_entry_path, 'exec'), _ns)",
        "    except Exception:",
        "        _err_msg = traceback.format_exc()",
        "json.dumps({'stdout': _out.getvalue(), 'stderr': _err.getvalue(), 'error': _err_msg})"
      ].join("\n"));

      var parsed = JSON.parse(String(resultJSON || "{}"));
      parsed.durationMs = Date.now() - started;
      return JSON.stringify(parsed);
    } catch (err) {
      return JSON.stringify({
        stdout: "",
        stderr: "",
        error: err && err.message ? err.message : String(err),
        durationMs: Date.now() - started
      });
    }
  };
})(typeof window !== "undefined" ? window : globalThis);
`
