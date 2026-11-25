// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ociregistry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/docker/cli/cli/config/configfile"
	dockercredentials "github.com/docker/cli/cli/config/credentials"
	"github.com/docker/cli/cli/config/types"
	helpercredentials "github.com/docker/docker-credential-helpers/credentials"
	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/nvidia/dante/src/vm/internal/invocation"
)

// RequestKeychain resolves credentials from each operation's caller, including
// when a long-lived daemon handles requests with different Docker logins.
type RequestKeychain struct{}

func (RequestKeychain) Resolve(target authn.Resource) (authn.Authenticator, error) {
	return RequestKeychain{}.ResolveContext(context.Background(), target)
}

func (RequestKeychain) ResolveContext(ctx context.Context, target authn.Resource) (authn.Authenticator, error) {
	keychain, err := Keychain(ctx)
	if err != nil {
		return nil, err
	}
	return authn.Resolve(ctx, keychain, target)
}

// Keychain snapshots the caller's environment without modifying daemon state.
// Saved vm credentials take precedence over Docker and Podman credentials.
func Keychain(ctx context.Context) (authn.Keychain, error) {
	environment, scoped := invocation.Environ(ctx)
	if !scoped {
		environment = os.Environ()
	}
	directory, ok := invocation.Directory(ctx)
	if !ok {
		var err error
		directory, err = os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("resolve credential helper working directory: %w", err)
		}
	}
	k := dockerKeychain{environment: environment, directory: directory, ctx: ctx}
	configDirectory := k.getenv("XDG_CONFIG_HOME")
	home := k.getenv("HOME")
	switch runtime.GOOS {
	case "darwin":
		configDirectory = ""
		if home != "" {
			configDirectory = filepath.Join(home, "Library", "Application Support")
		}
	case "windows":
		configDirectory = k.getenv("APPDATA")
	default:
		if configDirectory == "" && home != "" {
			configDirectory = filepath.Join(home, ".config")
		}
	}
	if configDirectory == "" {
		return k, nil // A caller without a home may still use Docker auth or public registries.
	}
	return StoreKeychain{Store: CredentialStore{Path: k.absolute(filepath.Join(configDirectory, "vm", "registry-auth.json"))}, Fallback: k}, nil
}

type dockerKeychain struct {
	environment []string
	directory   string
	ctx         context.Context
}

func (k dockerKeychain) getenv(key string) string {
	for i := len(k.environment) - 1; i >= 0; i-- {
		if value, ok := strings.CutPrefix(k.environment[i], key+"="); ok {
			return value
		}
	}
	return ""
}

func (k dockerKeychain) absolute(path string) string {
	if !filepath.IsAbs(path) {
		return filepath.Join(k.directory, path)
	}
	return path
}

func (k dockerKeychain) Resolve(target authn.Resource) (authn.Authenticator, error) {
	return k.ResolveContext(k.ctx, target)
}

func (k dockerKeychain) ResolveContext(ctx context.Context, target authn.Resource) (authn.Authenticator, error) {
	config, err := k.dockerConfig()
	if err != nil {
		return nil, err
	}
	environmentConfig := configfile.New("")
	if value := k.getenv("DOCKER_AUTH_CONFIG"); value != "" {
		if err := environmentConfig.LoadFromReader(strings.NewReader(value)); err != nil {
			return nil, errors.New("decode caller Docker authentication environment")
		}
	}
	for _, key := range []string{target.String(), target.RegistryStr()} {
		if key == name.DefaultRegistry || key == "docker.io" {
			key = authn.DefaultAuthKey
		}
		credential, _ := dockercredentials.NewFileStore(environmentConfig).Get(key)
		if !hasDockerAuth(credential) {
			helper := config.CredentialHelpers[key]
			if helper == "" {
				helper = config.CredentialsStore
			}
			if helper != "" {
				credential, err = k.helper(ctx, helper, key)
			} else {
				credential, err = dockercredentials.NewFileStore(config).Get(key)
			}
			if err != nil {
				return nil, err
			}
		}
		if hasDockerAuth(credential) {
			return authn.FromConfig(authn.AuthConfig{Username: credential.Username, Password: credential.Password,
				IdentityToken: credential.IdentityToken, RegistryToken: credential.RegistryToken}), nil
		}
	}
	return authn.Anonymous, nil
}

func hasDockerAuth(config types.AuthConfig) bool {
	return config.Username != "" || config.Password != "" || config.IdentityToken != "" || config.RegistryToken != ""
}

func (k dockerKeychain) dockerConfig() (*configfile.ConfigFile, error) {
	var paths []string
	if directory := k.getenv("DOCKER_CONFIG"); directory != "" {
		paths = append(paths, filepath.Join(directory, "config.json"))
	} else if home := k.getenv("HOME"); home != "" {
		paths = append(paths, filepath.Join(home, ".docker", "config.json"))
	}
	if path := k.getenv("REGISTRY_AUTH_FILE"); path != "" {
		paths = append(paths, path)
	}
	if directory := k.getenv("XDG_RUNTIME_DIR"); directory != "" {
		paths = append(paths, filepath.Join(directory, "containers", "auth.json"))
	}
	for _, path := range paths {
		file, err := os.Open(k.absolute(path)) // #nosec G304 -- caller-selected Docker or Podman credential file
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, errors.New("read caller Docker authentication configuration")
		}
		config := configfile.New(path)
		decodeErr := config.LoadFromReader(file)
		closeErr := file.Close()
		if decodeErr != nil || closeErr != nil {
			return nil, errors.New("decode caller Docker authentication configuration")
		}
		return config, nil
	}
	return configfile.New(""), nil
}

func (k dockerKeychain) helper(ctx context.Context, suffix, registry string) (types.AuthConfig, error) {
	if suffix == "" || strings.ContainsAny(suffix, `/\\`) {
		return types.AuthConfig{}, errors.New("invalid Docker credential helper name")
	}
	var executable string
	for _, directory := range filepath.SplitList(k.getenv("PATH")) {
		candidate := k.absolute(filepath.Join(directory, "docker-credential-"+suffix))
		info, err := os.Stat(candidate)
		if err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			executable = candidate
			break
		}
	}
	if executable == "" {
		return types.AuthConfig{}, errors.New("Docker credential helper is unavailable in caller PATH")
	}
	command := exec.CommandContext(ctx, executable, "get") // #nosec G204 -- configured Docker credential helper resolved using the authenticated caller's PATH
	command.Env = append([]string{}, k.environment...)
	command.Dir = k.directory
	command.Stdin = strings.NewReader(registry)
	var output bytes.Buffer
	command.Stdout = &output
	// Helper output can contain secrets. Never attach stdout/stderr to diagnostics.
	if err := command.Run(); err != nil {
		if ctx.Err() != nil {
			return types.AuthConfig{}, ctx.Err()
		}
		if helpercredentials.IsErrCredentialsNotFoundMessage(output.String()) {
			return types.AuthConfig{}, nil
		}
		return types.AuthConfig{}, errors.New("Docker credential helper failed")
	}
	var credential helpercredentials.Credentials
	if err := json.Unmarshal(output.Bytes(), &credential); err != nil {
		return types.AuthConfig{}, errors.New("Docker credential helper returned invalid credentials")
	}
	if credential.Username == "" || credential.Secret == "" {
		return types.AuthConfig{}, errors.New("Docker credential helper returned incomplete credentials")
	}
	if credential.Username == "<token>" {
		return types.AuthConfig{IdentityToken: credential.Secret}, nil
	}
	return types.AuthConfig{Username: credential.Username, Password: credential.Secret}, nil
}
