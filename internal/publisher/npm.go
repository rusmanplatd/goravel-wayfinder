package publisher

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
)

// NPMPublisher builds TypeScript output into dist/ and publishes via npm.
type NPMPublisher struct{}

func (p *NPMPublisher) Name() string { return "npm" }

func (p *NPMPublisher) Supports(target string) bool {
	return target == contracts.TargetTypeScript
}

func (p *NPMPublisher) Validate(in TargetPublishInput, runner Runner) error {
	if err := EnsureManifestExists(in.OutputPath, "package.json"); err != nil {
		return err
	}
	if _, err := runner.LookPath("npm"); err != nil {
		return fmt.Errorf("wayfinder: npm CLI not found on PATH: %w", err)
	}
	if !in.SkipBuild {
		if _, err := runner.LookPath("tsc"); err != nil {
			if _, npxErr := runner.LookPath("npx"); npxErr != nil {
				return fmt.Errorf("wayfinder: neither tsc nor npx found on PATH (required to build TypeScript package)")
			}
		}
	}
	if _, err := ResolveEnvVar(in.Publish.TokenEnv); err != nil {
		return err
	}
	return nil
}

func (p *NPMPublisher) Publish(ctx context.Context, in TargetPublishInput, runner Runner) (*contracts.PublishTargetResult, error) {
	if err := p.Validate(in, runner); err != nil {
		return nil, err
	}
	if in.StampVersion && in.Version != "" {
		if err := StampManifestVersion(in.Target, in.OutputPath, in.Version); err != nil {
			return nil, err
		}
	}

	pkgName, pkgVersion, manifestRegistry := readNPMPackageMeta(filepath.Join(in.OutputPath, "package.json"))
	if pkgName == "" {
		pkgName = in.PackageName
	}
	if pkgVersion == "" {
		pkgVersion = in.Version
	}
	registry := strings.TrimSpace(in.Publish.Registry)
	if registry == "" {
		registry = manifestRegistry
	}
	if registry == "" {
		registry = "https://registry.npmjs.org"
	}

	var logs []string

	// 1. Build TypeScript into dist/ unless --skip-build is set.
	if !in.SkipBuild {
		_ = os.RemoveAll(filepath.Join(in.OutputPath, "dist"))
		buildCmd := CmdSpec{Dir: in.OutputPath, Name: "tsc", Args: []string{"-p", "tsconfig.json"}}
		if _, err := runner.LookPath("tsc"); err != nil {
			buildCmd = CmdSpec{Dir: in.OutputPath, Name: "npx", Args: []string{"--no-install", "tsc", "-p", "tsconfig.json"}}
		}
		out, err := runner.Run(ctx, buildCmd)
		if c := out.Combined(); c != "" {
			logs = append(logs, c)
		}
		if err != nil {
			return nil, fmt.Errorf("wayfinder: TypeScript build failed: %w", err)
		}
	}

	// 2. Prepare isolated temporary .npmrc when token_env is configured.
	args := []string{"publish"}
	if in.Publish.Registry != "" {
		args = append(args, "--registry", in.Publish.Registry)
	}
	if in.Publish.Tag != "" {
		args = append(args, "--tag", in.Publish.Tag)
	}
	if in.Publish.Access != "" {
		args = append(args, "--access", in.Publish.Access)
	}
	if in.DryRun {
		args = append(args, "--dry-run")
	}

	token, err := ResolveEnvVar(in.Publish.TokenEnv)
	if err != nil {
		return nil, err
	}
	if token != "" {
		tmpRC, rcErr := writeTempNPMRC(registry, token)
		if rcErr != nil {
			return nil, rcErr
		}
		defer os.Remove(tmpRC)
		args = append(args, "--userconfig", tmpRC)
	}
	args = append(args, in.Publish.ExtraArgs...)

	out, err := runner.Run(ctx, CmdSpec{
		Dir:  in.OutputPath,
		Name: "npm",
		Args: args,
	})
	if c := out.Combined(); c != "" {
		logs = append(logs, c)
	}
	if err != nil {
		return nil, fmt.Errorf("wayfinder: npm publish failed: %w", err)
	}

	artifacts := append([]string{"dist"}, CollectDocsAssets(in.OutputPath)...)

	return &contracts.PublishTargetResult{
		Target:      in.Target,
		PackageName: pkgName,
		Version:     pkgVersion,
		Registry:    registry,
		OutputPath:  in.OutputPath,
		DryRun:      in.DryRun,
		Artifacts:   artifacts,
		Logs:        strings.Join(logs, "\n"),
	}, nil
}

func readNPMPackageMeta(path string) (name, version, registry string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", "", ""
	}
	var doc struct {
		Name          string `json:"name"`
		Version       string `json:"version"`
		PublishConfig struct {
			Registry string `json:"registry"`
		} `json:"publishConfig"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return "", "", ""
	}
	return doc.Name, doc.Version, doc.PublishConfig.Registry
}

func writeTempNPMRC(registryURL, token string) (string, error) {
	parsed, err := url.Parse(registryURL)
	if err != nil || parsed.Host == "" {
		return "", fmt.Errorf("wayfinder: invalid npm registry URL %q", registryURL)
	}
	authPath := "//" + parsed.Host + strings.TrimRight(parsed.Path, "/") + "/:_authToken=" + token + "\n"
	content := "registry=" + registryURL + "\n" + authPath

	f, err := os.CreateTemp("", "wayfinder-npmrc-*")
	if err != nil {
		return "", err
	}
	name := f.Name()
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return "", err
	}
	if _, err := f.WriteString(content); err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return "", err
	}
	return name, nil
}
