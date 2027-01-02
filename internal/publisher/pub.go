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

// PubPublisher publishes Dart packages via `dart pub publish`.
type PubPublisher struct{}

func (p *PubPublisher) Name() string { return "pub" }

func (p *PubPublisher) Supports(target string) bool {
	return target == contracts.TargetDart
}

func (p *PubPublisher) Validate(in TargetPublishInput, runner Runner) error {
	if err := EnsureManifestExists(in.OutputPath, "pubspec.yaml"); err != nil {
		return err
	}
	if _, err := runner.LookPath("dart"); err != nil {
		return fmt.Errorf("wayfinder: dart CLI not found on PATH: %w", err)
	}
	if !in.DryRun {
		if _, err := ResolveEnvVar(in.Publish.TokenEnv); err != nil {
			return err
		}
	}
	return nil
}

func (p *PubPublisher) Publish(ctx context.Context, in TargetPublishInput, runner Runner) (*contracts.PublishTargetResult, error) {
	if err := p.Validate(in, runner); err != nil {
		return nil, err
	}
	if in.StampVersion && in.Version != "" {
		if err := StampManifestVersion(in.Target, in.OutputPath, in.Version); err != nil {
			return nil, err
		}
	}

	pubspecPath := filepath.Join(in.OutputPath, "pubspec.yaml")
	if strings.TrimSpace(in.Publish.Registry) != "" {
		origPubspec, origErr := os.ReadFile(pubspecPath)
		if err := ensureDartPublishTo(pubspecPath, in.Publish.Registry); err != nil {
			return nil, err
		}
		if origErr == nil {
			defer func() {
				_ = os.WriteFile(pubspecPath, origPubspec, 0o644)
			}()
		}
	}

	pkgName, pkgVersion, publishTo := readPubspecMeta(pubspecPath)
	if pkgName == "" {
		pkgName = in.PackageName
	}
	if pkgVersion == "" {
		pkgVersion = in.Version
	}
	registry := strings.TrimSpace(in.Publish.Registry)
	if registry == "" {
		registry = publishTo
	}
	if registry == "" {
		registry = "https://pub.dev"
	}

	var logs []string
	var env []string

	var token string
	if in.DryRun {
		if envName := strings.TrimSpace(in.Publish.TokenEnv); envName != "" {
			token = strings.TrimSpace(os.Getenv(envName))
		}
	} else {
		var err error
		token, err = ResolveEnvVar(in.Publish.TokenEnv)
		if err != nil {
			return nil, err
		}
	}
	if token != "" && registry != "" {
		env = append(env, in.Publish.TokenEnv+"="+token)
		// Register token with dart pub using env var reference when targeting custom server.
		if registry != "https://pub.dev" {
			tokOut, tokErr := runner.Run(ctx, CmdSpec{
				Dir:  in.OutputPath,
				Name: "dart",
				Args: []string{"pub", "token", "add", registry, "--env-var", in.Publish.TokenEnv},
				Env:  env,
			})
			if c := tokOut.Combined(); c != "" {
				logs = append(logs, c)
			}
			if tokErr != nil {
				return nil, fmt.Errorf("wayfinder: dart pub token add failed: %w", tokErr)
			}
		}
	}

	args := []string{"pub", "publish"}
	if in.DryRun {
		args = append(args, "--dry-run")
	} else {
		args = append(args, "--force")
	}
	args = append(args, in.Publish.ExtraArgs...)

	out, err := runner.Run(ctx, CmdSpec{
		Dir:  in.OutputPath,
		Name: "dart",
		Args: args,
		Env:  env,
	})
	if c := out.Combined(); c != "" {
		logs = append(logs, c)
	}
	if err != nil {
		return nil, fmt.Errorf("wayfinder: dart pub publish failed: %w", err)
	}

	artifacts := append([]string{"pubspec.yaml", "lib"}, CollectDocsAssets(in.OutputPath)...)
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

var (
	rePubName      = regexp.MustCompile(`(?m)^name:\s*(\S+)`)
	rePubVersion   = regexp.MustCompile(`(?m)^version:\s*(\S+)`)
	rePubPublishTo = regexp.MustCompile(`(?m)^publish_to:\s*(\S+)`)
)

func readPubspecMeta(path string) (name, version, publishTo string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", "", ""
	}
	s := string(raw)
	if m := rePubName.FindStringSubmatch(s); len(m) == 2 {
		name = m[1]
	}
	if m := rePubVersion.FindStringSubmatch(s); len(m) == 2 {
		version = m[1]
	}
	if m := rePubPublishTo.FindStringSubmatch(s); len(m) == 2 {
		publishTo = m[1]
	}
	return name, version, publishTo
}

func ensureDartPublishTo(path, registry string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	s := string(raw)
	if rePubPublishTo.MatchString(s) {
		s = rePubPublishTo.ReplaceAllString(s, "publish_to: "+registry)
	} else {
		s = rePubVersion.ReplaceAllString(s, "$0\npublish_to: "+registry)
	}
	return os.WriteFile(path, []byte(s), 0o644)
}
