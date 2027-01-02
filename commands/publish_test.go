package commands

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
)

func TestPublishCommandHandle(t *testing.T) {
	wf := &mockWayfinder{
		publishResult: &contracts.PublishResult{
			DryRun: true,
			Targets: map[string]*contracts.PublishTargetResult{
				contracts.TargetTypeScript: {
					Target:      contracts.TargetTypeScript,
					PackageName: "@acme/client",
					Version:     "1.2.0",
					Registry:    "https://npm.pkg.github.com",
					DryRun:      true,
				},
				contracts.TargetPython: {
					Target:      contracts.TargetPython,
					PackageName: "acme-client",
					Version:     "1.2.0",
					Registry:    "https://pypi.internal.acme.dev/simple/",
					DryRun:      true,
				},
			},
		},
	}

	cmd := NewPublish(func() (contracts.Wayfinder, error) {
		return wf, nil
	})

	assert.Equal(t, "wayfinder:publish", cmd.Signature())
	assert.Equal(t, "wayfinder", cmd.Extend().Category)
	assert.Len(t, cmd.Extend().Flags, 9)

	ctx := &mockConsoleContext{
		stringOpts: map[string]string{
			"target":   "ts, python",
			"version":  "1.2.0",
			"registry": "https://npm.pkg.github.com",
			"tag":      "next",
			"access":   "restricted",
		},
		boolOpts: map[string]bool{
			"dry-run":    true,
			"generate":   true,
			"skip-build": true,
		},
	}

	err := cmd.Handle(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"ts", "python"}, wf.gotPublishOpts.Targets)
	assert.Equal(t, "1.2.0", wf.gotPublishOpts.Version)
	assert.Equal(t, "https://npm.pkg.github.com", wf.gotPublishOpts.Registry)
	assert.Equal(t, "next", wf.gotPublishOpts.Tag)
	assert.Equal(t, "restricted", wf.gotPublishOpts.Access)
	assert.True(t, wf.gotPublishOpts.DryRun)
	assert.True(t, wf.gotPublishOpts.GenerateFirst)
	assert.True(t, wf.gotPublishOpts.SkipBuild)
	assert.Contains(t, ctx.successMsg, "Wayfinder publish (dry-run):")
	assert.Contains(t, ctx.successMsg, "[ts] @acme/client@1.2.0")
	assert.Contains(t, ctx.successMsg, "[python] acme-client@1.2.0")
}

func TestPublishCommandError(t *testing.T) {
	wf := &mockWayfinder{publishErr: errors.New("missing token")}
	cmd := NewPublish(func() (contracts.Wayfinder, error) {
		return wf, nil
	})
	ctx := &mockConsoleContext{}
	err := cmd.Handle(ctx)
	require.Error(t, err)
	assert.Contains(t, ctx.errorMsg, "Wayfinder publish failed: missing token")
}

func TestPublishCommandMultiRegistryAndPartialFailure(t *testing.T) {
	// 1. Multi-registry success with --registries flag
	wf := &mockWayfinder{
		publishResult: &contracts.PublishResult{
			Targets: map[string]*contracts.PublishTargetResult{
				contracts.TargetTypeScript: {
					Target:      contracts.TargetTypeScript,
					PackageName: "@acme/client",
					Version:     "2.0.0",
					Registries: []*contracts.PublishRegistryResult{
						{Name: "npm", Registry: "https://registry.npmjs.org"},
						{Name: "github", Registry: "https://npm.pkg.github.com"},
					},
				},
			},
		},
	}
	cmd := NewPublish(func() (contracts.Wayfinder, error) { return wf, nil })
	ctx := &mockConsoleContext{
		stringOpts: map[string]string{
			"target":     "ts",
			"registries": "npm, github",
		},
	}
	require.NoError(t, cmd.Handle(ctx))
	assert.Equal(t, []string{"npm", "github"}, wf.gotPublishOpts.Registries)
	assert.Contains(t, ctx.successMsg, "[ts:npm] @acme/client@2.0.0 -> https://registry.npmjs.org")
	assert.Contains(t, ctx.successMsg, "[ts:github] @acme/client@2.0.0 -> https://npm.pkg.github.com")

	// 2. Partial failure reports both failed and succeeded registries
	wfPartial := &mockWayfinder{
		publishResult: &contracts.PublishResult{
			Targets: map[string]*contracts.PublishTargetResult{
				contracts.TargetTypeScript: {
					Target:      contracts.TargetTypeScript,
					PackageName: "@acme/client",
					Version:     "2.0.0",
					Registries: []*contracts.PublishRegistryResult{
						{Name: "github", Registry: "https://npm.pkg.github.com", Error: "503 unavailable"},
						{Name: "npm", Registry: "https://registry.npmjs.org"},
					},
				},
			},
		},
		publishErr: errors.New("publish failed for one or more registries"),
	}
	cmdPartial := NewPublish(func() (contracts.Wayfinder, error) { return wfPartial, nil })
	ctxPartial := &mockConsoleContext{}
	err := cmdPartial.Handle(ctxPartial)
	require.Error(t, err)
	assert.Contains(t, ctxPartial.errorMsg, "[ts:github] FAILED (503 unavailable)")
	assert.Contains(t, ctxPartial.errorMsg, "[ts:npm] @acme/client@2.0.0 -> https://registry.npmjs.org")
}
