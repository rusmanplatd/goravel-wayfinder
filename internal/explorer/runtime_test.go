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
