package publisher

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rusmanplatd/goravel-wayfinder/contracts"
)

func TestPubPublisherCustomRegistryAndDryRun(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "pubspec.yaml"), []byte("name: wayfinder_client\nversion: 0.1.0\n"), 0o644))
	t.Setenv("TEST_PUB_TOKEN", "pub-secret")

	var pubspecDuringPublish string
	runner := &mockRunner{
		available: map[string]bool{"dart": true},
		onRun: func(spec CmdSpec) (CmdOutput, error) {
			if len(spec.Args) >= 2 && spec.Args[0] == "pub" && spec.Args[1] == "publish" {
				raw, _ := os.ReadFile(filepath.Join(dir, "pubspec.yaml"))
				pubspecDuringPublish = string(raw)
			}
			return CmdOutput{Stdout: "ok"}, nil
		},
	}
	p := &PubPublisher{}

	res, err := p.Publish(context.Background(), TargetPublishInput{
		Target:       contracts.TargetDart,
		OutputPath:   dir,
		Version:      "1.1.0",
		StampVersion: true,
		DryRun:       true,
		Publish: contracts.PublishConfig{
			Registry: "https://pub.internal.acme.dev",
			TokenEnv: "TEST_PUB_TOKEN",
		},
	}, runner)
	require.NoError(t, err)
	assert.Equal(t, "wayfinder_client", res.PackageName)
	assert.Equal(t, "1.1.0", res.Version)
	assert.Equal(t, "https://pub.internal.acme.dev", res.Registry)

	assert.Contains(t, pubspecDuringPublish, "publish_to: https://pub.internal.acme.dev")
	rawPubspec, _ := os.ReadFile(filepath.Join(dir, "pubspec.yaml"))
	assert.Contains(t, string(rawPubspec), "version: 1.1.0")
	assert.NotContains(t, string(rawPubspec), "publish_to:", "pubspec.yaml should be restored after publish")

	require.Len(t, runner.calls, 2)
	assert.Equal(t, []string{"pub", "token", "add", "https://pub.internal.acme.dev", "--env-var", "TEST_PUB_TOKEN"}, runner.calls[0].Args)
	assert.Equal(t, []string{"pub", "publish", "--dry-run"}, runner.calls[1].Args)
}

func TestMavenPublisherGradleAndDryRun(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "build.gradle.kts"), []byte("version = \"0.1.0\"\nartifactId = \"wayfinder-kotlin-client\"\n"), 0o644))
	t.Setenv("TEST_GH_USER", "octocat")
	t.Setenv("TEST_GH_TOKEN", "ghp_123")

	runner := &mockRunner{available: map[string]bool{"gradle": true}}
	p := &MavenPublisher{}

	// 1. Dry-run runs assemble + publishToMavenLocal
	resDry, err := p.Publish(context.Background(), TargetPublishInput{
		Target:     contracts.TargetKotlin,
		OutputPath: dir,
		DryRun:     true,
		Publish: contracts.PublishConfig{
			Registry:    "https://maven.pkg.github.com/acme/repo",
			UsernameEnv: "TEST_GH_USER",
			PasswordEnv: "TEST_GH_TOKEN",
		},
	}, runner)
	require.NoError(t, err)
	assert.True(t, resDry.DryRun)
	assert.Equal(t, "wayfinder-kotlin-client", resDry.PackageName)
	require.Len(t, runner.calls, 1)
	assert.Equal(t, "gradle", runner.calls[0].Name)
	assert.Equal(t, []string{"assemble", "publishToMavenLocal"}, runner.calls[0].Args)
	assert.Contains(t, runner.calls[0].Env, "WAYFINDER_MAVEN_REGISTRY=https://maven.pkg.github.com/acme/repo")
	assert.Contains(t, runner.calls[0].Env, "WAYFINDER_MAVEN_USERNAME=octocat")
	assert.Contains(t, runner.calls[0].Env, "WAYFINDER_MAVEN_PASSWORD=ghp_123")

	// 2. Real publish runs `publish` with ./gradlew when present
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gradlew"), []byte("#!/bin/sh\n"), 0o755))
	runner.calls = nil
	resReal, err := p.Publish(context.Background(), TargetPublishInput{
		Target:       contracts.TargetKotlin,
		OutputPath:   dir,
		Version:      "2.0.0",
		StampVersion: true,
		Publish: contracts.PublishConfig{
			Registry:    "https://maven.pkg.github.com/acme/repo",
			UsernameEnv: "TEST_GH_USER",
			PasswordEnv: "TEST_GH_TOKEN",
		},
	}, runner)
	require.NoError(t, err)
	assert.Equal(t, "2.0.0", resReal.Version)
	require.Len(t, runner.calls, 1)
	assert.Equal(t, "./gradlew", runner.calls[0].Name)
	assert.Equal(t, []string{"publish"}, runner.calls[0].Args)
	assert.Contains(t, runner.calls[0].Env, "WAYFINDER_MAVEN_USERNAME=octocat")
	assert.Contains(t, runner.calls[0].Env, "WAYFINDER_MAVEN_PASSWORD=ghp_123")
}

func TestCredentialFreeDryRunAcrossPublishers(t *testing.T) {
	t.Setenv("UNSET_CRED_TOKEN", "")
	t.Setenv("UNSET_CRED_USER", "")
	t.Setenv("UNSET_CRED_PASS", "")

	// PyPI
	pyDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(pyDir, "pyproject.toml"), []byte("[project]\nname = \"acme\"\nversion = \"1.0.0\"\n"), 0o644))
	pyPub := &PyPIPublisher{}
	_, err := pyPub.Publish(context.Background(), TargetPublishInput{
		Target:     contracts.TargetPython,
		OutputPath: pyDir,
		DryRun:     true,
		Publish:    contracts.PublishConfig{TokenEnv: "UNSET_CRED_TOKEN", UsernameEnv: "UNSET_CRED_USER", PasswordEnv: "UNSET_CRED_PASS"},
	}, &mockRunner{available: map[string]bool{"uv": true}})
	require.NoError(t, err)

	// Pub (Dart)
	dartDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dartDir, "pubspec.yaml"), []byte("name: acme\nversion: 1.0.0\n"), 0o644))
	dartPub := &PubPublisher{}
	_, err = dartPub.Publish(context.Background(), TargetPublishInput{
		Target:     contracts.TargetDart,
		OutputPath: dartDir,
		DryRun:     true,
		Publish:    contracts.PublishConfig{Registry: "https://pub.internal.acme.dev", TokenEnv: "UNSET_CRED_TOKEN"},
	}, &mockRunner{available: map[string]bool{"dart": true}})
	require.NoError(t, err)

	// Maven (Kotlin/Java)
	jvmDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(jvmDir, "build.gradle.kts"), []byte("version = \"1.0.0\"\nartifactId = \"acme\"\n"), 0o644))
	mavenPub := &MavenPublisher{}
	_, err = mavenPub.Publish(context.Background(), TargetPublishInput{
		Target:     contracts.TargetKotlin,
		OutputPath: jvmDir,
		DryRun:     true,
		Publish:    contracts.PublishConfig{Registry: "https://maven.pkg.github.com/acme/repo", UsernameEnv: "UNSET_CRED_USER", PasswordEnv: "UNSET_CRED_PASS"},
	}, &mockRunner{available: map[string]bool{"gradle": true}})
	require.NoError(t, err)

	// Git (Go)
	goDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(goDir, "go.mod"), []byte("module github.com/acme/sdk\n"), 0o644))
	gitPub := &GitPublisher{}
	_, err = gitPub.Publish(context.Background(), TargetPublishInput{
		Target:     contracts.TargetGo,
		OutputPath: goDir,
		Version:    "1.0.0",
		DryRun:     true,
		Publish:    contracts.PublishConfig{Repository: "https://github.com/acme/sdk.git", TokenEnv: "UNSET_CRED_TOKEN"},
	}, &mockRunner{available: map[string]bool{"git": true}})
	require.NoError(t, err)
}
