package publisher

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
)

// CmdSpec describes an external CLI invocation executed by a Publisher.
type CmdSpec struct {
	Dir  string
	Name string
	Args []string
	Env  []string
}

// CmdOutput captures stdout and stderr of a CLI command.
type CmdOutput struct {
	Stdout string
	Stderr string
}

// Combined returns stdout and stderr joined cleanly.
func (o CmdOutput) Combined() string {
	out := strings.TrimSpace(o.Stdout)
	errOut := strings.TrimSpace(o.Stderr)
	if out == "" {
		return errOut
	}
	if errOut == "" {
		return out
	}
	return out + "\n" + errOut
}

// Runner abstracts command execution and PATH lookup for testability.
type Runner interface {
	Run(ctx context.Context, spec CmdSpec) (CmdOutput, error)
	LookPath(file string) (string, error)
}

// OSRunner executes real OS commands.
type OSRunner struct{}

func (OSRunner) LookPath(file string) (string, error) {
	return exec.LookPath(file)
}

func (OSRunner) Run(ctx context.Context, spec CmdSpec) (CmdOutput, error) {
	cmd := exec.CommandContext(ctx, spec.Name, spec.Args...)
	cmd.Dir = spec.Dir
	if len(spec.Env) > 0 {
		cmd.Env = append(os.Environ(), spec.Env...)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	out := CmdOutput{
		Stdout: stdout.String(),
		Stderr: stderr.String(),
	}
	if err != nil {
		return out, fmt.Errorf("command %q failed: %w\n%s", strings.Join(append([]string{spec.Name}, spec.Args...), " "), err, out.Combined())
	}
	return out, nil
}

// TargetPublishInput carries all resolved settings required to publish one target.
type TargetPublishInput struct {
	Target       string
	OutputPath   string
	PackageName  string
	Version      string
	StampVersion bool
	DryRun       bool
	SkipBuild    bool
	Publish      contracts.PublishConfig
}

// Publisher implements validation, building, and publishing for one or more targets.
type Publisher interface {
	Name() string
	Supports(target string) bool
	Validate(in TargetPublishInput, runner Runner) error
	Publish(ctx context.Context, in TargetPublishInput, runner Runner) (*contracts.PublishTargetResult, error)
}

var defaultPublishers = []Publisher{
	&NPMPublisher{},
	&PyPIPublisher{},
	&PubPublisher{},
	&MavenPublisher{},
	&GitPublisher{},
}

// ForTarget returns the Publisher responsible for the given canonical target name.
func ForTarget(targetName string) (Publisher, error) {
	t := strings.ToLower(strings.TrimSpace(targetName))
	for _, p := range defaultPublishers {
		if p.Supports(t) {
			return p, nil
		}
	}
	return nil, fmt.Errorf("wayfinder: no publisher registered for target %q", targetName)
}

// ResolveEnvVar looks up an environment variable by name when non-empty.
// Returns ("", nil) when envName is empty. Returns an actionable error when envName is set but missing.
func ResolveEnvVar(envName string) (string, error) {
	name := strings.TrimSpace(envName)
	if name == "" {
		return "", nil
	}
	val, ok := os.LookupEnv(name)
	if !ok || strings.TrimSpace(val) == "" {
		return "", fmt.Errorf("wayfinder: required environment variable %q is not set", name)
	}
	return val, nil
}

// EnsureManifestExists verifies the target output directory and expected manifest exist.
func EnsureManifestExists(outputPath, manifestRel string) error {
	if strings.TrimSpace(outputPath) == "" {
		return fmt.Errorf("wayfinder: target output path is empty; run wayfinder:generate or pass --generate")
	}
	manifestPath := filepath.Join(outputPath, manifestRel)
	if _, err := os.Stat(manifestPath); err != nil {
		return fmt.Errorf("wayfinder: %s not found in %s; run wayfinder:generate or pass --generate", manifestRel, outputPath)
	}
	return nil
}

// CollectDocsAssets returns relative paths of README.md, index.html, and wayfinder-runtime/* present in outputPath.
func CollectDocsAssets(outputPath string) []string {
	var assets []string
	for _, rel := range []string{"README.md", "index.html"} {
		if info, err := os.Stat(filepath.Join(outputPath, rel)); err == nil && !info.IsDir() {
			assets = append(assets, rel)
		}
	}
	runtimeDir := filepath.Join(outputPath, "wayfinder-runtime")
	if info, err := os.Stat(runtimeDir); err == nil && info.IsDir() {
		_ = filepath.WalkDir(runtimeDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if rel, relErr := filepath.Rel(outputPath, path); relErr == nil {
				assets = append(assets, filepath.ToSlash(rel))
			}
			return nil
		})
	}
	sort.Strings(assets)
	return assets
}

// DirSizeBytes returns the sum of file sizes under root.
func DirSizeBytes(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, statErr := d.Info(); statErr == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

var (
	rePubspecVersion   = regexp.MustCompile(`(?m)^version:\s*.*$`)
	rePyprojectVersion = regexp.MustCompile(`(?m)^version\s*=\s*"[^"]*"`)
	reGradleVersion    = regexp.MustCompile(`(?m)^version\s*=\s*"[^"]*"`)
)

// StampManifestVersion updates the version field in a target's native manifest when --version is passed
// without regenerating the entire target.
func StampManifestVersion(targetName, outputPath, version string) error {
	v := strings.TrimSpace(version)
	if v == "" {
		return nil
	}
	switch strings.ToLower(strings.TrimSpace(targetName)) {
	case contracts.TargetTypeScript:
		p := filepath.Join(outputPath, "package.json")
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			return fmt.Errorf("wayfinder: invalid package.json: %w", err)
		}
		doc["version"] = v
		out, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return err
		}
		return os.WriteFile(p, append(out, '\n'), 0o644)

	case contracts.TargetDart:
		p := filepath.Join(outputPath, "pubspec.yaml")
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		updated := rePubspecVersion.ReplaceAllString(string(raw), "version: "+v)
		return os.WriteFile(p, []byte(updated), 0o644)

	case contracts.TargetPython, contracts.TargetAiohttp:
		p := filepath.Join(outputPath, "pyproject.toml")
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		updated := rePyprojectVersion.ReplaceAllString(string(raw), fmt.Sprintf("version = %q", v))
		return os.WriteFile(p, []byte(updated), 0o644)

	case contracts.TargetKotlin, contracts.TargetKtor, contracts.TargetJava, contracts.TargetSpring:
		p := filepath.Join(outputPath, "build.gradle.kts")
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		updated := reGradleVersion.ReplaceAllString(string(raw), fmt.Sprintf("version = %q", v))
		return os.WriteFile(p, []byte(updated), 0o644)

	default:
		// Go and Swift derive version from Git tags or registry CLI arguments.
		return nil
	}
}

// copyFile copies src to dst creating parent directories as needed.
func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

// copyDir recursively copies srcDir to dstDir, skipping any top-level names in skipNames.
func copyDir(srcDir, dstDir string, skipNames map[string]bool) error {
	return filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(dstDir, 0o755)
		}
		top := strings.Split(filepath.ToSlash(rel), "/")[0]
		if skipNames[top] {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		dst := filepath.Join(dstDir, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		return copyFile(path, dst)
	})
}
