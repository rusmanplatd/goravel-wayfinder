# Contributing to Goravel Wayfinder

Thank you for your interest in contributing to **Goravel Wayfinder**!

## Development Setup

- **Go**: version specified in `go.mod`
- **Node.js**: 20+ (for `vite-plugin/`)

### Running Go Tests

```bash
go vet ./...
go test -v -race ./...
```

### Building & Testing the Vite Plugin

```bash
cd vite-plugin
npm ci
npm run build
npm test
```

## Pull Request Guidelines

1. Fork the repository and create a branch from `master`.
2. Use clear, conventional commit messages (`feat: ...`, `fix: ...`, `refactor: ...`, `docs: ...`, `test: ...`) and sign your commits (`git commit -S`).
3. Add or update unit tests for any new or changed behavior.
4. Ensure both Go and Vite plugin test suites pass before opening a pull request.

## License

By contributing, you agree that your contributions will be licensed under the [MIT License](LICENSE).
