// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package image

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/nvidia/dante/src/vm/internal/buildinput"
	"github.com/nvidia/dante/src/vm/internal/domain"
	"github.com/nvidia/dante/src/vm/internal/invocation"
)

// RegistryCache restores verified immutable image chains. A false hit is only
// an absent remote tag; authentication, transport and validation failures fail.
type RegistryCache interface {
	Restore(context.Context, name.Tag, buildinput.Metadata, string) (domain.Image, bool, error)
	Publish(context.Context, name.Tag, domain.Image) error
}

type cacheIdentityBuilder interface {
	CacheIdentity(context.Context, string) (string, error)
}

func inheritedBuildArguments(ctx context.Context, explicit map[string]string) map[string]string {
	arguments := make(map[string]string)
	environment, scoped := invocation.Environ(ctx)
	if !scoped {
		environment = os.Environ()
	}
	for _, item := range environment {
		key, value, _ := strings.Cut(item, "=")
		if strings.HasPrefix(key, "PKR_VAR_") {
			arguments[strings.TrimPrefix(key, "PKR_VAR_")] = value
		}
	}
	for key, value := range explicit {
		arguments[key] = value
	}
	return arguments
}

// Packer ignores PKR_VAR values for undeclared variables. Do not let a sibling
// recipe's exported helper paths change this recipe's cache key. Explicit
// arguments retain their existing validation and builder behavior, and alternate
// inspectors without an authoritative variable list keep conservative hashing.
func recipeBuildArguments(arguments, explicit map[string]string, declared []string) map[string]string {
	if declared == nil {
		return arguments
	}
	filtered := make(map[string]string, len(declared)+len(explicit))
	for _, name := range declared {
		if value, ok := arguments[name]; ok {
			filtered[name] = value
		}
	}
	for name, value := range explicit {
		filtered[name] = value
	}
	return filtered
}

func (s ImageService) calculateBuildInputs(ctx context.Context, directory string, arguments map[string]string, recipe domain.ImageRecipe, parent *domain.Image) (buildinput.Metadata, error) {
	arguments = cloneBuildArguments(arguments)
	delete(arguments, "vm_ssh_private_key_file")
	if recipe.SSHIdentity == "instance" {
		delete(arguments, "vm_ssh_authorized_key")
	}
	for _, key := range recipe.CacheIgnoreVariables {
		if !imageBuildArgumentName.MatchString(key) || strings.HasPrefix(key, "vm_") {
			return buildinput.Metadata{}, fmt.Errorf("invalid output-only cache variable %q", key)
		}
		delete(arguments, key)
	}
	sources := []buildinput.Source{{Kind: "file", Root: directory, Path: directory,
		ExcludeDirectories: []string{"output", ".git", ".packer.d", "packer_cache"}, ExcludeFiles: []string{"packer-manifest.json"}}}
	for index, input := range recipe.CacheInputs {
		path := input
		if !filepath.IsAbs(path) {
			path = filepath.Join(directory, input)
		}
		source, err := cacheFileSource(fmt.Sprintf("recipe-input-%d", index), path)
		if err != nil {
			return buildinput.Metadata{}, err
		}
		sources = append(sources, source)
	}
	if err := s.remoteCacheInputs(ctx, directory, recipe.CacheRemoteInputs, arguments, &sources); err != nil {
		return buildinput.Metadata{}, err
	}
	keys := make([]string, 0, len(arguments))
	for key := range arguments {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := arguments[key]
		if value == "" {
			continue
		}
		path := value
		if !filepath.IsAbs(path) {
			path = filepath.Join(directory, path)
		}
		if _, err := os.Stat(path); err == nil {
			source, err := cacheFileSource("argument-"+key, path)
			if err != nil {
				return buildinput.Metadata{}, err
			}
			sources = append(sources, source)
			arguments[key] = "content:" + key
		} else if !os.IsNotExist(err) {
			return buildinput.Metadata{}, fmt.Errorf("inspect build argument %s: %w", key, err)
		}
	}
	arguments["vm_cache_builder"] = "vm.image.builder/v3"
	arguments["vm_cache_host"] = runtime.GOOS + "/" + runtime.GOARCH
	architecture := recipe.Arch
	switch architecture {
	case "arm64":
		architecture = "aarch64"
	case "amd64":
		architecture = "x86_64"
	}
	arguments["vm_cache_arch"] = architecture
	arguments["vm_cache_cpu"] = recipe.CPUModel
	if builder, ok := s.Builder.(cacheIdentityBuilder); ok {
		identity, err := builder.CacheIdentity(ctx, recipe.Arch)
		if err != nil {
			return buildinput.Metadata{}, err
		}
		arguments["vm_cache_toolchain"] = identity
	}
	if (recipe.SSHIdentity == "instance" && recipe.CPUModel == "") || strings.HasPrefix(recipe.CPUModel, "host") || strings.HasPrefix(arguments["vm_cpu_model"], "host") {
		baseline, err := hostCPUBaseline()
		if err != nil {
			return buildinput.Metadata{}, err
		}
		arguments["vm_cache_cpu_baseline"] = baseline
	}
	return buildinput.Calculate(ctx, buildinput.Request{Sources: sources, Arguments: arguments, ParentOutputHash: parentOutputHash(parent)})
}

func cacheFileSource(kind, path string) (buildinput.Source, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return buildinput.Source{}, fmt.Errorf("resolve build input %s: %w", path, err)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return buildinput.Source{}, err
	}
	root := filepath.Dir(resolved)
	if info.IsDir() {
		root = resolved
	}
	return buildinput.Source{Kind: kind, Root: root, Path: resolved,
		ExcludeDirectories: []string{"output", ".git", ".packer.d", "packer_cache"}, ExcludeFiles: []string{"packer-manifest.json"}}, nil
}

func hostCPUBaseline() (string, error) {
	content, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return "", fmt.Errorf("read host CPU baseline for portable image cache: %w", err)
	}
	fields := map[string]bool{}
	for _, line := range strings.Split(string(content), "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		switch key {
		case "vendor_id", "model name", "cpu family", "model", "stepping", "flags", "Features", "CPU implementer", "CPU architecture", "CPU variant", "CPU part", "CPU revision":
			fields[key+":"+strings.Join(strings.Fields(value), " ")] = true
		}
	}
	if len(fields) == 0 {
		return "", fmt.Errorf("host CPU baseline is unavailable")
	}
	values := make([]string, 0, len(fields))
	for field := range fields {
		values = append(values, field)
	}
	sort.Strings(values)
	return strings.Join(values, "\n"), nil
}
