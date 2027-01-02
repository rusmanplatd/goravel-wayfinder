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

// MavenPublisher publishes Kotlin and Java targets via Gradle maven-publish.
type MavenPublisher struct{}

func (p *MavenPublisher) Name() string { return "maven" }

func (p *MavenPublisher) Supports(target string) bool {
	switch target {
	case contracts.TargetKotlin, contracts.TargetKtor, contracts.TargetJava, contracts.TargetSpring:
		return true
	default:
		return false
	}
}

func (p *MavenPublisher) resolveGradleBin(outputPath string, runner Runner) (string, error) {
	wrapper := filepath.Join(outputPath, "gradlew")
	if info, err := os.Stat(wrapper); err == nil && !info.IsDir() {
		return "./gradlew", nil
	}
	if _, err := runner.LookPath("gradle"); err != nil {
		return "", fmt.Errorf("wayfinder: neither ./gradlew nor gradle found on PATH")
	}
	return "gradle", nil
}

func (p *MavenPublisher) Validate(in TargetPublishInput, runner Runner) error {
	if err := EnsureManifestExists(in.OutputPath, "build.gradle.kts"); err != nil {
		return err
	}
	if _, err := p.resolveGradleBin(in.OutputPath, runner); err != nil {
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

func (p *MavenPublisher) Publish(ctx context.Context, in TargetPublishInput, runner Runner) (*contracts.PublishTargetResult, error) {
	if err := p.Validate(in, runner); err != nil {
		return nil, err
	}
	if in.StampVersion && in.Version != "" {
		if err := StampManifestVersion(in.Target, in.OutputPath, in.Version); err != nil {
			return nil, err
		}
	}

	gradleBin, err := p.resolveGradleBin(in.OutputPath, runner)
	if err != nil {
		return nil, err
	}

	artifactID, pkgVersion := readGradleMeta(filepath.Join(in.OutputPath, "build.gradle.kts"))
	if artifactID == "" {
		artifactID = in.PackageName
	}
	if pkgVersion == "" {
		pkgVersion = in.Version
	}

	var env []string
	if strings.TrimSpace(in.Publish.Registry) != "" {
		env = append(env, "WAYFINDER_MAVEN_REGISTRY="+strings.TrimSpace(in.Publish.Registry))
	}

	resolveCred := func(envName string) (string, error) {
		if in.DryRun {
			if name := strings.TrimSpace(envName); name != "" {
				return strings.TrimSpace(os.Getenv(name)), nil
			}
			return "", nil
		}
		return ResolveEnvVar(envName)
	}
	username, err := resolveCred(in.Publish.UsernameEnv)
	if err != nil {
		return nil, err
	}
	passEnv := strings.TrimSpace(in.Publish.PasswordEnv)
	if passEnv == "" {
		passEnv = strings.TrimSpace(in.Publish.TokenEnv)
	}
	password, err := resolveCred(passEnv)
	if err != nil {
		return nil, err
	}
	if username != "" {
		env = append(env, "WAYFINDER_MAVEN_USERNAME="+username)
	}
	if password != "" {
		env = append(env, "WAYFINDER_MAVEN_PASSWORD="+password)
	}

	var args []string
	if in.DryRun {
		if !in.SkipBuild {
			args = append(args, "assemble")
		}
		args = append(args, "publishToMavenLocal")
	} else {
		args = append(args, "publish")
	}
	args = append(args, in.Publish.ExtraArgs...)

	out, err := runner.Run(ctx, CmdSpec{
		Dir:  in.OutputPath,
		Name: gradleBin,
		Args: args,
		Env:  env,
	})
	if err != nil {
		return nil, fmt.Errorf("wayfinder: gradle publish failed: %w", err)
	}

	artifacts := append([]string{"build/libs"}, CollectDocsAssets(in.OutputPath)...)
	return &contracts.PublishTargetResult{
		Target:      in.Target,
		PackageName: artifactID,
		Version:     pkgVersion,
		Registry:    strings.TrimSpace(in.Publish.Registry),
		OutputPath:  in.OutputPath,
		DryRun:      in.DryRun,
		Artifacts:   artifacts,
		Logs:        out.Combined(),
	}, nil
}

var (
	reGradleArtifact = regexp.MustCompile(`artifactId\s*=\s*"([^"]+)"`)
	reGradleVerVal   = regexp.MustCompile(`(?m)^version\s*=\s*"([^"]+)"`)
)

func readGradleMeta(path string) (artifactID, version string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", ""
	}
	s := string(raw)
	if m := reGradleArtifact.FindStringSubmatch(s); len(m) == 2 {
		artifactID = m[1]
	}
	if m := reGradleVerVal.FindStringSubmatch(s); len(m) == 2 {
		version = m[1]
	}
	return artifactID, version
}
