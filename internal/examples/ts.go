package examples

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rusmanplatd/goravel-wayfinder/internal/ir"
)

func buildTypeScriptExamples(in Input, sample SampleContext) []Example {
	// Resolve real relative import paths (from playground/examples/*.ts -> ../../...)
	listImport, listFn := tsActionImport(sample.List, sample.ActionFiles, in.Options.SkipActions)
	detailImport, detailFn := tsActionImport(sample.Detail, sample.ActionFiles, in.Options.SkipActions)
	createImport, createFn := tsActionImport(sample.Create, sample.ActionFiles, in.Options.SkipActions)
	updateImport, updateFn := tsActionImport(sample.Update, sample.ActionFiles, in.Options.SkipActions)
	deleteImport, deleteFn := tsActionImport(sample.Delete, sample.ActionFiles, in.Options.SkipActions)
	namedImport, namedFn := tsNamedRouteImport(sample.Named, sample.RouteFiles, in.Options.SkipRoutes)

	detailArgs := tsSampleCallArgs(sample.Detail)
	updateArgs := tsSampleCallArgs(sample.Update)
	deleteArgs := tsSampleCallArgs(sample.Delete)
	namedArgs := tsSampleCallArgs(sample.Named)

	// 01_quickstart.ts
	quickstart := `// 01 - Quickstart: configure the Wayfinder HTTP client
// In your app, import from '@/wayfinder' (or '../../wayfinder' in playground/examples/).
import { setUrlDefaults } from '../../wayfinder';
import { configureHttpClient } from '../../wayfinder/http';

configureHttpClient({
  baseUrl: 'http://localhost:3000',
  headers: {
    Accept: 'application/json',
    Authorization: 'Bearer <your-token>',
  },
  timeout: 15_000,
});

// Optional: set global default route parameters (e.g. tenant or locale)
setUrlDefaults({ locale: 'en' });

console.log('Wayfinder TypeScript HTTP client configured!');
`

	// 02_routes_and_urls.ts (offline-runnable)
	var routesCode strings.Builder
	routesCode.WriteString("// 02 - Route & URL Helpers (runs offline without a backend server)\n")
	routesImports := newTSImportBuilder()
	listLocal := routesImports.add(listImport, listFn, "listAction")
	detailLocal := routesImports.add(detailImport, detailFn, "detailAction")
	namedLocal := routesImports.add(namedImport, namedFn, "namedRoute")
	routesCode.WriteString(routesImports.render())
	if listLocal == "" && detailLocal == "" && namedLocal == "" {
		routesCode.WriteString("import { queryParams } from '../../wayfinder';\n")
	}
	routesCode.WriteString("\nfunction main(): void {\n")
	if listLocal != "" {
		routesCode.WriteString(fmt.Sprintf("  // Controller action: %s %s\n", sample.List.Method, sample.List.TemplateURL))
		routesCode.WriteString(fmt.Sprintf("  console.log('List route:', %s());\n", listLocal))
		routesCode.WriteString(fmt.Sprintf("  console.log('List URL with query:', %s.url({ query: { page: 2, limit: 20 } }));\n", listLocal))
	} else {
		routesCode.WriteString(fmt.Sprintf("  // Query string helper example (%s %s)\n", sample.List.Method, sample.List.TemplateURL))
		routesCode.WriteString(fmt.Sprintf("  console.log('Sample URL:', '%s' + queryParams({ query: { page: 2, limit: 20 } }));\n", sample.List.SampleURL))
	}
	if detailLocal != "" {
		routesCode.WriteString(fmt.Sprintf("\n  // Detail action with path params: %s %s\n", sample.Detail.Method, sample.Detail.TemplateURL))
		routesCode.WriteString(fmt.Sprintf("  console.log('Detail route:', %s(%s));\n", detailLocal, detailArgs))
		routesCode.WriteString(fmt.Sprintf("  console.log('Detail URL:', %s.url(%s));\n", detailLocal, detailArgs))
	}
	if namedLocal != "" {
		routesCode.WriteString(fmt.Sprintf("\n  // Named route: %s (%s)\n", sample.Named.Name, sample.Named.TemplateURL))
		if namedArgs != "" {
			routesCode.WriteString(fmt.Sprintf("  console.log('Named route:', %s(%s));\n", namedLocal, namedArgs))
		} else {
			routesCode.WriteString(fmt.Sprintf("  console.log('Named route:', %s());\n", namedLocal))
		}
	}
	routesCode.WriteString("}\n\nmain();\n")

	// 03_http_requests.ts
	var httpCode strings.Builder
	httpCode.WriteString("// 03 - Reading & Mutating Data (GET, POST, PUT/PATCH, DELETE)\n")
	httpCode.WriteString("// Set Base URL in the Console toolbar (or configureHttpClient) to your running Goravel server.\n")
	httpImports := newTSImportBuilder()
	httpListLocal := httpImports.add(listImport, listFn, "listAction")
	httpDetailLocal := httpImports.add(detailImport, detailFn, "detailAction")
	httpCreateLocal := httpImports.add(createImport, createFn, "createAction")
	httpUpdateLocal := httpImports.add(updateImport, updateFn, "updateAction")
	httpDeleteLocal := httpImports.add(deleteImport, deleteFn, "deleteAction")
	if httpListLocal == "" {
		httpCode.WriteString("import { queryParams } from '../../wayfinder';\n")
	}
	httpCode.WriteString("import { configureHttpClient, http } from '../../wayfinder/http';\n")
	httpCode.WriteString(httpImports.render())
	httpCode.WriteString("\nconst baseUrl = (globalThis as any).__WAYFINDER_BASE_URL__ || '';\nconfigureHttpClient({ baseUrl });\n\n")
	httpCode.WriteString("async function run(): Promise<void> {\n")
	httpCode.WriteString(fmt.Sprintf("  // 1. GET list: %s %s\n", sample.List.Method, sample.List.TemplateURL))
	if httpListLocal != "" && in.Options.WithHttp {
		httpCode.WriteString(fmt.Sprintf("  const list = await %s.fetch({ query: { page: 1 } });\n", httpListLocal))
	} else if httpListLocal != "" {
		httpCode.WriteString(fmt.Sprintf("  const list = await http.request(%s({ query: { page: 1 } }));\n", httpListLocal))
	} else {
		httpCode.WriteString(fmt.Sprintf("  const list = await http.request({ url: '%s' + queryParams({ query: { page: 1 } }), method: 'get' });\n", sample.List.SampleURL))
	}
	httpCode.WriteString("  console.log('List response:', list);\n\n")

	httpCode.WriteString(fmt.Sprintf("  // 2. GET detail: %s %s\n", sample.Detail.Method, sample.Detail.TemplateURL))
	if httpDetailLocal != "" && in.Options.WithHttp {
		httpCode.WriteString(fmt.Sprintf("  const item = await %s.fetch(%s);\n", httpDetailLocal, detailArgs))
	} else if httpDetailLocal != "" {
		httpCode.WriteString(fmt.Sprintf("  const item = await http.request(%s(%s));\n", httpDetailLocal, detailArgs))
	} else {
		httpCode.WriteString(fmt.Sprintf("  const item = await http.request({ url: '%s', method: 'get' });\n", sample.Detail.SampleURL))
	}
	httpCode.WriteString("  console.log('Detail response:', item);\n\n")

	httpCode.WriteString(fmt.Sprintf("  // 3. %s create: %s\n", sample.Create.Method, sample.Create.TemplateURL))
	if httpCreateLocal != "" && in.Options.WithHttp {
		httpCode.WriteString(fmt.Sprintf("  const created = await %s.fetch({ body: { title: 'Hello Wayfinder' } as any });\n", httpCreateLocal))
	} else if httpCreateLocal != "" {
		httpCode.WriteString(fmt.Sprintf("  const created = await http.request(%s(), { body: { title: 'Hello Wayfinder' } });\n", httpCreateLocal))
	} else {
		httpCode.WriteString(fmt.Sprintf("  const created = await http.request({ url: '%s', method: '%s' }, { body: { title: 'Hello Wayfinder' } });\n", sample.Create.SampleURL, lowerMethod(sample.Create.Method)))
	}
	httpCode.WriteString("  console.log('Created:', created);\n\n")

	httpCode.WriteString(fmt.Sprintf("  // 4. %s update: %s\n", sample.Update.Method, sample.Update.TemplateURL))
	if httpUpdateLocal != "" && in.Options.WithHttp && updateArgs != "" {
		httpCode.WriteString(fmt.Sprintf("  const updated = await %s.fetch(%s, { body: { title: 'Updated Title' } as any });\n", httpUpdateLocal, updateArgs))
	} else if httpUpdateLocal != "" && updateArgs != "" {
		httpCode.WriteString(fmt.Sprintf("  const updated = await http.request(%s(%s), { body: { title: 'Updated Title' } });\n", httpUpdateLocal, updateArgs))
	} else {
		httpCode.WriteString(fmt.Sprintf("  const updated = await http.request({ url: '%s', method: '%s' }, { body: { title: 'Updated Title' } });\n", sample.Update.SampleURL, lowerMethod(sample.Update.Method)))
	}
	httpCode.WriteString("  console.log('Updated:', updated);\n\n")

	httpCode.WriteString(fmt.Sprintf("  // 5. %s delete: %s\n", sample.Delete.Method, sample.Delete.TemplateURL))
	if httpDeleteLocal != "" && in.Options.WithHttp && deleteArgs != "" {
		httpCode.WriteString(fmt.Sprintf("  await %s.fetch(%s);\n", httpDeleteLocal, deleteArgs))
	} else if httpDeleteLocal != "" && deleteArgs != "" {
		httpCode.WriteString(fmt.Sprintf("  await http.request(%s(%s));\n", httpDeleteLocal, deleteArgs))
	} else {
		httpCode.WriteString(fmt.Sprintf("  await http.request({ url: '%s', method: '%s' });\n", sample.Delete.SampleURL, lowerMethod(sample.Delete.Method)))
	}
	httpCode.WriteString("  console.log('Deleted successfully');\n")
	httpCode.WriteString("}\n\nrun().catch(console.error);\n")

	// 04_error_handling.ts
	var errCode strings.Builder
	errCode.WriteString("// 04 - Error Handling: catching HttpError & 422 validation errors\n")
	errCode.WriteString("// Set Base URL in the Console toolbar to your running Goravel server.\n")
	errCode.WriteString("import { configureHttpClient, http, isHttpError } from '../../wayfinder/http';\n")
	if createImport != "" {
		errCode.WriteString(fmt.Sprintf("import { %s } from '%s';\n", createFn, createImport))
	}
	errCode.WriteString("\nconfigureHttpClient({ baseUrl: (globalThis as any).__WAYFINDER_BASE_URL__ || '' });\n\n")
	errCode.WriteString("async function submitWithValidation(): Promise<void> {\n")
	errCode.WriteString("  try {\n")
	if createImport != "" {
		errCode.WriteString(fmt.Sprintf("    await http.request(%s(), { body: {} });\n", createFn))
	} else {
		errCode.WriteString(fmt.Sprintf("    await http.request({ url: '%s', method: '%s' }, { body: {} });\n", sample.Create.SampleURL, lowerMethod(sample.Create.Method)))
	}
	errCode.WriteString(`  } catch (err) {
    if (isHttpError(err)) {
      console.error('HTTP Status:', err.status, err.statusText);
      if (err.isValidationError && err.validationErrors) {
        console.error('Validation errors:', err.validationErrors);
      } else {
        console.error('Error payload:', err.data);
      }
      return;
    }
    throw err;
  }
}

submitWithValidation().catch(console.error);
`)

	// 05_forms_and_schemas.ts
	var extraCode strings.Builder
	extraCode.WriteString("// 05 - HTML Form Helpers (.form), Zod Schemas & Inertia.js\n")
	if updateImport != "" && in.Options.WithForm {
		extraCode.WriteString(fmt.Sprintf("import { %s } from '%s';\n\n", updateFn, updateImport))
		if updateArgs != "" {
			extraCode.WriteString(fmt.Sprintf("// Method-spoofed HTML form definition (%s %s)\n", sample.Update.Method, sample.Update.TemplateURL))
			extraCode.WriteString(fmt.Sprintf("const formDef = %s.form(%s);\n", updateFn, updateArgs))
		} else {
			extraCode.WriteString(fmt.Sprintf("const formDef = %s.form();\n", updateFn))
		}
		extraCode.WriteString("console.log('Form action & method:', formDef);\n")
		extraCode.WriteString("// Use directly in React/JSX: <form action={formDef.action} method={formDef.method}>\n")
	} else {
		extraCode.WriteString(fmt.Sprintf("// Enable --with-form to generate .form() helpers for %s %s\n", sample.Update.Method, sample.Update.TemplateURL))
		extraCode.WriteString("// Example: <form {...update.form(1)}>...</form>\n")
	}
	if len(sample.SchemaFiles) > 0 && !in.Options.SkipSchemas {
		schemaName := sample.SampleRequest
		if schemaName == "" {
			schemaName = sample.SampleModel
		}
		if schemaName == "" {
			schemaName = "MyRequest"
		}
		extraCode.WriteString(fmt.Sprintf("\n// Zod validation schemas are generated under schemas/ (e.g. %sSchema)\n", schemaName))
		extraCode.WriteString(fmt.Sprintf("// import { %sSchema } from '../../%s';\n", schemaName, strings.TrimSuffix(sample.SchemaFiles[0], ".ts")))
		extraCode.WriteString(fmt.Sprintf("// const parsed = %sSchema.safeParse(formInput);\n", schemaName))
	} else {
		extraCode.WriteString("\n// Zod schemas are generated under schemas/ for scanned Go models & FormRequests.\n")
	}
	extraCode.WriteString("\n// Inertia.js integration:\n")
	extraCode.WriteString("// router.visit(show(1));\n")
	extraCode.WriteString("// form.submit(store());\n")

	return []Example{
		makeExample("quickstart", "01_quickstart.ts", "Quickstart & Client Setup", "Configure the base URL, default headers, timeouts, and global URL defaults.", "typescript", quickstart, true),
		makeExample("routes-urls", "02_routes_and_urls.ts", "Route & URL Helpers", "Build type-safe route definitions and URLs from controller actions and named routes (runs offline).", "typescript", routesCode.String(), true),
		makeExample("http-requests", "03_http_requests.ts", "Reading & Mutating Data (GET / POST / PUT / DELETE)", "Perform typed HTTP calls using generated Wayfinder action helpers.", "typescript", httpCode.String(), false),
		makeExample("error-handling", "04_error_handling.ts", "Error Handling & 422 Validation", "Handle typed `HttpError` responses including HTTP status codes and Goravel 422 validation errors.", "typescript", errCode.String(), false),
		makeExample("forms-schemas", "05_forms_and_schemas.ts", "HTML Forms, Zod Schemas & Inertia.js", "Use `.form()` method-spoofed form definitions, generated Zod schemas, and Inertia.js helpers.", "typescript", extraCode.String(), true),
	}
}

type tsImportBuilder struct {
	byMod      map[string][]string // modPath -> []specifier ("fn" or "fn as alias")
	usedLocals map[string]bool
	byKey      map[string]string // modPath+"#"+fn -> localName
}

func newTSImportBuilder() *tsImportBuilder {
	return &tsImportBuilder{
		byMod:      make(map[string][]string),
		usedLocals: make(map[string]bool),
		byKey:      make(map[string]string),
	}
}

func (b *tsImportBuilder) add(modPath, fnName, fallbackAlias string) string {
	if modPath == "" || fnName == "" {
		return ""
	}
	key := modPath + "#" + fnName
	if existing, ok := b.byKey[key]; ok {
		return existing
	}
	local := fnName
	if b.usedLocals[local] {
		local = fallbackAlias
		for i := 2; b.usedLocals[local]; i++ {
			local = fmt.Sprintf("%s%d", fallbackAlias, i)
		}
	}
	b.usedLocals[local] = true
	b.byKey[key] = local
	if local == fnName {
		b.byMod[modPath] = append(b.byMod[modPath], fnName)
	} else {
		b.byMod[modPath] = append(b.byMod[modPath], fmt.Sprintf("%s as %s", fnName, local))
	}
	return local
}

func (b *tsImportBuilder) render() string {
	if len(b.byMod) == 0 {
		return ""
	}
	mods := make([]string, 0, len(b.byMod))
	for m := range b.byMod {
		mods = append(mods, m)
	}
	sort.Strings(mods)
	var out strings.Builder
	for _, m := range mods {
		specs := b.byMod[m]
		sort.Strings(specs)
		out.WriteString(fmt.Sprintf("import { %s } from '%s';\n", strings.Join(specs, ", "), m))
	}
	return out.String()
}

func tsActionImport(sr SampleRoute, actionFiles []string, skipActions bool) (string, string) {
	if skipActions || sr.IsFallback || sr.Controller == "" || sr.ActionMethod == "" {
		return "", ""
	}
	parts := []string{"actions"}
	if sr.PackagePath != "" {
		for _, seg := range strings.Split(sr.PackagePath, "/") {
			seg = strings.TrimSpace(seg)
			if seg != "" {
				parts = append(parts, seg)
			}
		}
	}
	relPath := strings.Join(append(parts, sr.Controller+".ts"), "/")
	found := false
	for _, f := range actionFiles {
		if f == relPath {
			found = true
			break
		}
	}
	if !found {
		return "", ""
	}
	fn := tsCamelIdentifier(sr.ActionMethod)
	return "../../" + strings.TrimSuffix(relPath, ".ts"), fn
}

func tsNamedRouteImport(sr SampleRoute, routeFiles []string, skipRoutes bool) (string, string) {
	if skipRoutes || sr.IsFallback || sr.Name == "" {
		return "", ""
	}
	var cleanParts []string
	for _, p := range strings.Split(sr.Name, ".") {
		p = strings.TrimSpace(p)
		if p != "" {
			cleanParts = append(cleanParts, p)
		}
	}
	if len(cleanParts) == 0 {
		return "", ""
	}
	parts := []string{"routes"}
	for i := 0; i < len(cleanParts)-1; i++ {
		parts = append(parts, ir.SanitizeDirSegment(cleanParts[i]))
	}
	relPath := strings.Join(append(parts, "index.ts"), "/")
	found := false
	for _, f := range routeFiles {
		if f == relPath {
			found = true
			break
		}
	}
	if !found {
		return "", ""
	}
	fn := tsCamelIdentifier(cleanParts[len(cleanParts)-1])
	return "../../" + strings.TrimSuffix(relPath, "/index.ts"), fn
}

func tsCamelIdentifier(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "index"
	}
	clean := strings.NewReplacer("-", " ", "_", " ", ".", " ").Replace(s)
	words := strings.Fields(clean)
	if len(words) == 0 {
		return "index"
	}
	var b strings.Builder
	for i, w := range words {
		if i == 0 {
			b.WriteString(strings.ToLower(w[:1]) + w[1:])
		} else {
			b.WriteString(strings.ToUpper(w[:1]) + w[1:])
		}
	}
	return filepath.ToSlash(b.String())
}

func tsSampleCallArgs(sr SampleRoute) string {
	if len(sr.Params) == 0 {
		return ""
	}
	if len(sr.Params) == 1 {
		p := sr.Params[0]
		if p.IsNumeric {
			return p.SampleValue
		}
		return fmt.Sprintf("'%s'", p.SampleValue)
	}
	parts := make([]string, 0, len(sr.Params))
	for _, p := range sr.Params {
		if p.IsNumeric {
			parts = append(parts, fmt.Sprintf("%s: %s", p.Name, p.SampleValue))
		} else {
			parts = append(parts, fmt.Sprintf("%s: '%s'", p.Name, p.SampleValue))
		}
	}
	return "{ " + strings.Join(parts, ", ") + " }"
}
