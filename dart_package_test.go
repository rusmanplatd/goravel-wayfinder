package wayfinder

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
)

func TestDartIdentifiersAndPackageName(t *testing.T) {
	assert.Equal(t, "post_controller", toDartSnakeCase("PostController"))
	assert.Equal(t, "http_handler", toDartSnakeCase("HTTPHandler"))
	assert.Equal(t, "user_id", toDartSnakeCase("userID"))
	assert.Equal(t, "user_profile", toDartSnakeCase("user-profile"))

	assert.Equal(t, "displayName", toDartCamelCase("display_name"))
	assert.Equal(t, "id", toDartCamelCase("ID"))
	assert.Equal(t, "userId", toDartCamelCase("UserID"))
	assert.Equal(t, "httpStatus", toDartCamelCase("HTTPStatus"))
	assert.Equal(t, "defaultValue", toDartCamelCase("default"))
	assert.Equal(t, "classValue", toDartCamelCase("class"))

	assert.Equal(t, "PostController", toDartPascalCase("post_controller"))
	assert.Equal(t, "ApiV1", toDartPascalCase("api-v1"))

	assert.Equal(t, "basegoravel_client", deriveDartPackageName("basegoravel_client", "dist/dart", "github.com/acme/basegoravel"))
	assert.Equal(t, "basegoravel_client", deriveDartPackageName("", "resources/dart", "github.com/acme/basegoravel"))
	assert.Equal(t, "my_sdk", deriveDartPackageName("", "packages/my-sdk", ""))
	assert.Equal(t, "wayfinder_client", deriveDartPackageName("", "resources/dart", ""))
}

func TestDartPackageScaffoldAndCleanup(t *testing.T) {
	outDir := t.TempDir()

	// Stale file under managed lib/src/wayfinder/ should be removed on regeneration.
	staleFile := filepath.Join(outDir, "lib", "src", "wayfinder", "stale.dart")
	require.NoError(t, os.MkdirAll(filepath.Dir(staleFile), 0o755))
	require.NoError(t, os.WriteFile(staleFile, []byte("// stale\n"), 0o644))

	// Unrelated file outside managed directories should be preserved.
	readmeFile := filepath.Join(outDir, "README.md")
	require.NoError(t, os.WriteFile(readmeFile, []byte("# Custom\n"), 0o644))

	wf := NewWayfinder(nil, &stubRouter{infos: sampleRoutes()})
	res, err := wf.Generate(contracts.GenerateOptions{
		Targets: []string{contracts.TargetDart},
		Path:    outDir,
		TargetOptions: map[string]contracts.TargetGenerateOptions{
			contracts.TargetDart: {
				PackageName:        "basegoravel_client",
				PackageVersion:     "1.0.0",
				PackageDescription: "Basegoravel Flutter SDK",
				DioVersion:         "^5.7.0",
			},
		},
	})
	require.NoError(t, err)
	require.NotNil(t, res)

	assert.NoFileExists(t, staleFile)
	assert.FileExists(t, readmeFile)

	pubspecPath := filepath.Join(outDir, "pubspec.yaml")
	barrelPath := filepath.Join(outDir, "lib", "basegoravel_client.dart")
	assert.FileExists(t, pubspecPath)
	assert.FileExists(t, barrelPath)

	pubspec, err := os.ReadFile(pubspecPath)
	require.NoError(t, err)
	assert.Contains(t, string(pubspec), "name: basegoravel_client")
	assert.Contains(t, string(pubspec), "version: 1.0.0")
	assert.Contains(t, string(pubspec), "description: Basegoravel Flutter SDK")
	assert.Contains(t, string(pubspec), "dio: ^5.7.0")

	barrel, err := os.ReadFile(barrelPath)
	require.NoError(t, err)
	assert.Contains(t, string(barrel), "library basegoravel_client;")
	assert.Contains(t, string(barrel), "export 'src/wayfinder/wayfinder.dart';")
	assert.Contains(t, string(barrel), "export 'src/wayfinder/http_client.dart';")
}
