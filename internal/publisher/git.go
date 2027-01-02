package publisher

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
)

// GitPublisher publishes Go modules and SwiftPM packages via Git repository sync + semver tag,
// and additionally supports Swift Package Registry (SE-0292) when publish.registry is set without publish.repository.
type GitPublisher struct{}

func (p *GitPublisher) Name() string { return "git" }

func (p *GitPublisher) Supports(target string) bool {
	return target == contracts.TargetGo || target == contracts.TargetSwift || target == contracts.TargetAlamofire
}

func (p *GitPublisher) isSwiftRegistryMode(in TargetPublishInput) bool {
	return (in.Target == contracts.TargetSwift || in.Target == contracts.TargetAlamofire) &&
		strings.TrimSpace(in.Publish.Registry) != "" &&
		strings.TrimSpace(in.Publish.Repository) == ""
}

func (p *GitPublisher) manifestName(target string) string {
	if target == contracts.TargetGo {
		return "go.mod"
	}
	return "Package.swift"
}

func (p *GitPublisher) Validate(in TargetPublishInput, runner Runner) error {
	if err := EnsureManifestExists(in.OutputPath, p.manifestName(in.Target)); err != nil {
		return err
	}
	if !in.DryRun {
		if _, err := ResolveEnvVar(in.Publish.TokenEnv); err != nil {
			return err
		}
	}
	if p.isSwiftRegistryMode(in) {
		if _, err := runner.LookPath("swift"); err != nil {
			return fmt.Errorf("wayfinder: swift CLI not found on PATH: %w", err)
		}
		if strings.TrimSpace(in.Version) == "" {
			return fmt.Errorf("wayfinder: version is required for Swift Package Registry publish")
		}
		return nil
	}
	if strings.TrimSpace(in.Publish.Repository) == "" {
		return fmt.Errorf("wayfinder: publish.repository is required for %s git publishing", in.Target)
	}
	if _, err := runner.LookPath("git"); err != nil {
		return fmt.Errorf("wayfinder: git CLI not found on PATH: %w", err)
	}
	return nil
}

func (p *GitPublisher) Publish(ctx context.Context, in TargetPublishInput, runner Runner) (*contracts.PublishTargetResult, error) {
	if err := p.Validate(in, runner); err != nil {
		return nil, err
	}
	if p.isSwiftRegistryMode(in) {
		return p.publishSwiftRegistry(ctx, in, runner)
	}

	version := strings.TrimSpace(in.Version)
	if version == "" {
		version = "0.1.0"
	}
	tagPrefix := in.Publish.TagPrefix
	if tagPrefix == "" && in.Target == contracts.TargetGo && !strings.HasPrefix(version, "v") {
		tagPrefix = "v"
	}
	tagName := tagPrefix + version
	if strings.HasPrefix(version, tagPrefix) && tagPrefix != "" {
		tagName = version
	}
	branch := strings.TrimSpace(in.Publish.Branch)
	if branch == "" {
		branch = "main"
	}

	artifacts := append([]string{p.manifestName(in.Target)}, CollectDocsAssets(in.OutputPath)...)
	if in.DryRun {
		return &contracts.PublishTargetResult{
			Target:      in.Target,
			PackageName: in.PackageName,
			Version:     tagName,
			Registry:    in.Publish.Repository,
			OutputPath:  in.OutputPath,
			DryRun:      true,
			Artifacts:   artifacts,
			Logs:        fmt.Sprintf("dry-run: would sync %s to %s (branch %s) and push tag %s", in.OutputPath, in.Publish.Repository, branch, tagName),
		}, nil
	}

	tmpDir, err := os.MkdirTemp("", "wayfinder-git-publish-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	var gitEnv []string
	token, err := ResolveEnvVar(in.Publish.TokenEnv)
	if err != nil {
		return nil, err
	}
	if token != "" {
		askpass, apErr := writeTempGitAskPass(token)
		if apErr != nil {
			return nil, apErr
		}
		defer os.Remove(askpass)
		gitEnv = append(gitEnv, "GIT_ASKPASS="+askpass, "GIT_TERMINAL_PROMPT=0")
	}

	var logs []string
	runGit := func(dir string, args ...string) (CmdOutput, error) {
		out, runErr := runner.Run(ctx, CmdSpec{
			Dir:  dir,
			Name: "git",
			Args: args,
			Env:  gitEnv,
		})
		if c := out.Combined(); c != "" {
			logs = append(logs, c)
		}
		return out, runErr
	}

	repoDir := filepath.Join(tmpDir, "repo")
	if _, cloneErr := runGit(tmpDir, "clone", "--depth", "1", "--branch", branch, in.Publish.Repository, repoDir); cloneErr != nil {
		// Handle empty repository or non-existent branch by initializing cleanly.
		_ = os.RemoveAll(repoDir)
		if err := os.MkdirAll(repoDir, 0o755); err != nil {
			return nil, err
		}
		if _, err := runGit(repoDir, "init", "-b", branch); err != nil {
			return nil, fmt.Errorf("wayfinder: git init failed: %w", err)
		}
		if _, err := runGit(repoDir, "remote", "add", "origin", in.Publish.Repository); err != nil {
			return nil, fmt.Errorf("wayfinder: git remote add failed: %w", err)
		}
	}

	// Clean existing files in repoDir (preserving .git), then copy current generated output.
	entries, err := os.ReadDir(repoDir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.Name() == ".git" {
			continue
		}
		if err := os.RemoveAll(filepath.Join(repoDir, e.Name())); err != nil {
			return nil, err
		}
	}
	if err := copyDir(in.OutputPath, repoDir, map[string]bool{".git": true}); err != nil {
		return nil, fmt.Errorf("wayfinder: failed to copy generated files to git workspace: %w", err)
	}

	if _, err := runGit(repoDir, "add", "-A"); err != nil {
		return nil, fmt.Errorf("wayfinder: git add failed: %w", err)
	}

	statusOut, err := runGit(repoDir, "status", "--porcelain")
	if err != nil {
		return nil, fmt.Errorf("wayfinder: git status failed: %w", err)
	}
	if strings.TrimSpace(statusOut.Stdout) != "" {
		if _, err := runGit(repoDir, "commit", "-m", "Release "+tagName); err != nil {
			return nil, fmt.Errorf("wayfinder: git commit failed: %w", err)
		}
	}

	if _, err := runGit(repoDir, "tag", "-f", "-a", tagName, "-m", "Release "+tagName); err != nil {
		return nil, fmt.Errorf("wayfinder: git tag failed: %w", err)
	}
	if _, err := runGit(repoDir, "push", "origin", branch); err != nil {
		return nil, fmt.Errorf("wayfinder: git push branch failed: %w", err)
	}
	if _, err := runGit(repoDir, "push", "origin", tagName); err != nil {
		return nil, fmt.Errorf("wayfinder: git push tag failed: %w", err)
	}

	return &contracts.PublishTargetResult{
		Target:      in.Target,
		PackageName: in.PackageName,
		Version:     tagName,
		Registry:    in.Publish.Repository,
		OutputPath:  in.OutputPath,
		DryRun:      false,
		Artifacts:   artifacts,
		Logs:        strings.Join(logs, "\n"),
	}, nil
}

func (p *GitPublisher) publishSwiftRegistry(ctx context.Context, in TargetPublishInput, runner Runner) (*contracts.PublishTargetResult, error) {
	scope := strings.TrimSpace(in.Publish.Scope)
	if scope == "" {
		scope = "wayfinder"
	}
	pkgID := strings.TrimSpace(in.PackageName)
	if pkgID == "" {
		pkgID = "WayfinderClient"
	}
	qualifiedID := pkgID
	if !strings.Contains(pkgID, ".") {
		qualifiedID = scope + "." + pkgID
	}

	artifacts := append([]string{"Package.swift"}, CollectDocsAssets(in.OutputPath)...)
	if in.DryRun {
		return &contracts.PublishTargetResult{
			Target:      in.Target,
			PackageName: qualifiedID,
			Version:     in.Version,
			Registry:    in.Publish.Registry,
			OutputPath:  in.OutputPath,
			DryRun:      true,
			Artifacts:   artifacts,
			Logs:        fmt.Sprintf("dry-run: would run swift package-registry publish %s %s --url %s", qualifiedID, in.Version, in.Publish.Registry),
		}, nil
	}

	args := []string{"package-registry", "publish", qualifiedID, in.Version, "--url", in.Publish.Registry}
	args = append(args, in.Publish.ExtraArgs...)

	var env []string
	if token, _ := ResolveEnvVar(in.Publish.TokenEnv); token != "" {
		env = append(env, in.Publish.TokenEnv+"="+token)
	}

	out, err := runner.Run(ctx, CmdSpec{
		Dir:  in.OutputPath,
		Name: "swift",
		Args: args,
		Env:  env,
	})
	if err != nil {
		return nil, fmt.Errorf("wayfinder: swift package-registry publish failed: %w", err)
	}

	return &contracts.PublishTargetResult{
		Target:      in.Target,
		PackageName: qualifiedID,
		Version:     in.Version,
		Registry:    in.Publish.Registry,
		OutputPath:  in.OutputPath,
		DryRun:      false,
		Artifacts:   artifacts,
		Logs:        out.Combined(),
	}, nil
}

func writeTempGitAskPass(token string) (string, error) {
	f, err := os.CreateTemp("", "wayfinder-git-askpass-*.sh")
	if err != nil {
		return "", err
	}
	name := f.Name()
	script := "#!/bin/sh\necho " + shellQuote(token) + "\n"
	if _, err := f.WriteString(script); err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return "", err
	}
	if err := f.Chmod(0o700); err != nil {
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

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}
