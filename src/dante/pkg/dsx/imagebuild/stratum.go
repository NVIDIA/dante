// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package imagebuild

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	buildtypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagebuild/types"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

// StratumOptions selects the source revision and publication destination for
// a locally-built StratumSIM image.
type StratumOptions = buildtypes.StratumOptions

var stratumRevisionPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

func validateStratum(options StratumOptions) (StratumOptions, error) {
	validRepo := false
	if strings.HasPrefix(options.Repository, "https://") || strings.HasPrefix(options.Repository, "ssh://") {
		u, err := url.Parse(options.Repository)
		if err == nil && u.Hostname() != "" && u.Path != "" && u.RawQuery == "" && u.Fragment == "" {
			validRepo = u.User == nil || (u.Scheme == "ssh" && u.User.Username() == "git" && u.User.String() == "git")
		}
	} else {
		validRepo = regexp.MustCompile(`^git@[A-Za-z0-9.-]+:[A-Za-z0-9_./-]+$`).MatchString(options.Repository)
	}
	if !validRepo {
		return options, fmt.Errorf("stratum.repository must be a GitLab or GitHub HTTPS or SSH repository URL without embedded credentials")
	}
	if !stratumRevisionPattern.MatchString(options.Revision) {
		return options, fmt.Errorf("stratum.revision must be a full 40-character immutable commit ID")
	}
	if options.Registry == "" {
		options.Registry = DefaultRegistry
	}
	if !regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*(?::[0-9]+)?(?:/[a-z0-9]+(?:[._-][a-z0-9]+)*)+$`).MatchString(options.Registry) {
		return options, fmt.Errorf("stratum.registry must be a registry/namespace without a scheme, tag, or digest")
	}
	return options, nil
}

// PrepareStratumSim builds and publishes a StratumSIM image when enabled, or
// is a no-op otherwise.
func PrepareStratumSim(client target, enabled *bool, options StratumOptions) (string, error) {
	if enabled == nil || !*enabled {
		return "", nil
	}
	return buildStratumSim(client, run, options)
}

// buildStratumSim clones Stratum at a pinned revision on the runner, builds it
// natively (arm64, no emulation) inside Stratum's own published
// stratumsim-rust-builder toolchain image, so the runner itself never needs
// Bazel, mold, or a Rust toolchain installed directly. It loads the resulting
// StratumSIM OCI image into the runner's local Docker daemon through Bazel's
// runnable oci_load target (mounting the runner's Docker socket into the
// toolchain container so that load reaches the runner's own daemon), then
// publishes the image through the deployment target the same way
// imagebuild.Prepare does: docker save on the runner, stream into the
// target's Docker daemon, and push from there.
func buildStratumSim(client target, execute commandRunner, options StratumOptions) (string, error) {
	options, err := validateStratum(options)
	if err != nil {
		return "", err
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return "", dante_exec.RecordActionEvent("dsx build sync push stratumsim image", map[string]interface{}{
			"repository": options.Repository, "revision": options.Revision, "registry": options.Registry,
		})
	}
	work, err := os.MkdirTemp("", "dante-stratumsim-build-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	source := filepath.Join(work, "source")
	if err := client.RunScript("docker info >/dev/null\n", nil); err != nil {
		return "", fmt.Errorf("target Docker preflight: %w", err)
	}
	if _, err := execute("", "docker", "info"); err != nil {
		return "", fmt.Errorf("runner Docker preflight: %w", err)
	}
	if _, err := execute("", "git", "clone", "--no-checkout", "--depth", "1", "--", options.Repository, source); err != nil {
		return "", fmt.Errorf("clone Stratum source: %w", err)
	}
	if _, err := execute(source, "git", "fetch", "--depth", "1", "origin", options.Revision); err != nil {
		return "", fmt.Errorf("fetch Stratum revision: %w", err)
	}
	if _, err := execute(source, "git", "checkout", "--detach", "FETCH_HEAD"); err != nil {
		return "", fmt.Errorf("checkout Stratum source: %w", err)
	}
	revision, err := execute(source, "git", "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	if revision != options.Revision {
		return "", fmt.Errorf("Stratum checkout resolved to %s, expected %s", revision, options.Revision)
	}
	builderImage := "stratumsim-rust-builder:" + revision[:12]
	if _, err := execute(source, "docker", "build", "-t", builderImage, "-f", "Dockerfile.stratumsim-rust-builder", "."); err != nil {
		return "", fmt.Errorf("build stratumsim-rust-builder toolchain image: %w", err)
	}
	if _, err := execute(source, "docker", "run", "--rm",
		"-v", source+":/workspace", "-v", "/var/run/docker.sock:/var/run/docker.sock",
		"-w", "/workspace", builderImage,
		"bazel", "run", "//bazel/images:stratumsim_image_load_linux_arm64"); err != nil {
		return "", fmt.Errorf("build StratumSIM image: %w", err)
	}
	image := strings.TrimRight(options.Registry, "/") + "/stratumsim:" + revision[:12]
	if _, err := execute("", "docker", "tag", "stratumsim-arm64:latest", image); err != nil {
		return "", err
	}
	arch, err := execute("", "docker", "image", "inspect", "--format", "{{.Os}}/{{.Architecture}}", image)
	if err != nil {
		return "", err
	}
	if arch != "linux/arm64" {
		return "", fmt.Errorf("image %s has platform %s, expected linux/arm64", image, arch)
	}
	archive := filepath.Join(work, "stratumsim.tar")
	if _, err := execute("", "docker", "save", "--output", archive, image); err != nil {
		return "", err
	}
	if err := client.LoadDockerArchive(archive); err != nil {
		return "", err
	}
	if err := client.RunScript("docker push '"+image+"'\n", nil); err != nil {
		return "", fmt.Errorf("push %s from target: %w", image, err)
	}
	if err := os.Remove(archive); err != nil {
		return "", err
	}
	return image, nil
}
