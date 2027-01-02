package commands

import (
	"fmt"
	"sort"
	"strings"

	"github.com/goravel/framework/contracts/console"
	"github.com/goravel/framework/contracts/console/command"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
)

type Publish struct {
	resolve func() (contracts.Wayfinder, error)
}

func NewPublish(resolve func() (contracts.Wayfinder, error)) *Publish {
	return &Publish{resolve: resolve}
}

// Signature returns the name and signature of the console command.
func (p *Publish) Signature() string {
	return "wayfinder:publish"
}

// Description returns the console command description.
func (p *Publish) Description() string {
	return "Build and publish generated Wayfinder client packages to public or private registries (npm, PyPI, Pub, Maven, Git/SwiftPM)"
}

// Extend defines command category and flags.
func (p *Publish) Extend() command.Extend {
	return command.Extend{
		Category: "wayfinder",
		Flags: []command.Flag{
			&command.StringFlag{
				Name:  "target",
				Usage: "Comma-separated targets to publish (e.g. ts, dart, kotlin, ktor, go, swift, alamofire, java, spring, python, aiohttp)",
			},
			&command.StringFlag{
				Name:  "version",
				Usage: "Override package version (stamps manifest or regenerates with this version)",
			},
			&command.StringFlag{
				Name:  "registry",
				Usage: "Override target registry URL (e.g. https://npm.pkg.github.com, https://pypi.internal.acme.dev/simple/)",
			},
			&command.StringFlag{
				Name:  "registries",
				Usage: "Comma-separated named registries from publish.registries (e.g. npm,github)",
			},
			&command.StringFlag{
				Name:  "tag",
				Usage: "Distribution tag for registries that support dist-tags (e.g. latest, next, beta)",
			},
			&command.StringFlag{
				Name:  "access",
				Usage: "Package access level for scoped npm packages (public or restricted)",
			},
			&command.BoolFlag{
				Name:  "dry-run",
				Usage: "Validate and build packages without uploading or pushing to remote registries",
			},
			&command.BoolFlag{
				Name:  "generate",
				Usage: "Run wayfinder:generate for the selected targets before publishing",
			},
			&command.BoolFlag{
				Name:  "skip-build",
				Usage: "Skip ecosystem build steps (e.g. tsc, python build, gradle assemble) before publishing",
			},
		},
	}
}

// Handle executes the console command.
func (p *Publish) Handle(ctx console.Context) error {
	wf, err := p.resolve()
	if err != nil {
		ctx.Error(fmt.Sprintf("Failed to resolve wayfinder: %v", err))
		return err
	}

	var opts contracts.PublishOptions
	if t := ctx.Option("target"); t != "" {
		for _, part := range strings.Split(t, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				opts.Targets = append(opts.Targets, part)
			}
		}
	}
	if v := strings.TrimSpace(ctx.Option("version")); v != "" {
		opts.Version = v
	}
	if r := strings.TrimSpace(ctx.Option("registry")); r != "" {
		opts.Registry = r
	}
	if regs := ctx.Option("registries"); regs != "" {
		for _, part := range strings.Split(regs, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				opts.Registries = append(opts.Registries, part)
			}
		}
	}
	if tag := strings.TrimSpace(ctx.Option("tag")); tag != "" {
		opts.Tag = tag
	}
	if access := strings.TrimSpace(ctx.Option("access")); access != "" {
		opts.Access = access
	}
	opts.DryRun = ctx.OptionBool("dry-run")
	opts.GenerateFirst = ctx.OptionBool("generate")
	opts.SkipBuild = ctx.OptionBool("skip-build")

	result, err := wf.Publish(opts)
	if err != nil {
		if summary := formatPublishSummary(result); summary != "" {
			ctx.Error(fmt.Sprintf("Wayfinder publish failed: %v (%s)", err, summary))
		} else {
			ctx.Error(fmt.Sprintf("Wayfinder publish failed: %v", err))
		}
		return err
	}

	prefix := "Wayfinder published: "
	if result.DryRun {
		prefix = "Wayfinder publish (dry-run): "
	}
	ctx.Success(prefix + formatPublishSummary(result))
	return nil
}

func formatPublishSummary(result *contracts.PublishResult) string {
	if result == nil || len(result.Targets) == 0 {
		return ""
	}
	names := make([]string, 0, len(result.Targets))
	for name := range result.Targets {
		names = append(names, name)
	}
	sort.Strings(names)

	parts := make([]string, 0, len(names))
	for _, name := range names {
		tr := result.Targets[name]
		if tr == nil {
			continue
		}
		if len(tr.Registries) > 1 || (len(tr.Registries) == 1 && tr.Registries[0].Name != "") {
			for _, rr := range tr.Registries {
				label := name
				if rr.Name != "" {
					label = name + ":" + rr.Name
				}
				if rr.Error != "" {
					parts = append(parts, fmt.Sprintf("[%s] FAILED (%s)", label, rr.Error))
					continue
				}
				part := fmt.Sprintf("[%s] %s@%s -> %s", label, tr.PackageName, tr.Version, rr.Registry)
				if len(rr.Warnings) > 0 {
					part += " (warnings: " + strings.Join(rr.Warnings, "; ") + ")"
				}
				parts = append(parts, part)
			}
			continue
		}

		part := fmt.Sprintf("[%s] %s@%s -> %s", name, tr.PackageName, tr.Version, tr.Registry)
		if len(tr.Warnings) > 0 {
			part += " (warnings: " + strings.Join(tr.Warnings, "; ") + ")"
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, "; ")
}
