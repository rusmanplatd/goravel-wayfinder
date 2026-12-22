package wayfinder

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type discoveredTypeDir struct {
	absDir     string
	relDir     string // output path under types/ and schemas/ (slash-separated)
	importPath string // full Go import path
}

// loadGoModules resolves Go module import paths to local directories on disk
// using `go list -m`, honoring go.mod replace directives, go.work, and GOMODCACHE.
func loadGoModules(rootDir string) map[string]string {
	if rootDir == "" {
		rootDir = "."
	}
	cmd := exec.Command("go", "list", "-m", "-f", "{{.Path}}\t{{.Dir}}", "all")
	cmd.Dir = rootDir
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return nil
	}

	modules := make(map[string]string)
	for _, line := range strings.Split(stdout.String(), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		path, dir, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		path = strings.TrimSpace(path)
		dir = strings.TrimSpace(dir)
		if path != "" && dir != "" {
			modules[path] = dir
		}
	}
	return modules
}

// resolveModuleDir finds the longest matching Go module prefix for an import path or pattern.
func resolveModuleDir(pkgPath string, modules map[string]string) (modPath, modDir, subPath string, ok bool) {
	pkgPath = strings.Trim(filepath.ToSlash(strings.TrimSpace(pkgPath)), "/")
	if pkgPath == "" || len(modules) == 0 {
		return "", "", "", false
	}

	bestLen := -1
	for mp, md := range modules {
		if pkgPath == mp || strings.HasPrefix(pkgPath, mp+"/") {
			if len(mp) > bestLen {
				bestLen = len(mp)
				modPath = mp
				modDir = md
				subPath = strings.TrimPrefix(strings.TrimPrefix(pkgPath, mp), "/")
			}
		}
	}
	if bestLen < 0 {
		return "", "", "", false
	}
	return modPath, modDir, subPath, true
}

func expandModulePattern(pat string, modules map[string]string) []discoveredTypeDir {
	clean := strings.Trim(filepath.ToSlash(strings.TrimSpace(pat)), "/")
	recursive := false
	if clean == "..." {
		return nil
	}
	if strings.HasSuffix(clean, "/...") {
		recursive = true
		clean = strings.TrimSuffix(clean, "/...")
	}

	modPath, modDir, subPath, ok := resolveModuleDir(clean, modules)
	if !ok {
		return nil
	}

	target := modDir
	if subPath != "" {
		target = filepath.Join(modDir, filepath.FromSlash(subPath))
	}

	if recursive {
		var out []discoveredTypeDir
		_ = filepath.WalkDir(target, func(p string, d fs.DirEntry, err error) error {
			if err != nil || !d.IsDir() {
				return nil
			}
			base := d.Name()
			if base == ".git" || base == "vendor" || base == "node_modules" || base == "testdata" {
				return filepath.SkipDir
			}
			if !dirHasNonTestGoFiles(p) {
				return nil
			}
			relFromMod, err := filepath.Rel(modDir, p)
			if err != nil {
				return nil
			}
			importPath := modPath
			if relFromMod != "." {
				importPath = modPath + "/" + filepath.ToSlash(relFromMod)
			}
			out = append(out, discoveredTypeDir{
				absDir:     p,
				relDir:     importPath,
				importPath: importPath,
			})
			return nil
		})
		return out
	}

	matches, err := filepath.Glob(target)
	if err != nil {
		return nil
	}

	var out []discoveredTypeDir
	for _, match := range matches {
		info, err := os.Stat(match)
		if err != nil || !info.IsDir() {
			continue
		}
		relFromMod, err := filepath.Rel(modDir, match)
		if err != nil {
			continue
		}
		importPath := modPath
		if relFromMod != "." {
			importPath = modPath + "/" + filepath.ToSlash(relFromMod)
		}
		out = append(out, discoveredTypeDir{
			absDir:     match,
			relDir:     importPath,
			importPath: importPath,
		})
	}
	return out
}

func dirHasNonTestGoFiles(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
			return true
		}
	}
	return false
}
