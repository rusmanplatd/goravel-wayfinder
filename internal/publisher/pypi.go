package publisher

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
)

const pypiSizeWarnBytes int64 = 100 * 1024 * 1024 // 100 MB default PyPI file limit

// PyPIPublisher builds sdist + wheel and uploads Python packages via uv or build+twine.
type PyPIPublisher struct{}

func (p *PyPIPublisher) Name() string { return "pypi" }

func (p *PyPIPublisher) Supports(target string) bool {
	return target == contracts.TargetPython || target == contracts.TargetAiohttp
}

func (p *PyPIPublisher) resolveTool(in TargetPublishInput, runner Runner) (string, error) {
	tool := strings.ToLower(strings.TrimSpace(in.Publish.Tool))
	if tool == "uv" {
		if _, err := runner.LookPath("uv"); err != nil {
			return "", fmt.Errorf("wayfinder: publish tool \"uv\" not found on PATH")
		}
		return "uv", nil
	}
	if tool == "twine" {
		if err := p.checkTwineTools(in.SkipBuild, runner); err != nil {
			return "", err
		}
		return "twine", nil
	}
	if tool != "" {
		return "", fmt.Errorf("wayfinder: unsupported python publish tool %q (supported: uv, twine)", tool)
	}
	if _, err := runner.LookPath("uv"); err == nil {
		return "uv", nil
	}
	if err := p.checkTwineTools(in.SkipBuild, runner); err == nil {
		return "twine", nil
	}
	return "", fmt.Errorf("wayfinder: neither uv nor python3+twine found on PATH")
}

func (p *PyPIPublisher) checkTwineTools(skipBuild bool, runner Runner) error {
	if !skipBuild {
		if _, err := runner.LookPath("python3"); err != nil {
			if _, pyErr := runner.LookPath("python"); pyErr != nil {
				return fmt.Errorf("wayfinder: python3/python not found on PATH")
			}
		}
	}
	if _, err := runner.LookPath("twine"); err != nil {
		return fmt.Errorf("wayfinder: twine CLI not found on PATH")
	}
	return nil
}

func (p *PyPIPublisher) Validate(in TargetPublishInput, runner Runner) error {
	if err := EnsureManifestExists(in.OutputPath, "pyproject.toml"); err != nil {
		return err
	}
	if _, err := p.resolveTool(in, runner); err != nil {
		return err
	}
	if !in.DryRun {
		if _, err := ResolveEnvVar(in.Publish.TokenEnv); err != nil {
			return err
		}
		if _, err := ResolveEnvVar(in.Publish.UsernameEnv); err != nil {
			return err
		}
		if _, err := ResolveEnvVar(in.Publish.PasswordEnv); err != nil {
			return err
		}
	}
	return nil
}

func (p *PyPIPublisher) Publish(ctx context.Context, in TargetPublishInput, runner Runner) (*contracts.PublishTargetResult, error) {
	if err := p.Validate(in, runner); err != nil {
		return nil, err
	}
	if in.StampVersion && in.Version != "" {
		if err := StampManifestVersion(in.Target, in.OutputPath, in.Version); err != nil {
			return nil, err
		}
	}

	tool, err := p.resolveTool(in, runner)
	if err != nil {
		return nil, err
	}

	pkgName, pkgVersion := readPyprojectMeta(filepath.Join(in.OutputPath, "pyproject.toml"))
	if pkgName == "" {
		pkgName = in.PackageName
	}
	if pkgVersion == "" {
		pkgVersion = in.Version
	}
	registry := strings.TrimSpace(in.Publish.Registry)
	if registry == "" {
		registry = "https://upload.pypi.org/legacy/"
	}

	var logs []string
	var warnings []string

	// Stage README.md, index.html, and wayfinder-runtime/ inside src/<pkg>/_wayfinder_docs/
	// so both wheel and sdist carry explorer assets, then clean up staged copy after build.
	stagedDir, stageErr := stagePythonDocsAssets(in.OutputPath)
	if stageErr != nil {
		return nil, stageErr
	}
	if stagedDir != "" {
		defer os.RemoveAll(stagedDir)
	}

	distDir := filepath.Join(in.OutputPath, "dist")
	if !in.SkipBuild {
		_ = os.RemoveAll(distDir)
		var buildCmd CmdSpec
		if tool == "uv" {
			buildCmd = CmdSpec{Dir: in.OutputPath, Name: "uv", Args: []string{"build"}}
		} else {
			pyBin := "python3"
			if _, err := runner.LookPath("python3"); err != nil {
				pyBin = "python"
			}
			buildCmd = CmdSpec{Dir: in.OutputPath, Name: pyBin, Args: []string{"-m", "build"}}
		}
		out, err := runner.Run(ctx, buildCmd)
		if c := out.Combined(); c != "" {
			logs = append(logs, c)
		}
		if err != nil {
			return nil, fmt.Errorf("wayfinder: python build failed: %w", err)
		}
	}

	// Collect built dist files and check size against PyPI 100 MB default limit.
	distFiles, maxBytes := listDistFiles(distDir)
	if maxBytes > pypiSizeWarnBytes {
		warnings = append(warnings, fmt.Sprintf(
			"built distribution size (%d MB) exceeds PyPI's 100 MB default file limit; consider publishing to a private index or disabling with_docs",
			maxBytes/(1024*1024),
		))
	}

	if in.DryRun {
		if _, err := runner.LookPath("twine"); err == nil && len(distFiles) > 0 {
			checkArgs := append([]string{"check"}, distFiles...)
			out, checkErr := runner.Run(ctx, CmdSpec{Dir: in.OutputPath, Name: "twine", Args: checkArgs})
			if c := out.Combined(); c != "" {
				logs = append(logs, c)
			}
			if checkErr != nil {
				return nil, fmt.Errorf("wayfinder: twine check failed: %w", checkErr)
			}
		}
		artifacts := append(distFiles, CollectDocsAssets(in.OutputPath)...)
		return &contracts.PublishTargetResult{
			Target:      in.Target,
			PackageName: pkgName,
			Version:     pkgVersion,
			Registry:    registry,
			OutputPath:  in.OutputPath,
			DryRun:      true,
			Artifacts:   artifacts,
			Warnings:    warnings,
			Logs:        strings.Join(logs, "\n"),
		}, nil
	}

	token, _ := ResolveEnvVar(in.Publish.TokenEnv)
	username, _ := ResolveEnvVar(in.Publish.UsernameEnv)
	password, _ := ResolveEnvVar(in.Publish.PasswordEnv)

	var pubCmd CmdSpec
	if tool == "uv" {
		args := []string{"publish"}
		if in.Publish.Registry != "" {
			args = append(args, "--publish-url", in.Publish.Registry)
		}
		args = append(args, in.Publish.ExtraArgs...)
		var env []string
		if token != "" {
			env = append(env, "UV_PUBLISH_TOKEN="+token)
		}
		if username != "" {
			env = append(env, "UV_PUBLISH_USERNAME="+username)
		}
		if password != "" {
			env = append(env, "UV_PUBLISH_PASSWORD="+password)
		}
		pubCmd = CmdSpec{Dir: in.OutputPath, Name: "uv", Args: args, Env: env}
	} else {
		args := []string{"upload"}
		if in.Publish.Registry != "" {
			args = append(args, "--repository-url", in.Publish.Registry)
		}
		args = append(args, in.Publish.ExtraArgs...)
		if len(distFiles) > 0 {
			args = append(args, distFiles...)
		} else {
			args = append(args, "dist/*")
		}
		var env []string
		if token != "" {
			env = append(env, "TWINE_USERNAME=__token__", "TWINE_PASSWORD="+token)
		} else {
			if username != "" {
				env = append(env, "TWINE_USERNAME="+username)
			}
			if password != "" {
				env = append(env, "TWINE_PASSWORD="+password)
			}
		}
		pubCmd = CmdSpec{Dir: in.OutputPath, Name: "twine", Args: args, Env: env}
	}

	out, err := runner.Run(ctx, pubCmd)
	if c := out.Combined(); c != "" {
		logs = append(logs, c)
	}
	if err != nil {
		return nil, fmt.Errorf("wayfinder: python publish failed: %w", err)
	}

	artifacts := append(distFiles, CollectDocsAssets(in.OutputPath)...)
	return &contracts.PublishTargetResult{
		Target:      in.Target,
		PackageName: pkgName,
		Version:     pkgVersion,
		Registry:    registry,
		OutputPath:  in.OutputPath,
		DryRun:      false,
		Artifacts:   artifacts,
		Warnings:    warnings,
		Logs:        strings.Join(logs, "\n"),
	}, nil
}

func stagePythonDocsAssets(outputPath string) (string, error) {
	assets := CollectDocsAssets(outputPath)
	if len(assets) == 0 {
		return "", nil
	}
	srcDir := filepath.Join(outputPath, "src")
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return "", nil
	}
	var pkgDir string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			pkgDir = filepath.Join(srcDir, e.Name())
			break
		}
	}
	if pkgDir == "" {
		return "", nil
	}
	docsDir := filepath.Join(pkgDir, "_wayfinder_docs")
	for _, rel := range assets {
		if err := copyFile(filepath.Join(outputPath, filepath.FromSlash(rel)), filepath.Join(docsDir, filepath.FromSlash(rel))); err != nil {
			return docsDir, err
		}
	}
	return docsDir, nil
}

func listDistFiles(distDir string) ([]string, int64) {
	entries, err := os.ReadDir(distDir)
	if err != nil {
		return nil, 0
	}
	var files []string
	var maxBytes int64
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		files = append(files, filepath.ToSlash(filepath.Join("dist", e.Name())))
		if info, err := e.Info(); err == nil && info.Size() > maxBytes {
			maxBytes = info.Size()
		}
	}
	return files, maxBytes
}

var (
	rePyName    = regexp.MustCompile(`(?m)^name\s*=\s*"([^"]+)"`)
	rePyVersion = regexp.MustCompile(`(?m)^version\s*=\s*"([^"]+)"`)
)

func readPyprojectMeta(path string) (name, version string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", ""
	}
	s := string(raw)
	if m := rePyName.FindStringSubmatch(s); len(m) == 2 {
		name = m[1]
	}
	if m := rePyVersion.FindStringSubmatch(s); len(m) == 2 {
		version = m[1]
	}
	return name, version
}
