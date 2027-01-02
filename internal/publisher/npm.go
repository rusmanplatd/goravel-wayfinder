package publisher

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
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
	if !in.DryRun {
		if _, err := ResolveEnvVar(in.Publish.TokenEnv); err != nil {
			return err
		}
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

	meta := readNPMPackageMeta(filepath.Join(in.OutputPath, "package.json"))
	pkgName := meta.Name
	if pkgName == "" {
		pkgName = in.PackageName
	}
	pkgVersion := meta.Version
	if pkgVersion == "" {
		pkgVersion = in.Version
	}
	registry := strings.TrimSpace(in.Publish.Registry)
	if registry == "" {
		registry = meta.Registry
	}
	if registry == "" {
		registry = "https://registry.npmjs.org"
	}

	var logs []string

	// 1. Build TypeScript into dist/ unless --skip-build is set.
	if !in.SkipBuild {
		distDir := filepath.Join(in.OutputPath, "dist")
		_ = os.RemoveAll(distDir)

		hasSchemas := dirExists(filepath.Join(in.OutputPath, "schemas"))
		hasLocalNodeModules := dirExists(filepath.Join(in.OutputPath, "node_modules"))
		hadLockfile := fileExists(filepath.Join(in.OutputPath, "package-lock.json"))
		_, tscOnPathErr := runner.LookPath("tsc")

		var installPkgs []string
		if !hasLocalNodeModules {
			if tscOnPathErr != nil {
				tsVer := meta.TypeScriptVersion
				if tsVer == "" {
					tsVer = "^5.7.0"
				}
				installPkgs = append(installPkgs, "typescript@"+tsVer)
			}
			if hasSchemas {
				zodVer := meta.ZodVersion
				if zodVer == "" {
					zodVer = "^4.0.0"
				}
				installPkgs = append(installPkgs, "zod@"+zodVer)
			}
		}

		var cleanupTempDeps func()
		if len(installPkgs) > 0 {
			installArgs := append([]string{"install", "--no-save", "--no-audit", "--no-fund"}, installPkgs...)
			out, err := runner.Run(ctx, CmdSpec{
				Dir:  in.OutputPath,
				Name: "npm",
				Args: installArgs,
			})
			if c := out.Combined(); c != "" {
				logs = append(logs, c)
			}
			if err != nil {
				return nil, fmt.Errorf("wayfinder: installing TypeScript build dependencies failed: %w", err)
			}
			cleanupTempDeps = func() {
				_ = os.RemoveAll(filepath.Join(in.OutputPath, "node_modules"))
				if !hadLockfile {
					_ = os.Remove(filepath.Join(in.OutputPath, "package-lock.json"))
				}
			}
			defer cleanupTempDeps()
		}

		buildCmd := CmdSpec{Dir: in.OutputPath, Name: "tsc", Args: []string{"-p", "tsconfig.json"}}
		if tscOnPathErr != nil {
			buildCmd = CmdSpec{Dir: in.OutputPath, Name: "npx", Args: []string{"--no-install", "tsc", "-p", "tsconfig.json"}}
		}
		out, err := runner.Run(ctx, buildCmd)
		if c := out.Combined(); c != "" {
			logs = append(logs, c)
		}
		if err != nil {
			return nil, fmt.Errorf("wayfinder: TypeScript build failed: %w", err)
		}

		if cleanupTempDeps != nil {
			cleanupTempDeps()
		}

		if err := rewriteRelativeSpecifiers(distDir); err != nil {
			return nil, fmt.Errorf("wayfinder: rewriting relative ESM specifiers failed: %w", err)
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

type npmPackageMeta struct {
	Name              string
	Version           string
	Registry          string
	ZodVersion        string
	TypeScriptVersion string
}

func readNPMPackageMeta(path string) npmPackageMeta {
	raw, err := os.ReadFile(path)
	if err != nil {
		return npmPackageMeta{}
	}
	var doc struct {
		Name          string `json:"name"`
		Version       string `json:"version"`
		PublishConfig struct {
			Registry string `json:"registry"`
		} `json:"publishConfig"`
		Dependencies     map[string]string `json:"dependencies"`
		PeerDependencies map[string]string `json:"peerDependencies"`
		DevDependencies  map[string]string `json:"devDependencies"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return npmPackageMeta{}
	}
	zodVer := strings.TrimSpace(doc.PeerDependencies["zod"])
	if zodVer == "" {
		zodVer = strings.TrimSpace(doc.Dependencies["zod"])
	}
	return npmPackageMeta{
		Name:              doc.Name,
		Version:           doc.Version,
		Registry:          doc.PublishConfig.Registry,
		ZodVersion:        zodVer,
		TypeScriptVersion: strings.TrimSpace(doc.DevDependencies["typescript"]),
	}
}

var (
	reRelativeSpecifier = regexp.MustCompile(`(from\s+['"])(\.\.?/[^'"]+)(['"])`)
	reHasJSExt          = regexp.MustCompile(`\.(?:mjs|cjs|js|json)$`)
)

// rewriteRelativeSpecifiers rewrites extensionless relative import/export specifiers
// in emitted .js and .d.ts files to explicit .js or /index.js for Node.js ESM and bundlers.
func rewriteRelativeSpecifiers(distDir string) error {
	if !dirExists(distDir) {
		return nil
	}
	return filepath.WalkDir(distDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !strings.HasSuffix(path, ".js") && !strings.HasSuffix(path, ".d.ts") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		original := string(raw)
		dir := filepath.Dir(path)
		updated := reRelativeSpecifier.ReplaceAllStringFunc(original, func(match string) string {
			sub := reRelativeSpecifier.FindStringSubmatch(match)
			if len(sub) != 4 {
				return match
			}
			prefix, spec, suffix := sub[1], sub[2], sub[3]
			if reHasJSExt.MatchString(spec) {
				return match
			}
			resolved := filepath.Join(dir, filepath.FromSlash(spec))
			if fileExists(resolved+".js") || fileExists(resolved+".d.ts") {
				return prefix + spec + ".js" + suffix
			}
			if fileExists(filepath.Join(resolved, "index.js")) || fileExists(filepath.Join(resolved, "index.d.ts")) {
				normalized := strings.TrimRight(spec, "/") + "/index.js"
				return prefix + normalized + suffix
			}
			return match
		})
		if updated != original {
			return os.WriteFile(path, []byte(updated), 0o644)
		}
		return nil
	})
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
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
