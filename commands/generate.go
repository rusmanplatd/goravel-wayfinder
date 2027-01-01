package commands

import (
	"fmt"
	"sort"
	"strings"

	"github.com/goravel/framework/contracts/console"
	"github.com/goravel/framework/contracts/console/command"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
)

type Generate struct {
	resolve func() (contracts.Wayfinder, error)
}

func NewGenerate(resolve func() (contracts.Wayfinder, error)) *Generate {
	return &Generate{resolve: resolve}
}

// Signature returns the name and signature of the console command.
func (g *Generate) Signature() string {
	return "wayfinder:generate"
}

// Description returns the console command description.
func (g *Generate) Description() string {
	return "Generate type-safe client definitions (TypeScript, Dart/Dio, Kotlin/Retrofit, Kotlin/Ktor, Go/net/http, Swift/URLSession, Swift/Alamofire, Java/Apache HttpClient, Spring/RestClient) for Goravel routes and controller actions"
}

// Extend defines command category and flags.
func (g *Generate) Extend() command.Extend {
	return command.Extend{
		Category: "wayfinder",
		Flags: []command.Flag{
			&command.StringFlag{
				Name:  "path",
				Usage: "The base directory for generated files",
			},
			&command.StringFlag{
				Name:  "target",
				Usage: "Comma-separated generation targets to run (e.g. ts, dart, kotlin, ktor, go, swift, alamofire, java, spring, python, aiohttp)",
			},
			&command.BoolFlag{
				Name:  "skip-actions",
				Usage: "Skip generating controller action files",
			},
			&command.BoolFlag{
				Name:  "skip-routes",
				Usage: "Skip generating named route files",
			},
			&command.BoolFlag{
				Name:  "skip-types",
				Usage: "Skip generating TypeScript types for models, requests, and responses",
			},
			&command.BoolFlag{
				Name:  "skip-schemas",
				Usage: "Skip generating Zod validation schemas for models and FormRequests",
			},
			&command.BoolFlag{
				Name:  "with-form",
				Usage: "Generate HTML form helper variants (.form)",
			},
			&command.BoolFlag{
				Name:  "with-http",
				Usage: "Generate fetch-based HTTP client helpers (.fetch)",
			},
			&command.BoolFlag{
				Name:  "with-docs",
				Usage: "Generate an interactive HTML file explorer at <target-path>/index.html for each enabled target",
			},
		},
	}
}

// Handle executes the console command.
func (g *Generate) Handle(ctx console.Context) error {
	wf, err := g.resolve()
	if err != nil {
		ctx.Error(fmt.Sprintf("Failed to resolve wayfinder: %v", err))
		return err
	}

	var opts contracts.GenerateOptions
	if p := ctx.Option("path"); p != "" {
		opts.Path = p
	}
	if t := ctx.Option("target"); t != "" {
		for _, part := range strings.Split(t, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				opts.Targets = append(opts.Targets, part)
			}
		}
	}
	if ctx.OptionBool("skip-actions") {
		v := true
		opts.SkipActions = &v
	}
	if ctx.OptionBool("skip-routes") {
		v := true
		opts.SkipRoutes = &v
	}
	if ctx.OptionBool("skip-types") {
		v := true
		opts.SkipTypes = &v
	}
	if ctx.OptionBool("skip-schemas") {
		v := true
		opts.SkipSchemas = &v
	}
	if ctx.OptionBool("with-form") {
		v := true
		opts.WithForm = &v
	}
	if ctx.OptionBool("with-http") {
		v := true
		opts.WithHttp = &v
	}
	if ctx.OptionBool("with-docs") {
		v := true
		opts.WithDocs = &v
	}

	result, err := wf.Generate(opts)
	if err != nil {
		ctx.Error(fmt.Sprintf("Wayfinder generation failed: %v", err))
		return err
	}

	if len(result.Targets) > 1 {
		targetNames := make([]string, 0, len(result.Targets))
		for name := range result.Targets {
			targetNames = append(targetNames, name)
		}
		sort.Strings(targetNames)

		parts := make([]string, 0, len(targetNames))
		for _, name := range targetNames {
			tr := result.Targets[name]
			if tr == nil {
				continue
			}
			part := fmt.Sprintf(
				"[%s] %d actions, %d named routes, %d types, %d schemas in %s (%d files)",
				name,
				tr.ActionsCount,
				tr.RoutesCount,
				tr.TypesCount,
				tr.SchemasCount,
				tr.OutputPath,
				len(tr.GeneratedFiles),
			)
			if tr.DocsPath != "" {
				part += fmt.Sprintf(" — explorer: %s", tr.DocsPath)
			}
			parts = append(parts, part)
		}
		ctx.Success("Wayfinder generated: " + strings.Join(parts, "; "))
		return nil
	}

	msg := fmt.Sprintf(
		"Wayfinder generated %d actions, %d named routes, %d types, and %d schemas in %s (%d files)",
		result.ActionsCount,
		result.RoutesCount,
		result.TypesCount,
		result.SchemasCount,
		result.OutputPath,
		len(result.GeneratedFiles),
	)
	if result.DocsPath != "" {
		msg += fmt.Sprintf(" — explorer: %s", result.DocsPath)
	}
	ctx.Success(msg)

	return nil
}
