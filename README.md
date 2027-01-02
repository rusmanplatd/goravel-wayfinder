# Goravel Wayfinder

[![CI](https://github.com/rusmanplatd/goravel-wayfinder/actions/workflows/ci.yml/badge.svg)](https://github.com/rusmanplatd/goravel-wayfinder/actions/workflows/ci.yml)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go)](https://go.dev/)
[![Go Reference](https://pkg.go.dev/badge/github.com/rusmanplatd/goravel-wayfinder.svg)](https://pkg.go.dev/github.com/rusmanplatd/goravel-wayfinder)
[![Docs](https://img.shields.io/badge/docs-GitHub%20Pages-0969da)](https://rusmanplatd.github.io/goravel-wayfinder/)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**Goravel Wayfinder** bridges your [Goravel](https://www.goravel.dev/) backend and TypeScript frontend — inspired by [Laravel Wayfinder](https://github.com/laravel/wayfinder). It inspects your registered Goravel routes and automatically generates fully-typed, importable TypeScript functions for controller actions and named routes.

📖 **Documentation:** [https://rusmanplatd.github.io/goravel-wayfinder/](https://rusmanplatd.github.io/goravel-wayfinder/)

## Features

- **Type-safe controller actions & named routes** generated directly from `facades.Route().GetRoutes()`
- **TypeScript types for Go models, HTTP requests, HTTP responses, and enums** scanned from your Go source (`app/models`, `app/http/requests`, `app/http/responses`, `modules/*/models`, etc.) with cross-package `import type` resolution and generic support
- **Zod validation schemas (`schemas/`)** generated automatically for all models and Goravel `FormRequest` structs (parsing `Rules()`, enums, embeds, wildcards like `tags.*`, and nested rules like `items.*.name`)
- **External Goravel package scanning** — add Go module package paths (including globs and `/...` wildcards) to `type_paths` to scan types, Zod schemas, and controller handlers from other Go modules via `go list -m`
- **Zero-friction Inertia.js integration** (`<Link>`, `router.visit()`, `useForm().submit()`)
- **Full Goravel routing support**: `GET|HEAD`, `POST`, `PUT`, `PATCH`, `DELETE`, `OPTIONS`, `ANY`, `Resource()` expansion, `{param}`, `{param?}`, `:param`, `*wildcard`, and `{subdomain}.example.com` domain routing
- **HTML form helper variants (`--with-form`)** with automatic `_method` spoofing for `PUT`, `PATCH`, and `DELETE`
- **Built-in `fetch` HTTP client** (`wayfinder/http.ts`) with JSON/FormData serialization, CSRF header support, timeouts, interceptors, typed `HttpError` (with 422 validation errors), and opt-in per-endpoint `.fetch()` helpers (`--with-http`)
- **Multi-target generation (`ts`, `dart`, `kotlin`, `ktor`/`kotlin-ktor`, `go`/`golang`, `swift`, `alamofire`/`swift-alamofire`, `java`/`apache-httpclient`, `spring`/`spring-restclient`, `python`/`requests`/`python-requests`, `aiohttp`/`python-aiohttp`)** — generate TypeScript (`fetch`), Flutter/Dart (`dio`), Kotlin (`Retrofit` or `Ktor Client` + Coroutines + `kotlinx.serialization`), Go (`net/http` stdlib), Swift (`URLSession` or `Alamofire` + `async/await` + `Codable`/`Sendable`), Java (Apache HttpClient 5 + Jackson), Spring (Spring 6.1+ `RestClient` + Jackson), and Python (`psf/requests` or `aio-libs/aiohttp` + Pydantic v2) standalone client packages in a single run from one shared route & Go AST scan
- **Interactive HTML File Explorer (`--with-docs`)** generating a self-contained `<target-path>/index.html` per target powered by Monaco Editor (with automatic offline fallback) and a local browser-persisted `playground/` folder to browse generated files, exported symbols, and routes with search, copy-import helpers, and light/dark themes
- **Query parameter serialization** (`query` and `mergeQuery`) and global `setUrlDefaults` / `addUrlDefault`
- **Companion Vite plugin** (`vite-plugin/`) for automatic generation on build and live regeneration when Go route/controller files change

## Installation

Install the package using Goravel's package installer:

```bash
go run . artisan package:install github.com/rusmanplatd/goravel-wayfinder
```

This registers `&wayfinder.ServiceProvider{}` in `bootstrap/providers.go` and publishes `config/wayfinder.go`.

## Generating TypeScript Definitions

Run the Artisan command:

```bash
go run . artisan wayfinder:generate
```

### Command Options

| Flag | Description |
| --- | --- |
| `--path=<dir>` | Override the base output directory (default: `resources/wayfinder/<target>`, e.g. `resources/wayfinder/ts`, `resources/wayfinder/dart`, `resources/wayfinder/kotlin`, `resources/wayfinder/go`, `resources/wayfinder/swift`) |
| `--target=<targets>` | Comma-separated generation targets to run (`ts`, `dart`, `kotlin`, `ktor`/`kotlin-ktor`, `go`/`golang`, `swift`, `alamofire`/`swift-alamofire`, `java`/`apache-httpclient`, `spring`/`spring-restclient`, `python`/`requests`/`python-requests`, `aiohttp`/`python-aiohttp`; defaults to configured `targets` or `ts`) |
| `--skip-actions` | Skip generating controller action files (`actions/`) |
| `--skip-routes` | Skip generating named route files (`routes/`) |
| `--skip-types` | Skip generating TypeScript types (`types/`) for models, requests, and responses |
| `--skip-schemas` | Skip generating Zod validation schemas (`schemas/`) for models and `FormRequest`s |
| `--with-form` | Generate `.form` HTML form helper variants |
| `--with-http` | Generate `.fetch` HTTP client helper variants |
| `--with-docs` | Generate a self-contained interactive HTML file explorer (`<target-path>/index.html`) for each enabled target |

### Generated Output Structure

```text
resources/wayfinder/ts/
├── index.html            # Interactive generated file explorer (--with-docs)
├── wayfinder-runtime/    # Offline playground runtime (TS transpiler; Go target packs yaegi WASM)
├── wayfinder/
│   ├── index.ts          # Core types & runtime helpers
│   └── http.ts           # Fetch-based HTTP client runtime
├── actions/
│   ├── index.ts
│   └── app/http/controllers/
│       ├── index.ts
│       └── PostController.ts
└── routes/
    ├── index.ts
    └── posts/
        └── index.ts
└── types/
    ├── index.ts
    └── app/
        ├── models/index.ts
        └── http/
            ├── requests/index.ts
            └── responses/index.ts
└── schemas/
    ├── index.ts
    └── app/
        ├── models/index.ts
        └── http/
            └── requests/index.ts
```

## Frontend Usage

### Controller Actions

```ts
import { show, update } from '@/actions/app/http/controllers/PostController';

show(1);
// { url: '/posts/1', method: 'get' }

show.url(1, { query: { page: 2 } });
// '/posts/1?page=2'

show.head(1);
// { url: '/posts/1', method: 'head' }

update({ id: 1 });
// { url: '/posts/1', method: 'put' }
```

### Named Routes

```ts
import { show } from '@/routes/posts';

show(1);
// { url: '/posts/1', method: 'get' }
```

### Inertia.js Forms

```tsx
import { useForm } from '@inertiajs/react';
import { store } from '@/actions/app/http/controllers/PostController';

const form = useForm({ title: '' });
form.submit(store());
```

### HTML Form Variants (`--with-form`)

```tsx
import { update } from '@/actions/app/http/controllers/PostController';

<form {...update.form(1)}>
    {/* action="/posts/1?_method=PUT" method="post" */}
</form>
```

### HTTP Client (`fetch`)

Wayfinder always generates a zero-dependency, `fetch`-based HTTP client in `wayfinder/http.ts` (re-exported from `wayfinder/index.ts`):

```ts
import { http, createHttpClient, configureHttpClient, isHttpError } from '@/wayfinder';
import { show, store } from '@/actions/app/http/controllers/PostController';
import type { Post } from '@/types/app/models';

// Configure defaults once (e.g. in app bootstrap)
configureHttpClient({
    baseUrl: '/api',
    timeout: 10_000,
    onRequest: (ctx) => {
        const token = localStorage.getItem('token');
        if (token) ctx.headers.set('Authorization', `Bearer ${token}`);
    },
});

// Execute any RouteDefinition directly (request & response types are inferred automatically from your Go controller!)
const post = await http.request(show(1));

// Handle typed HTTP & 422 validation errors
try {
    await http.request(store(), { body: { title: '' } });
} catch (err) {
    if (isHttpError(err) && err.isValidationError) {
        console.log(err.validationErrors); // { title: ['The title field is required.'] }
    }
}

// Or create an isolated client instance (explicit generic overrides still work)
const api = createHttpClient({ baseUrl: 'https://api.example.com', csrf: false });
const created = await api.request<Post>(store(), { body: { title: 'Hello' } });
```

### Per-Endpoint `.fetch()` Helpers (`--with-http`)

Enable `--with-http` (or `"with_http": true` in `config/wayfinder.go`, or `httpClient: true` in the Vite plugin) to attach `.fetch` helpers directly to generated actions and routes. Request body (`TBody`) and response (`TResponse`) types are automatically inferred from your Go controller methods (`ValidateRequest`, `Bind`, `Json`, etc.) when `types/` generation is enabled:

```ts
import { show, store, update } from '@/actions/app/http/controllers/PostController';

const post = await show.fetch(1, { query: { include: 'author' } });
const created = await store.fetch({ body: { title: 'Hello' } });
await update.fetch.patch(1, { body: { title: 'Updated' } });
```

### Zod Validation Schemas (`schemas/`)

Unless `--skip-schemas` is set, Wayfinder generates Zod validation schemas under `schemas/` for all models, all `FormRequest` structs (any struct implementing `Rules(...) map[string]any`), and any scanned packages they reference:

```ts
import { UserSchema } from '@/schemas/app/models';
import { CreateUserRequestSchema } from '@/schemas/app/http/requests';

const parsed = CreateUserRequestSchema.safeParse(formData);
```

- **Models & Enums:** Mirrors `json`/`form` tags, `omitempty`, pointer nullability, embedded `orm.Model` / `orm.Timestamps` / `orm.SoftDeletes` / `gorm.Model`, `z.enum(...)` / `z.union([z.literal(...)])`, and cross-package schema imports in topological declaration order.
- **`FormRequest` Rules:** Parses `Rules()` literals (pipe strings, raw regex, and `[]string`/`[]any` slices) including `required`, `sometimes`, `optional`, `nullable`, `string`, `int`/`integer`, `uint`, `numeric`/`float`/`number`, `bool`, `map`, `email`, `url`, `uuid`, `ip`/`ipv4`/`ipv6`, `alpha`/`alpha_num`/`alpha_dash`, `min`, `max`, `size`/`len`, `between`, `gt`/`gte`/`lt`/`lte`, `starts_with`, `ends_with`, `regex`, `in`, `not_in`, wildcard array rules (`tags.*`), nested object-array rules (`items.*.name`), and rule-only keys.
- **Standalone from `types/`:** Running with `--skip-types` still scans and generates `schemas/`.

### Scanning External Goravel Packages

You can scan types, Zod schemas, and controller handlers from other Go/Goravel packages listed in `go.mod` (including `replace` directives, `go.work`, and `GOMODCACHE`) by adding their module package paths to `type_paths` in `config/wayfinder.go`:

```go
"type_paths": []string{
    "app/models",
    "app/http/requests",
    "app/http/responses",
    "modules/*/models",
    "modules/*/http/requests",
    "modules/*/http/responses",
    "github.com/acme/goravel-billing/models",
    "github.com/acme/goravel-billing/http/requests",
    // or recursive:
    // "github.com/acme/goravel-billing/...",
},
```

External package outputs are placed under `types/<module>/<subpath>/` and `schemas/<module>/<subpath>/` with working cross-package imports.

## Multi-Target & Flutter/Dart (Dio) Generation

Wayfinder supports generating TypeScript and a publishable Flutter/Dart package backed by [Dio](https://pub.dev/packages/dio) in a single run (sharing route normalization and Go AST scanning).

### CLI Usage

```bash
# Generate Dart/Flutter package only
go run . artisan wayfinder:generate --target=dart --path=dist/dart

# Generate both TypeScript and Dart/Flutter simultaneously
go run . artisan wayfinder:generate --target=ts,dart
```

### Multi-Target `config/wayfinder.go`

```go
"targets": map[string]any{
    "ts": map[string]any{
        "path": "resources/js",
    },
    "dart": map[string]any{
        "path":                "dist/wayfinder_client",
        "package_name":        "wayfinder_client",
        "package_version":     "0.1.0",
        "package_description": "Auto-generated Goravel Wayfinder Dart/Dio client.",
        "dio_version":         "^5.7.0",
        "sdk_constraint":      ">=3.0.0 <4.0.0",
    },
},
```

### Flutter/Dart Usage

```dart
import 'package:dio/dio.dart';
import 'package:wayfinder_client/wayfinder_client.dart';

void main() async {
  // Configure the default Dio instance once (or pass a custom WayfinderHttpClient per call)
  WayfinderHttp.configure(
    dio: Dio(BaseOptions(baseUrl: 'https://api.example.com')),
  );

  // Typed controller actions with automatic fromJson / toJson & DateTime parsing
  final post = await PostController.show.request(id: 1, query: {'include': 'author'});
  final created = await PostController.store.request(
    body: const CreatePostRequest(title: 'Hello Flutter'),
  );

  // Build URLs or RouteDefinitions directly
  final url = PostController.show.url(id: 1, query: {'page': 2});

  // Handle structured HTTP & Goravel 422 validation errors
  try {
    await PostController.update.requestPatch(id: 1, body: {'title': ''});
  } on WayfinderHttpException catch (e) {
    if (e.isValidationError) {
      print(e.validationErrors); // {'title': ['The title field is required.']}
    }
  }
}
```

## Companion Vite Plugin

The companion Vite plugin lives in `vite-plugin/` (`@goravel/vite-plugin-wayfinder`).

```ts
import { defineConfig } from 'vite';
import { wayfinder } from '@goravel/vite-plugin-wayfinder';

export default defineConfig({
    plugins: [
        wayfinder({
            path: 'resources/js',
            formVariants: true,
            httpClient: true,
            docs: true,
            // command: 'go run . artisan wayfinder:generate',
            // patterns: ['routes/**/*.go', 'app/http/controllers/**/*.go'],
        }),
    ],
});
```

## Publishing Generated Packages to Registries

Every Wayfinder target emits a publish-ready package manifest (`package.json` + `tsconfig.json` + `index.ts` for TypeScript, `pubspec.yaml` for Dart, `pyproject.toml` + `MANIFEST.in` for Python/aiohttp, `build.gradle.kts` with `maven-publish` for Kotlin/Ktor/Java/Spring, `go.mod` for Go, and `Package.swift` for Swift/Alamofire). All published packages bundle `README.md`, `index.html`, and `wayfinder-runtime/` (WASM/offline explorer assets) when present.

Configure shared metadata and per-target `publish` settings in `config/wayfinder.go` (credentials are always referenced by environment variable name, never raw secrets):

```go
"package_version":    "1.0.0",
"package_license":    "MIT",
"package_repository": "https://github.com/acme/api-clients",
"targets": map[string]any{
    "ts": map[string]any{
        "path":         "resources/wayfinder/ts",
        "package_name": "@acme/api-client",
        "publish": map[string]any{
            "access": "public", // shared default inherited by named registries
            "registries": map[string]any{
                "npm": map[string]any{
                    "registry":  "https://registry.npmjs.org",
                    "token_env": "NPM_TOKEN",
                },
                "github": map[string]any{
                    "registry":  "https://npm.pkg.github.com",
                    "token_env": "GITHUB_TOKEN",
                },
            },
        },
    },
    "python": map[string]any{
        "path":         "resources/wayfinder/python",
        "package_name": "acme_api_client",
        "publish": map[string]any{
            "registry":  "https://pypi.internal.acme.dev/simple/",
            "token_env": "PYPI_TOKEN",
        },
    },
    "kotlin": map[string]any{
        "path":           "resources/wayfinder/kotlin",
        "kotlin_package": "com.acme.wayfinder",
        "publish": map[string]any{
            "registry":     "https://maven.pkg.github.com/acme/api-clients",
            "username_env": "GITHUB_ACTOR",
            "password_env": "GITHUB_TOKEN",
        },
    },
    "go": map[string]any{
        "path":        "resources/wayfinder/go",
        "module_path": "github.com/acme/api-client-go",
        "publish": map[string]any{
            "repository": "git@github.com:acme/api-client-go.git",
            "branch":     "main",
        },
    },
},
```

Run `artisan wayfinder:publish` to validate, build, dry-run, or publish one or more targets:

```bash
# Dry-run build & verification without uploading (credentials are not required in --dry-run)
go run . artisan wayfinder:publish --target=ts,python,kotlin,go --dry-run

# Regenerate with a new version, build once, and publish to all configured registries for ts
go run . artisan wayfinder:publish --target=ts --generate --version=1.2.0 --tag=latest

# Publish only to specific named registries in explicit order
go run . artisan wayfinder:publish --target=ts --registries=npm,github --version=1.2.0

# Override with a one-off ad-hoc registry URL (cannot be combined with --registries)
go run . artisan wayfinder:publish --target=ts --registry=https://verdaccio.internal --version=1.2.0

# Stamp a new version into existing generated manifests and publish
go run . artisan wayfinder:publish --target=python,dart --version=1.2.1
```

## License

MIT
