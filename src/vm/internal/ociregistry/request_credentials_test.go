// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ociregistry

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/nvidia/dante/src/vm/internal/invocation"
)

func writeCredentialFixture(t *testing.T, path, contents string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), mode); err != nil {
		t.Fatal(err)
	}
}

func dockerFixture(username string) string {
	return fmt.Sprintf(`{"auths":{"nvcr.io":{"auth":%q}}}`, base64.StdEncoding.EncodeToString([]byte(username+":test-password")))
}

func TestRequestKeychainSeparatesConcurrentCallerDockerConfigs(t *testing.T) {
	root := t.TempDir()
	daemonConfig := filepath.Join(root, "daemon")
	writeCredentialFixture(t, filepath.Join(daemonConfig, "config.json"), dockerFixture("daemon"), 0o600)
	t.Setenv("DOCKER_CONFIG", daemonConfig)
	contexts := make([]context.Context, 2)
	for i, caller := range []string{"alice", "bob"} {
		directory := filepath.Join(root, caller)
		writeCredentialFixture(t, filepath.Join(directory, "docker", "config.json"), dockerFixture(caller), 0o600)
		writeCredentialFixture(t, filepath.Join(directory, ".docker", "config.json"), dockerFixture("wrong-home-fallback"), 0o600)
		contexts[i] = invocation.WithProcessState(context.Background(), directory, []string{"HOME=" + directory, "DOCKER_CONFIG=docker"})
	}
	repository, _ := name.NewRepository("nvcr.io/example/cache")
	var workers sync.WaitGroup
	for i, caller := range []string{"alice", "bob"} {
		workers.Go(func() {
			for range 5 {
				resolved, err := authn.Resolve(contexts[i], RequestKeychain{}, repository)
				if err != nil {
					t.Error(err)
					return
				}
				config, err := resolved.Authorization()
				if err != nil || config.Username != caller {
					t.Errorf("caller %s did not receive its own credentials", caller)
				}
			}
		})
	}
	workers.Wait()
	if os.Getenv("DOCKER_CONFIG") != daemonConfig {
		t.Fatal("credential resolution changed process environment")
	}
	ctx := invocation.WithProcessState(context.Background(), root, []string{})
	resolved, err := authn.Resolve(ctx, RequestKeychain{}, repository)
	if err != nil || resolved != authn.Anonymous {
		t.Fatalf("caller without credentials must stay anonymous, error %v", err)
	}
}

func TestRequestKeychainUsesCallerVMStoreBeforeDocker(t *testing.T) {
	root := t.TempDir()
	configDirectory := filepath.Join(root, "xdg")
	if runtime.GOOS == "darwin" {
		configDirectory = filepath.Join(root, "Library", "Application Support")
	}
	store := CredentialStore{Path: filepath.Join(configDirectory, "vm", "registry-auth.json")}
	if err := store.Save(context.Background(), "nvcr.io", Credential{Username: "saved-vm", Secret: "test-password"}); err != nil {
		t.Fatal(err)
	}
	writeCredentialFixture(t, filepath.Join(root, ".docker", "config.json"), dockerFixture("docker"), 0o600)
	ctx := invocation.WithProcessState(context.Background(), root, []string{"HOME=" + root, "XDG_CONFIG_HOME=" + filepath.Join(root, "xdg")})
	repository, _ := name.NewRepository("nvcr.io/example/cache")
	resolved, err := authn.Resolve(ctx, RequestKeychain{}, repository)
	if err != nil {
		t.Fatal(err)
	}
	config, err := resolved.Authorization()
	if err != nil || config.Username != "saved-vm" {
		t.Fatal("caller vm credentials did not take precedence")
	}
}

func TestRequestKeychainRunsHelperWithCallerEnvironmentAndPath(t *testing.T) {
	root := t.TempDir()
	t.Setenv("DAEMON_ONLY", "must-not-inherit")
	writeCredentialFixture(t, filepath.Join(root, "docker", "config.json"), `{"credHelpers":{"nvcr.io":"request-test"}}`, 0o600)
	helper := `#!/bin/sh
[ "$HOME" = "$EXPECTED_HOME" ] || exit 7
[ "$DOCKER_CONFIG" = docker ] || exit 8
[ "$XDG_CONFIG_HOME" = xdg ] || exit 9
[ -z "$DAEMON_ONLY" ] || exit 10
[ "$1" = get ] || exit 11
IFS= read -r registry || :
[ "$registry" = nvcr.io ] || exit 12
printf '{"Username":"<token>","Secret":"test-helper-token"}'
`
	writeCredentialFixture(t, filepath.Join(root, "bin", "docker-credential-request-test"), helper, 0o700)
	ctx := invocation.WithProcessState(context.Background(), root, []string{"HOME=" + root, "EXPECTED_HOME=" + root,
		"DOCKER_CONFIG=docker", "XDG_CONFIG_HOME=xdg", "PATH=/does-not-exist", "PATH=bin"})
	repository, _ := name.NewRepository("nvcr.io/example/cache")
	resolved, err := authn.Resolve(ctx, RequestKeychain{}, repository)
	if err != nil {
		t.Fatal(err)
	}
	config, err := resolved.Authorization()
	if err != nil || config.IdentityToken != "test-helper-token" || config.Password != "" {
		t.Fatal("caller helper identity token was not resolved")
	}
}

func TestRequestKeychainHelperErrorsFailClosedWithoutLeakingOutput(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		body   string
		absent bool
	}{
		{"not-found", "printf 'credentials not found in native keychain'; exit 1", true},
		{"failure", "printf 'test-sensitive-output'; printf 'test-sensitive-error' >&2; exit 1", false},
		{"malformed", "printf 'test-sensitive-output'", false},
		{"incomplete", "printf '{}'", false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			root := t.TempDir()
			writeCredentialFixture(t, filepath.Join(root, "config.json"), `{"credsStore":"request-test","auths":{"nvcr.io":{"username":"must-not-fallback","password":"test-password"}}}`, 0o600)
			writeCredentialFixture(t, filepath.Join(root, "docker-credential-request-test"), "#!/bin/sh\n"+scenario.body+"\n", 0o700)
			ctx := invocation.WithProcessState(context.Background(), root, []string{"DOCKER_CONFIG=" + root, "PATH=" + root})
			repository, _ := name.NewRepository("nvcr.io/example/cache")
			resolved, err := authn.Resolve(ctx, RequestKeychain{}, repository)
			if scenario.absent {
				if err != nil || resolved != authn.Anonymous {
					t.Fatalf("missing helper entry must permit anonymous access: %v", err)
				}
			} else if err == nil || strings.Contains(err.Error(), "test-sensitive") {
				t.Fatal("helper error must fail closed without including helper output")
			}
		})
	}
}

func TestRequestKeychainPodmanAndDockerEnvironment(t *testing.T) {
	root := t.TempDir()
	writeCredentialFixture(t, filepath.Join(root, "runtime", "containers", "auth.json"), dockerFixture("podman"), 0o600)
	repository, _ := name.NewRepository("nvcr.io/example/cache")
	for _, scenario := range []struct {
		username string
		env      []string
	}{
		{"podman", []string{"XDG_RUNTIME_DIR=runtime"}},
		{"podman", []string{"REGISTRY_AUTH_FILE=runtime/containers/auth.json"}},
		{"environment", []string{"XDG_RUNTIME_DIR=runtime", "DOCKER_AUTH_CONFIG=" + dockerFixture("environment")}},
	} {
		ctx := invocation.WithProcessState(context.Background(), root, scenario.env)
		resolved, err := authn.Resolve(ctx, RequestKeychain{}, repository)
		if err != nil {
			t.Fatal(err)
		}
		config, err := resolved.Authorization()
		if err != nil || config.Username != scenario.username {
			t.Errorf("expected credentials from %s", scenario.username)
		}
	}
}

func TestRequestKeychainMalformedConfigDoesNotUseOtherCredentialFiles(t *testing.T) {
	root := t.TempDir()
	writeCredentialFixture(t, filepath.Join(root, "docker", "config.json"), `{"auths": "test-sensitive-output"}`, 0o600)
	writeCredentialFixture(t, filepath.Join(root, "podman.json"), dockerFixture("must-not-fallback"), 0o600)
	ctx := invocation.WithProcessState(context.Background(), root, []string{"DOCKER_CONFIG=docker", "REGISTRY_AUTH_FILE=podman.json"})
	repository, _ := name.NewRepository("nvcr.io/example/cache")
	_, err := authn.Resolve(ctx, RequestKeychain{}, repository)
	if err == nil || strings.Contains(err.Error(), "test-sensitive") {
		t.Fatal("malformed credentials must fail closed without including file contents")
	}
}
