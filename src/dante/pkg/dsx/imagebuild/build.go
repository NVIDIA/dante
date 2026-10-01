// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package imagebuild builds DSX application images on the runner and publishes
// them through the deployment target before supplying Helm image overrides.
package imagebuild

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	buildtypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagebuild/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecache"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	nicotypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gopkg.in/yaml.v3"
)

const DefaultRegistry = "nvcr.io/0494871591892252/devtech-core"

type Component struct{ Name, Key string }

// DH also builds the VM components because an existing inventory release may
// already have them enabled. Both DH entry points upgrade that same release.
var DH = []Component{
	{"inventory", "inventory"}, {"baremetal-instance-controller", "baremetalInstanceController"},
	{"shard-allocation", "shardAllocation"}, {"compute-provisioning", "computeProvisioning"},
	{"vpc-shard", "vpcShard"}, {"virtual-instance-controller", "virtualInstanceController"},
	{"vm-image-controller", "vmImageController"}, {"vm-images", "vmImages"}, {"sg-shard", "sgShard"},
}
var CSC = []Component{
	{"settings", "settings"}, {"tenant-mgmt", "tenantMgmt"}, {"vpc", "vpc"}, {"sg", "sg"},
	{"compute-api", "computeApi"}, {"events", "events"}, {"events-monitor", "eventsMonitor"},
}
var Exchange = []Component{{"auth-callout", "auth-callout"}}

type target interface {
	LoadDockerArchive(string) error
	RunScript(string, map[string]string) error
	StageFile(string, []byte) error
}

type commandRunner func(dir, command string, args ...string) (string, error)

func run(dir, command string, args ...string) (string, error) {
	cmd := dante_exec.Command(command, args...)
	cmd.Dir = dir
	cmd.Stderr = os.Stderr
	if !(command == "git" && len(args) > 0 && (args[0] == "rev-parse" || args[0] == "status")) && !(command == "docker" && len(args) > 1 && args[0] == "image" && args[1] == "inspect") {
		cmd.Stdout = os.Stdout
		return "", cmd.Run()
	}
	output, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s failed: %w", command, err)
	}
	return strings.TrimSpace(string(output)), nil
}

// Prepare is a no-op unless enabled. The last Helm values file wins, so source
// image references are applied after user values. Existing chart selection stays
// intact: callers must choose a chart compatible with their source revision.
func Prepare(client nico.Client, enabled *bool, repo string, options buildtypes.Options, components []Component, chart nicotypes.HelmReleaseOverride) (nicotypes.HelmReleaseOverride, error) {
	return prepare(client, run, enabled, repo, options, components, chart)
}

func prepare(client target, execute commandRunner, enabled *bool, repo string, options buildtypes.Options, components []Component, chart nicotypes.HelmReleaseOverride) (nicotypes.HelmReleaseOverride, error) {
	if (enabled == nil || !*enabled) && !options.ImageRegistry.Enabled() {
		return chart, nil
	}
	options, reconcileSecret, err := preparePullSecret(client, options, components, launchLayerNamespaces(components))
	if err != nil {
		return chart, err
	}
	file, err := build(client, execute, repo, options, components)
	if err != nil {
		return chart, err
	}
	if reconcileSecret != nil {
		if err := reconcileSecret(); err != nil {
			return chart, err
		}
	}
	chart.ValuesFiles = append(append([]string(nil), chart.ValuesFiles...), file)
	return chart, nil
}

// PrepareExchange builds auth-callout once and applies its override to both buses.
func PrepareExchange(client nico.Client, enabled *bool, repo string, options buildtypes.Options, releases map[string]nicotypes.HelmReleaseOverride) (map[string]nicotypes.HelmReleaseOverride, error) {
	return prepareExchange(client, run, enabled, repo, options, releases)
}

func prepareExchange(client target, execute commandRunner, enabled *bool, repo string, options buildtypes.Options, releases map[string]nicotypes.HelmReleaseOverride) (map[string]nicotypes.HelmReleaseOverride, error) {
	if (enabled == nil || !*enabled) && !options.ImageRegistry.Enabled() {
		return releases, nil
	}
	options, reconcileSecret, err := preparePullSecret(client, options, Exchange, []string{"event-bus-csc", "event-bus-dh"})
	if err != nil {
		return nil, err
	}
	file, err := build(client, execute, repo, options, Exchange)
	if err != nil {
		return nil, err
	}
	if reconcileSecret != nil {
		if err := reconcileSecret(); err != nil {
			return nil, err
		}
	}
	out := make(map[string]nicotypes.HelmReleaseOverride, len(releases)+2)
	for k, v := range releases {
		out[k] = v
	}
	for _, name := range []string{"nats-event-bus-csc", "nats-event-bus-dh"} {
		v := out[name]
		v.ValuesFiles = append(append([]string(nil), v.ValuesFiles...), file)
		out[name] = v
	}
	return out, nil
}

func validate(repo string, options buildtypes.Options) (buildtypes.Options, error) {
	// Accept GitLab HTTPS, SSH URLs and scp-style SSH URLs, but never
	// credentials in URLs or local paths / Git remote helper commands.
	validRepo := false
	if strings.HasPrefix(repo, "https://") || strings.HasPrefix(repo, "ssh://") {
		u, err := url.Parse(repo)
		if err == nil && u.Hostname() != "" && u.Path != "" && u.RawQuery == "" && u.Fragment == "" {
			validRepo = u.User == nil || (u.Scheme == "ssh" && u.User.Username() == "git" && u.User.String() == "git")
		}
	} else {
		validRepo = regexp.MustCompile(`^git@[A-Za-z0-9.-]+:[A-Za-z0-9_./-]+$`).MatchString(repo)
	}
	if !validRepo {
		return options, fmt.Errorf("gitlab_repo must be an HTTPS or SSH repository URL without embedded credentials")
	}
	if strings.TrimSpace(options.GitRef) == "" || strings.HasPrefix(options.GitRef, "-") || strings.ContainsAny(options.GitRef, "\r\n\x00") {
		return options, fmt.Errorf("image_build.git_ref must specify a branch, tag, or full commit ID")
	}
	if options.Registry == "" {
		options.Registry = DefaultRegistry
	}
	if !regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*(?::[0-9]+)?(?:/[a-z0-9]+(?:[._-][a-z0-9]+)*)+$`).MatchString(options.Registry) {
		return options, fmt.Errorf("image_build.registry must be a registry/namespace without a scheme, tag, or digest")
	}
	if options.Platform == "" {
		options.Platform = "linux/arm64"
	}
	if options.Platform != "linux/arm64" && options.Platform != "linux/amd64" {
		return options, fmt.Errorf("image_build.platform must be linux/arm64 or linux/amd64")
	}
	if options.PullSecret != "" && (len(options.PullSecret) > 253 || !regexp.MustCompile(`^[a-z0-9](?:[-a-z0-9.]*[a-z0-9])?$`).MatchString(options.PullSecret)) {
		return options, fmt.Errorf("image_build.pull_secret must be a Kubernetes secret name")
	}
	return options, nil
}

func buildSource(client target, execute commandRunner, repo string, options buildtypes.Options, components []Component, references map[string]string) (string, error) {
	options, err := validate(repo, options)
	if err != nil {
		return "", err
	}
	if len(components) == 0 {
		return "", fmt.Errorf("no source image components selected")
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		// Do not clone, create temporary files, read archives, contact Docker,
		// transfer bytes, push, or write Helm values during dry-run.
		return "/tmp/dante-source-images-dry-run.yaml", dante_exec.RecordActionEvent("dsx build sync push images", map[string]interface{}{
			"repository": repo, "git_ref": options.GitRef, "registry": options.Registry,
			"platform": options.Platform, "components": components,
		})
	}
	if err := authenticateTarget(client, options.ImageRegistry, options.Registry); err != nil {
		return "", fmt.Errorf("authenticate image publication target: %w", err)
	}
	work, err := os.MkdirTemp("", "dante-source-images-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	source := filepath.Join(work, "source")
	if err := client.RunScript("docker info >/dev/null\n", nil); err != nil {
		return "", fmt.Errorf("target Docker preflight: %w", err)
	}
	if _, err := execute("", "git", "clone", "--no-checkout", "--depth", "1", "--", repo, source); err != nil {
		return "", fmt.Errorf("clone image source: %w", err)
	}
	if _, err := execute(source, "git", "fetch", "--depth", "1", "origin", options.GitRef); err != nil {
		return "", fmt.Errorf("fetch image revision: %w", err)
	}
	if _, err := execute(source, "git", "checkout", "--detach", "FETCH_HEAD"); err != nil {
		return "", fmt.Errorf("checkout image source: %w", err)
	}
	revision, err := execute(source, "git", "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	if !regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`).MatchString(revision) {
		return "", fmt.Errorf("source checkout returned an invalid commit ID")
	}
	// Unique build tags avoid stale node caches when rebuilding the same commit.
	tag := revision + "-" + strings.TrimPrefix(options.Platform, "linux/") + "-" + strings.TrimPrefix(filepath.Base(work), "dante-source-images-")
	// Newer LL revisions assemble daemonless image archives through Buck2.
	// Build the selected targets together so their shared dependency graph is
	// evaluated once; the per-image --out calls below materialize cached results.
	buckPlatform := "root//platforms:default"
	if options.Platform == "linux/arm64" {
		buckPlatform = "root//platforms:linux_arm64"
	}
	buckImages := map[string]bool{}
	buckArgs := []string{"build", "--console=simple", "--target-platforms=" + buckPlatform}
	for _, component := range components {
		if component.Name == "auth-callout" {
			continue
		}
		service := filepath.Join(source, "services", component.Name)
		if _, err := os.Stat(filepath.Join(service, "Dockerfile")); err == nil {
			continue
		}
		contents, err := os.ReadFile(filepath.Join(service, "BUCK"))
		if err == nil && strings.Contains(string(contents), "service_docker_image(") {
			buckImages[component.Name] = true
			buckArgs = append(buckArgs, "//services/"+component.Name+":image")
		}
	}
	if len(buckImages) > 0 {
		if _, err := execute(source, "buck2", "--version"); err != nil {
			return "", fmt.Errorf("source requires Buck2; install the version pinned by scripts/buck2/install-buck2.sh on the runner: %w", err)
		}
		if _, err := execute(source, "bash", "./select_profile", "localhost"); err != nil {
			return "", err
		}
		defer execute(source, "buck2", "kill")
		if _, err := execute(source, "buck2", buckArgs...); err != nil {
			return "", fmt.Errorf("build LL image archives: %w", err)
		}
	}

	values := map[string]interface{}{}
	for _, component := range components {
		imageRepo := options.Registry + "/mono-" + component.Name
		context, dockerfile := source, filepath.Join(source, "services", component.Name, "Dockerfile")
		if component.Name == "auth-callout" {
			imageRepo = options.Registry + "/auth-callout"
			context = filepath.Join(source, "auth-callout")
			dockerfile = filepath.Join(context, "build", "package", "Dockerfile")
		}
		image := imageRepo + ":" + tag
		imageTag := tag
		if ref := references[component.Name]; ref != "" {
			image = ref
			split := strings.LastIndex(ref, ":")
			imageRepo, imageTag = ref[:split], ref[split+1:]
		}
		if _, err := os.Stat(dockerfile); err == nil {
			if _, err := execute("", "docker", "build", "--platform", options.Platform,
				"--build-arg", "GIT_HASH="+revision, "--build-arg", "CICD_IMAGE_TAG="+imageTag,
				"--build-arg", "LABEL_REVISION="+revision, "--build-arg", "LABEL_VERSION="+imageTag,
				"-f", dockerfile, "-t", image, context); err != nil {
				return "", fmt.Errorf("build %s: %w", component.Name, err)
			}
		} else if buckImages[component.Name] {
			archive := filepath.Join(work, component.Name+"-buck.tar.gz")
			if _, err := execute(source, "buck2", "build", "--console=simple", "--target-platforms="+buckPlatform,
				"--out", archive, "//services/"+component.Name+":image"); err != nil {
				return "", fmt.Errorf("Buck2 image %s: %w", component.Name, err)
			}
			if _, err := execute("", "docker", "load", "--input", archive); err != nil {
				return "", err
			}
			if _, err := execute("", "docker", "tag", component.Name+":local", image); err != nil {
				return "", err
			}
			if err := os.Remove(archive); err != nil {
				return "", err
			}
		} else {
			return "", fmt.Errorf("source has neither %s nor a supported //services/%s:image Buck2 target", dockerfile, component.Name)
		}

		arch, err := execute("", "docker", "image", "inspect", "--format", "{{.Os}}/{{.Architecture}}", image)
		if err != nil {
			return "", err
		}
		if arch != options.Platform {
			return "", fmt.Errorf("image %s has platform %s, expected %s", image, arch, options.Platform)
		}
		archive := filepath.Join(work, component.Name+".tar")
		if _, err := execute("", "docker", "save", "--output", archive, image); err != nil {
			return "", err
		}
		if err := client.LoadDockerArchive(archive); err != nil {
			return "", err
		}
		push := "docker push '" + image + "'\n"
		if len(references) > 0 {
			push = imagecache.ShellHelpers() + "\ndante_publish_cached_image " + quote(image) + " " + quote(image) + "\n"
		}
		if err := client.RunScript(push, nil); err != nil {
			return "", fmt.Errorf("push %s from target: %w", image, err)
		}
		if err := os.Remove(archive); err != nil {
			return "", err
		}
		imageValues := map[string]interface{}{"repository": imageRepo, "tag": imageTag, "pullPolicy": "IfNotPresent"}
		if component.Name != "auth-callout" {
			registry, repository, _ := strings.Cut(imageRepo, "/")
			values["global"] = map[string]interface{}{"registry": map[string]interface{}{"server": registry}}
			imageValues["repository"] = repository
			if options.PullSecret != "" {
				values["global"].(map[string]interface{})["imagePullSecrets"] = pullSecretValues(options)
			}
		}
		values[component.Key] = map[string]interface{}{"image": imageValues}
		if component.Name == "auth-callout" && options.PullSecret != "" {
			values[component.Key].(map[string]interface{})["imagePullSecrets"] = pullSecretValues(options)
		}
	}
	content, err := yaml.Marshal(values)
	if err != nil {
		return "", err
	}
	// The unique values file remains on the target for Helm retries and inspection.
	valuesPath := "/tmp/" + filepath.Base(work) + ".yaml"
	if err := client.StageFile(valuesPath, content); err != nil {
		return "", err
	}
	return valuesPath, nil
}
