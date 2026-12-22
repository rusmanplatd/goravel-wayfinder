package commands

import (
	"fmt"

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
	return "Generate TypeScript definitions for Goravel routes and controller actions"
}

// Extend defines command category and flags.
func (g *Generate) Extend() command.Extend {
	return command.Extend{
		Category: "wayfinder",
		Flags: []command.Flag{
			&command.StringFlag{
				Name:  "path",
				Usage: "The base directory for generated TypeScript files",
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
				Usage: "Generate an interactive HTML file explorer for generated definitions (wayfinder/explorer.html)",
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
