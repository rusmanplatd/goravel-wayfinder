package dart

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
	"github.com/rusmanplatd/goravel-wayfinder/internal/target"
)

func TestDartCoreAndDioRuntimes(t *testing.T) {
	outDir := t.TempDir()
	_, err := New().Generate(&target.SharedContext{}, target.TargetOptions{
		Target: contracts.TargetDart,
		Path:   outDir,
	})
	require.NoError(t, err)

	coreBytes, err := os.ReadFile(filepath.Join(outDir, "lib", "src", "wayfinder", "wayfinder.dart"))
	require.NoError(t, err)
	core := string(coreBytes)

	assert.Contains(t, core, "enum HttpMethod")
	assert.Contains(t, core, "class RouteDefinition")
	assert.Contains(t, core, "class RouteQueryOptions")
	assert.Contains(t, core, "void setUrlDefaults(")
	assert.Contains(t, core, "void addUrlDefault(")
	assert.Contains(t, core, "void validateParameters(")
	assert.Contains(t, core, "String buildQueryString(")
	assert.Contains(t, core, "String buildRouteUrl(")

	httpBytes, err := os.ReadFile(filepath.Join(outDir, "lib", "src", "wayfinder", "http_client.dart"))
	require.NoError(t, err)
	httpSrc := string(httpBytes)

	assert.Contains(t, httpSrc, "import 'package:dio/dio.dart';")
	assert.Contains(t, httpSrc, "class WayfinderHttpException implements Exception")
	assert.Contains(t, httpSrc, "bool get isValidationError => statusCode == 422;")
	assert.Contains(t, httpSrc, "static Map<String, List<String>>? extractValidationErrors(")
	assert.Contains(t, httpSrc, "class WayfinderHttpClient")
	assert.Contains(t, httpSrc, "Future<T> request<T>(")
	assert.Contains(t, httpSrc, "Future<Response<dynamic>> raw(")
	assert.Contains(t, httpSrc, "CancelToken? cancelToken")
	assert.Contains(t, httpSrc, "ProgressCallback? onSendProgress")
	assert.Contains(t, httpSrc, "abstract final class WayfinderHttp")
	assert.Contains(t, httpSrc, "static void configure(")
}
