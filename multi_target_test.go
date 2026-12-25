package wayfinder

import (
	"testing"

	contractsconfig "github.com/goravel/framework/contracts/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
)

type stubConfig struct {
	contractsconfig.Config
	values map[string]any
}

func (s *stubConfig) Get(path string, defaultValue ...any) any {
	if v, ok := s.values[path]; ok {
		return v
	}
	if len(defaultValue) > 0 {
		return defaultValue[0]
	}
	return nil
}

func (s *stubConfig) GetString(path string, defaultValue ...string) string {
	if v, ok := s.values[path].(string); ok {
		return v
	}
	if len(defaultValue) > 0 {
		return defaultValue[0]
	}
	return ""
}

func (s *stubConfig) GetBool(path string, defaultValue ...bool) bool {
	if v, ok := s.values[path].(bool); ok {
		return v
	}
	if len(defaultValue) > 0 {
		return defaultValue[0]
	}
	return false
}

func TestResolveOptionsLegacyDefault(t *testing.T) {
	cfg := &stubConfig{
		values: map[string]any{
			"wayfinder.path":        "resources/frontend",
			"wayfinder.with_http":   true,
			"wayfinder.skip_routes": true,
		},
	}
	wf := NewWayfinder(cfg, &stubRouter{})
	resolved, err := wf.resolveOptions()
	require.NoError(t, err)
	require.Len(t, resolved.Targets, 1)
	assert.Equal(t, contracts.TargetTypeScript, resolved.Targets[0].Target)
	assert.Equal(t, "resources/frontend", resolved.Targets[0].Path)
	assert.True(t, resolved.Targets[0].WithHttp)
	assert.True(t, resolved.Targets[0].SkipRoutes)
}

func TestResolveOptionsMultiTargetConfigAndOverrides(t *testing.T) {
	cfg := &stubConfig{
		values: map[string]any{
			"wayfinder.module_prefix": "example.com/app",
			"wayfinder.with_http":     true,
			"wayfinder.targets": map[string]any{
				"ts": map[string]any{
					"path":        "resources/js",
					"skip_routes": false,
				},
				"dart": map[string]any{
					"path":            "packages/api_client",
					"skip_routes":     true,
					"package_name":    "api_client",
					"package_version": "1.2.3",
					"dio_version":     "^5.8.0",
				},
			},
		},
	}

	wf := NewWayfinder(cfg, &stubRouter{})
	resolved, err := wf.resolveOptions()
	require.NoError(t, err)
	require.Len(t, resolved.Targets, 2)

	assert.Equal(t, "example.com/app", resolved.ModulePrefix)

	tsTarget := resolved.Targets[0]
	assert.Equal(t, contracts.TargetTypeScript, tsTarget.Target)
	assert.Equal(t, "resources/js", tsTarget.Path)
	assert.False(t, tsTarget.SkipRoutes)
	assert.True(t, tsTarget.WithHttp)

	dartTarget := resolved.Targets[1]
	assert.Equal(t, contracts.TargetDart, dartTarget.Target)
	assert.Equal(t, "packages/api_client", dartTarget.Path)
	assert.True(t, dartTarget.SkipRoutes)
	assert.True(t, dartTarget.WithHttp)
	assert.Equal(t, "api_client", dartTarget.PackageName)
	assert.Equal(t, "1.2.3", dartTarget.PackageVersion)
	assert.Equal(t, "^5.8.0", dartTarget.DioVersion)
}

func TestResolveOptionsSingleDartTargetWithPath(t *testing.T) {
	wf := NewWayfinder(nil, &stubRouter{})
	resolved, err := wf.resolveOptions(contracts.GenerateOptions{
		Targets: []string{"dart"},
		Path:    "dist/dart",
	})
	require.NoError(t, err)
	require.Len(t, resolved.Targets, 1)
	assert.Equal(t, contracts.TargetDart, resolved.Targets[0].Target)
	assert.Equal(t, "dist/dart", resolved.Targets[0].Path)
}

func TestResolveOptionsRejectsUnsupportedTarget(t *testing.T) {
	wf := NewWayfinder(nil, &stubRouter{})
	_, err := wf.resolveOptions(contracts.GenerateOptions{
		Targets: []string{"ts", "python"},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `unsupported target "python"`)
	assert.Contains(t, err.Error(), "ts, dart")
}
