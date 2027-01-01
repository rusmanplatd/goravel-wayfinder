package explorer

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

func TestTSOfflineRuntimeEmissionAndTranspilation(t *testing.T) {
	outDir := t.TempDir()
	sample := filepath.Join(outDir, "wayfinder", "index.ts")
	require.NoError(t, target.WriteFileWithDirs(sample, "export const ping = () => 'pong';\n"))

	res, err := Generate(Input{
		Target:         contracts.TargetTypeScript,
		OutputPath:     outDir,
		GeneratedFiles: []string{sample},
	})
	require.NoError(t, err)
	require.Len(t, res.RuntimeFiles, 1)

	offlineJS := filepath.Join(outDir, runtimeDirName, "ts-offline.js")
	assert.Equal(t, offlineJS, res.RuntimeFiles[0])
	assert.FileExists(t, offlineJS)

	// Verify valid JS syntax & basic TS transpilation via node if available.
	if nodeBin, lookErr := exec.LookPath("node"); lookErr == nil {
		script := `
const fs = require("fs");
eval(fs.readFileSync(process.argv[1], "utf8"));
const js = globalThis.__WAYFINDER_TS_TRANSPILE__(
  "import type { Foo } from './t';\nimport { ping } from '../wayfinder';\nexport interface Bar { id: number; }\nexport const msg: string = ping() as string;\nconsole.log(msg);\n"
);
if (!js.includes('require("../wayfinder")')) throw new Error("missing require: " + js);
if (js.includes("interface Bar")) throw new Error("interface not stripped: " + js);
if (js.includes(": string")) throw new Error("type annotation not stripped: " + js);
console.log("TRANSPILE_OK");
`
		out, runErr := exec.Command(nodeBin, "-e", script, offlineJS).CombinedOutput()
		require.NoError(t, runErr, "node test failed: %s", string(out))
		assert.Contains(t, string(out), "TRANSPILE_OK")
	}

	// CleanStale must remove both index.html and wayfinder-runtime/.
	require.NoError(t, CleanStale(outDir))
	assert.NoFileExists(t, res.DocsPath)
	assert.NoDirExists(t, filepath.Join(outDir, runtimeDirName))
}

func TestGoWasmRuntimePackagingAndCaching(t *testing.T) {
	outDir := t.TempDir()
	goMod := filepath.Join(outDir, "go.mod")
	require.NoError(t, target.WriteFileWithDirs(goMod, "module example.com/client\ngo 1.22\n"))

	// Exercise the real on-demand build & cache path (cached across subsequent runs).
	res, err := Generate(Input{
		Target:         contracts.TargetGo,
		OutputPath:     outDir,
		GeneratedFiles: []string{goMod},
	})
	require.NoError(t, err)
	require.Len(t, res.RuntimeFiles, 2)

	wasmExecPath := filepath.Join(outDir, runtimeDirName, "wasm_exec.js")
	yaegiJSPath := filepath.Join(outDir, runtimeDirName, "yaegi.wasm.js")
	assert.FileExists(t, wasmExecPath)
	assert.FileExists(t, yaegiJSPath)

	yaegiJS, err := os.ReadFile(yaegiJSPath)
	require.NoError(t, err)
	assert.True(t, strings.Contains(string(yaegiJS), "__WAYFINDER_YAEGI_WASM_GZ_B64__"))

	// CleanStale removes index.html and wayfinder-runtime/.
	require.NoError(t, CleanStale(outDir))
	assert.NoFileExists(t, res.DocsPath)
	assert.NoDirExists(t, filepath.Join(outDir, runtimeDirName))
}

func TestNonRunnableTargetsOmitRuntimeDir(t *testing.T) {
	for _, tgt := range []string{
		contracts.TargetDart,
		contracts.TargetKotlin,
		contracts.TargetKtor,
		contracts.TargetSwift,
		contracts.TargetAlamofire,
		contracts.TargetJava,
		contracts.TargetSpring,
	} {
		outDir := t.TempDir()
		f := filepath.Join(outDir, "README.txt")
		require.NoError(t, target.WriteFileWithDirs(f, "hello\n"))

		res, err := Generate(Input{
			Target:         tgt,
			OutputPath:     outDir,
			GeneratedFiles: []string{f},
		})
		require.NoError(t, err)
		assert.Empty(t, res.RuntimeFiles, "target %s should not emit runtime files", tgt)
		assert.NoDirExists(t, filepath.Join(outDir, runtimeDirName))
	}
}

func TestPythonOfflineRuntimeEmissionAndLockResolution(t *testing.T) {
	// Test pyodide-lock.json transitive dependency resolution.
	lockJSON := []byte(`{
		"packages": {
			"pydantic": {"file_name": "pydantic-2.9.2-py3-none-any.whl", "depends": ["pydantic-core", "annotated-types", "typing-extensions"]},
			"pydantic_core": {"file_name": "pydantic_core-2.23.4-cp312-cp312-emscripten_3_1_58_wasm32.whl", "depends": ["typing-extensions"]},
			"annotated-types": {"file_name": "annotated_types-0.7.0-py3-none-any.whl", "depends": []},
			"typing-extensions": {"file_name": "typing_extensions-4.12.2-py3-none-any.whl", "depends": []}
		}
	}`)
	wheels, err := resolvePyodidePackageWheels(lockJSON, []string{"pydantic"})
	require.NoError(t, err)
	assert.Equal(t, []string{
		"annotated_types-0.7.0-py3-none-any.whl",
		"pydantic-2.9.2-py3-none-any.whl",
		"pydantic_core-2.23.4-cp312-cp312-emscripten_3_1_58_wasm32.whl",
		"typing_extensions-4.12.2-py3-none-any.whl",
	}, wheels)

	// Stub network fetcher to test offline sidecar emission, template wiring, and CleanStale.
	origFetcher := fetchPyodideArtifactsFn
	t.Cleanup(func() { fetchPyodideArtifactsFn = origFetcher })
	fetchPyodideArtifactsFn = func() ([]byte, error) {
		return []byte("stub-gz-bundle"), nil
	}

	for _, tgt := range []string{contracts.TargetPython, contracts.TargetAiohttp} {
		outDir := t.TempDir()
		pyproject := filepath.Join(outDir, "pyproject.toml")
		require.NoError(t, target.WriteFileWithDirs(pyproject, "[project]\nname = \"wayfinder-client\"\n"))

		res, genErr := Generate(Input{
			Target:         tgt,
			OutputPath:     outDir,
			GeneratedFiles: []string{pyproject},
		})
		require.NoError(t, genErr)
		require.Len(t, res.RuntimeFiles, 2)

		bridgePath := filepath.Join(outDir, runtimeDirName, "python-bridge.js")
		runtimePath := filepath.Join(outDir, runtimeDirName, "pyodide-runtime.js")
		assert.FileExists(t, bridgePath)
		assert.FileExists(t, runtimePath)

		htmlBytes, readErr := os.ReadFile(res.DocsPath)
		require.NoError(t, readErr)
		html := string(htmlBytes)
		assert.Contains(t, html, `"runnable":true`)
		assert.Contains(t, html, "runPythonPlayground")
		assert.Contains(t, html, "./wayfinder-runtime/pyodide-runtime.js")
		assert.Contains(t, html, "./wayfinder-runtime/python-bridge.js")

		// Verify python-bridge.js is valid JavaScript syntax via node if available.
		if nodeBin, lookErr := exec.LookPath("node"); lookErr == nil {
			out, checkErr := exec.Command(nodeBin, "--check", bridgePath).CombinedOutput()
			require.NoError(t, checkErr, "node --check failed on python-bridge.js: %s", string(out))
		}

		require.NoError(t, CleanStale(outDir))
		assert.NoFileExists(t, res.DocsPath)
		assert.NoDirExists(t, filepath.Join(outDir, runtimeDirName))
	}
}
