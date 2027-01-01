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
	assert.Len(t, cmd.Extend().Flags, 8)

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
