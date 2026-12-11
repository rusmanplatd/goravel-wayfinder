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
- **Zero-friction Inertia.js integration** (`<Link>`, `router.visit()`, `useForm().submit()`)
- **Full Goravel routing support**: `GET|HEAD`, `POST`, `PUT`, `PATCH`, `DELETE`, `OPTIONS`, `ANY`, `Resource()` expansion, `{param}`, `{param?}`, `:param`, `*wildcard`, and `{subdomain}.example.com` domain routing
- **HTML form helper variants (`--with-form`)** with automatic `_method` spoofing for `PUT`, `PATCH`, and `DELETE`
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
| `--path=<dir>` | Override the base output directory (default: `resources/js`) |
| `--skip-actions` | Skip generating controller action files (`actions/`) |
| `--skip-routes` | Skip generating named route files (`routes/`) |
| `--skip-types` | Skip generating TypeScript types (`types/`) for models, requests, and responses |
| `--with-form` | Generate `.form` HTML form helper variants |

### Generated Output Structure

```text
resources/js/
├── wayfinder/
│   └── index.ts          # Core types & runtime helpers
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
            // command: 'go run . artisan wayfinder:generate',
            // patterns: ['routes/**/*.go', 'app/http/controllers/**/*.go'],
        }),
    ],
});
```

## License

MIT
