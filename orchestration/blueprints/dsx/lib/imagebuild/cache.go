// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package imagebuild

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	buildtypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagebuild/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecache"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gopkg.in/yaml.v3"
)

func quote(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'" }

func cachedPull(execute commandRunner, image, platform string) (bool, error) {
	_, err := execute("", "bash", "-c", imagecache.ShellHelpers()+"\ndante_pull_cached_image "+quote(image)+" "+quote(platform)+"\n")
	if err == nil {
		return true, nil
	}
	var status interface{ ExitCode() int }
	if errors.As(err, &status) && status.ExitCode() == 3 {
		return false, nil
	}
	return false, fmt.Errorf("pull cached image %s: %w", image, err)
}

func build(client target, execute commandRunner, repo string, options buildtypes.Options, components []Component) (string, error) {
	if !options.ImageRegistry.Enabled() {
		return buildSource(client, execute, repo, options, components, nil)
	}
	if len(components) == 0 {
		return "", fmt.Errorf("no source image components selected")
	}
	platform := options.Platform
	if platform == "" {
		platform = "linux/arm64"
	}
	if platform != "linux/arm64" && platform != "linux/amd64" {
		return "", fmt.Errorf("image_build.platform must be linux/arm64 or linux/amd64")
	}
	options.Platform = platform
	references := make(map[string]string, len(components))
	values := map[string]interface{}{}
	registryHost := ""
	for _, component := range components {
		key := "mono-" + component.Name
		if component.Name == "auth-callout" {
			key = component.Name
		}
		image, err := options.ImageRegistry.Resolve(key, key, sourceTag(options.GitRef))
		if err != nil {
			return "", err
		}
		references[component.Name] = image
		split := strings.LastIndex(image, ":")
		repository, tag := image[:split], image[split+1:]
		imageValues := map[string]interface{}{"repository": repository, "tag": tag, "pullPolicy": "IfNotPresent"}
		if component.Name != "auth-callout" {
			registry, path, _ := strings.Cut(repository, "/")
			if registryHost != "" && registryHost != registry {
				return "", fmt.Errorf("launch layer image overrides must use the same registry host because the chart has one global.registry.server")
			}
			registryHost = registry
			values["global"] = map[string]interface{}{"registry": map[string]interface{}{"server": registry}}
			imageValues["repository"] = path
			if options.PullSecret != "" {
				values["global"].(map[string]interface{})["imagePullSecrets"] = pullSecretValues(options)
			}
		}
		values[component.Key] = map[string]interface{}{"image": imageValues}
		if component.Name == "auth-callout" && options.PullSecret != "" {
			values[component.Key].(map[string]interface{})["imagePullSecrets"] = pullSecretValues(options)
		}
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return "/tmp/dante-cached-images-dry-run.yaml", dante_exec.RecordActionEvent("dsx pull cached images or build and publish", map[string]interface{}{"images": references, "platform": platform, "repository": repo, "git_ref": options.GitRef})
	}
	if err := imagecache.AuthenticateLocal(options.ImageRegistry); err != nil {
		return "", err
	}
	var missing []Component
	for _, component := range components {
		found, err := cachedPull(execute, references[component.Name], platform)
		if err != nil {
			return "", err
		}
		if !found {
			missing = append(missing, component)
		}
	}
	if len(missing) > 0 {
		if _, err := buildSource(client, execute, repo, options, missing, references); err != nil {
			return "", err
		}
	}
	content, err := yaml.Marshal(values)
	if err != nil {
		return "", err
	}
	// Retain only the remote values file, as in the source build path.
	work, err := os.MkdirTemp("", "dante-cached-images-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	valuesPath := "/tmp/" + filepath.Base(work) + ".yaml"
	if err := client.StageFile(valuesPath, content); err != nil {
		return "", err
	}
	return valuesPath, nil
}

func buildCachedStratum(client target, execute commandRunner, options StratumOptions) (string, error) {
	image, err := options.ImageRegistry.Resolve("stratumsim", "stratumsim-arm64", revisionTag(options.Revision))
	if err != nil {
		return "", err
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return image, dante_exec.RecordActionEvent("dsx pull cached StratumSIM or build and publish", map[string]interface{}{"image": image, "repository": options.Repository, "revision": options.Revision})
	}
	if err := imagecache.AuthenticateLocal(options.ImageRegistry); err != nil {
		return "", err
	}
	found, err := cachedPull(execute, image, "linux/arm64")
	if err != nil || found {
		return image, err
	}
	return buildStratumSource(client, execute, options, image)
}

type localTarget struct{}

func authenticateTarget(client target, config cachetypes.Config, sourceRegistry string) error {
	if !config.Enabled() {
		config.Repository = sourceRegistry
	}
	if authenticated, ok := client.(interface {
		AuthenticateImageRegistry(cachetypes.Config) error
	}); ok {
		return authenticated.AuthenticateImageRegistry(config)
	}
	// Local publication must use the stdin-based authentication helper directly;
	// localTarget.RunScript's general environment handling is not a secret channel.
	switch client.(type) {
	case localTarget, *localTarget:
		return imagecache.AuthenticateLocal(config)
	default:
		return imagecache.AuthenticateRemote(config, client.RunScript)
	}
}

func (localTarget) LoadDockerArchive(string) error { return nil } // Already in the runner's Docker daemon.
func (localTarget) StageFile(string, []byte) error { return nil } // Build-only publication does not deploy Helm.
func (localTarget) RunScript(script string, env map[string]string) error {
	cmd := dante_exec.Command("bash", "-c", script)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if len(env) > 0 {
		cmd.Env = os.Environ()
		for k, v := range env {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	return cmd.Run()
}

// Publish pulls existing images and builds/publishes missing components without deploying a chart.
func Publish(repo string, options buildtypes.Options, components []Component) error {
	_, err := build(localTarget{}, run, repo, options, components)
	return err
}

// PublishStratumSim prepares the StratumSIM image without deploying a workload.
func PublishStratumSim(options StratumOptions) (string, error) {
	return buildStratumSim(localTarget{}, run, options)
}

func sourceTag(ref string) string {
	if regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+(?:[A-Za-z0-9_.-]*)$`).MatchString(ref) {
		return ref
	}
	if regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(ref) {
		return ref
	}
	return ""
}
func revisionTag(revision string) string {
	if regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(revision) {
		return revision[:12]
	}
	return sourceTag(revision)
}

// SourceImageTag preserves an upstream release tag or full source commit.
// Unversioned branch names return an empty default so the registry uses 0.0.1.
func SourceImageTag(ref string) string { return sourceTag(ref) }
