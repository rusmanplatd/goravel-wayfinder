package commands

import (
	"testing"

	contractsconsole "github.com/goravel/framework/contracts/console"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
)

type mockWayfinder struct {
	gotOpts        contracts.GenerateOptions
	result         *contracts.GenerateResult
	err            error
	gotPublishOpts contracts.PublishOptions
	publishResult  *contracts.PublishResult
	publishErr     error
}

func (m *mockWayfinder) Generate(opts ...contracts.GenerateOptions) (*contracts.GenerateResult, error) {
	if len(opts) > 0 {
		m.gotOpts = opts[0]
	}
	return m.result, m.err
}

func (m *mockWayfinder) Publish(opts ...contracts.PublishOptions) (*contracts.PublishResult, error) {
	if len(opts) > 0 {
		m.gotPublishOpts = opts[0]
	}
	return m.publishResult, m.publishErr
}

type mockConsoleContext struct {
	contractsconsole.Context
	stringOpts map[string]string
	boolOpts   map[string]bool
	successMsg string
	errorMsg   string
}

func (m *mockConsoleContext) Option(key string) string {
	return m.stringOpts[key]
}

func (m *mockConsoleContext) OptionBool(key string) bool {
	return m.boolOpts[key]
}

func (m *mockConsoleContext) Success(msg string) {
	m.successMsg = msg
}

func (m *mockConsoleContext) Error(msg string) {
	m.errorMsg = msg
}

func TestGenerateCommandHandle(t *testing.T) {
	wf := &mockWayfinder{
		result: &contracts.GenerateResult{
			OutputPath:     "resources/inertia",
			ActionsCount:   5,
			RoutesCount:    8,
			TypesCount:     12,
			SchemasCount:   9,
			DocsPath:       "resources/inertia/index.html",
			GeneratedFiles: []string{"a.ts", "b.ts"},
		},
	}

	cmd := NewGenerate(func() (contracts.Wayfinder, error) {
		return wf, nil
	})

	assert.Equal(t, "wayfinder:generate", cmd.Signature())
	assert.Equal(t, "wayfinder", cmd.Extend().Category)
	assert.Len(t, cmd.Extend().Flags, 9)

	ctx := &mockConsoleContext{
		stringOpts: map[string]string{
			"path": "resources/inertia",
		},
		boolOpts: map[string]bool{
			"skip-actions": true,
			"skip-types":   true,
			"skip-schemas": true,
			"with-form":    true,
			"with-http":    true,
			"with-docs":    true,
		},
	}

	err := cmd.Handle(ctx)
	require.NoError(t, err)
	assert.Equal(t, "resources/inertia", wf.gotOpts.Path)
	require.NotNil(t, wf.gotOpts.SkipActions)
	assert.True(t, *wf.gotOpts.SkipActions)
	assert.Nil(t, wf.gotOpts.SkipRoutes)
	require.NotNil(t, wf.gotOpts.SkipTypes)
	assert.True(t, *wf.gotOpts.SkipTypes)
	require.NotNil(t, wf.gotOpts.SkipSchemas)
	assert.True(t, *wf.gotOpts.SkipSchemas)
	require.NotNil(t, wf.gotOpts.WithForm)
	assert.True(t, *wf.gotOpts.WithForm)
	require.NotNil(t, wf.gotOpts.WithHttp)
	assert.True(t, *wf.gotOpts.WithHttp)
	require.NotNil(t, wf.gotOpts.WithDocs)
	assert.True(t, *wf.gotOpts.WithDocs)
	assert.Contains(t, ctx.successMsg, "5 actions, 8 named routes, 12 types, and 9 schemas")
	assert.Contains(t, ctx.successMsg, "explorer: resources/inertia/index.html")
}

func TestGenerateCommandMultiTarget(t *testing.T) {
	wf := &mockWayfinder{
		result: &contracts.GenerateResult{
			OutputPath:     "resources/js",
			ActionsCount:   5,
			RoutesCount:    8,
			TypesCount:     12,
			SchemasCount:   9,
			GeneratedFiles: []string{"a.ts", "b.dart"},
			Targets: map[string]*contracts.TargetResult{
				contracts.TargetTypeScript: {
					Target:         contracts.TargetTypeScript,
					OutputPath:     "resources/js",
					ActionsCount:   5,
					RoutesCount:    8,
					TypesCount:     12,
					SchemasCount:   9,
					GeneratedFiles: []string{"a.ts"},
				},
				contracts.TargetDart: {
					Target:         contracts.TargetDart,
					OutputPath:     "resources/dart",
					ActionsCount:   5,
					RoutesCount:    8,
					TypesCount:     12,
					GeneratedFiles: []string{"b.dart"},
				},
			},
		},
	}

	cmd := NewGenerate(func() (contracts.Wayfinder, error) {
		return wf, nil
	})

	ctx := &mockConsoleContext{
		stringOpts: map[string]string{
			"target": "ts, dart",
		},
		boolOpts: map[string]bool{},
	}

	err := cmd.Handle(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"ts", "dart"}, wf.gotOpts.Targets)
	assert.Contains(t, ctx.successMsg, "[dart] 5 actions, 8 named routes, 12 types, 0 schemas in resources/dart (1 files)")
	assert.Contains(t, ctx.successMsg, "[ts] 5 actions, 8 named routes, 12 types, 9 schemas in resources/js (1 files)")
}
