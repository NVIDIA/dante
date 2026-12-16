// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package imagebuild

import (
	"fmt"
	simruntime "github.com/nvidia/dante/src/dante/pkg/dsx/simulatorruntime"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	buildtypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagebuild/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecache"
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
	if (enabled == nil || !*enabled) && !options.ImageRegistry.Enabled() {
		return "", nil
	}
	return buildStratumSim(client, run, options)
}

// buildStratumSim clones Stratum at a pinned revision on the runner, builds it
// natively (arm64, no emulation) inside Stratum's own published
// stratumsim-rust-builder toolchain image, so the runner itself never needs
// Bazel, mold, or a Rust toolchain installed directly. It loads the resulting
// StratumSIM OCI image into the runner's local Docker daemon through Bazel's
// OCI tarball target and the runner's Docker client, then
// publishes the image through the deployment target the same way
// imagebuild.Prepare does: docker save on the runner, stream into the
// target's Docker daemon, and push from there.
func buildStratumSim(client target, execute commandRunner, options StratumOptions) (string, error) {
	if options.ImageRegistry.Enabled() {
		return buildCachedStratum(client, execute, options)
	}
	return buildStratumSource(client, execute, options, "")
}

func buildStratumSource(client target, execute commandRunner, options StratumOptions, destination string) (string, error) {
	options, err := validateStratum(options)
	if err != nil {
		return "", err
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return "", dante_exec.RecordActionEvent("dsx build sync push stratumsim image", map[string]interface{}{
			"repository": options.Repository, "revision": options.Revision, "registry": options.Registry,
		})
	}
	if err := authenticateTarget(client, options.ImageRegistry, options.Registry); err != nil {
		return "", fmt.Errorf("authenticate Stratum image publication target: %w", err)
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
		return "", fmt.Errorf("stratum checkout resolved to %s, expected %s", revision, options.Revision)
	}
	builderImage, err := prepareStratumBuilder(execute, StratumBuilderRequest{SourcePath: source, Revision: revision, Platform: "linux/arm64", ImageRegistry: options.ImageRegistry})
	if err != nil {
		return "", err
	}
	arguments := []string{"run", "--rm", "--platform", "linux/arm64", "--user", "0:0",
		"-v", source + ":/workspace", "-w", "/workspace"}
	arguments, err = stratumSSHAgentArguments(arguments)
	if err != nil {
		return "", err
	}
	buildScript := "set -e\n" + simruntime.BuildSelectionShell + imagecache.BazelPublicRegistryShellHelper() + "\ndante_bazel_with_public_registry_auth bazel --output_user_root=/workspace/.dante-bazel-cache build --config=release //bazel/images:${simulator_product}_image_oci_tarball_linux_arm64\ncp bazel-bin/bazel/images/${simulator_product}_image_load_linux_arm64/tarball.tar /workspace/.dante-stratumsim.tar\n"
	arguments = append(arguments, builderImage, "bash", "-c", stratumBuildUserScript, "dante-stratum-build", strconv.Itoa(os.Getuid()), strconv.Itoa(os.Getgid()), buildScript)
	if _, err := execute(source, "docker", arguments...); err != nil {
		return "", fmt.Errorf("build StratumSIM image: %w", err)
	}
	if _, err := execute(source, "docker", "load", "--input", filepath.Join(source, ".dante-stratumsim.tar")); err != nil {
		return "", fmt.Errorf("load StratumSIM image: %w", err)
	}
	image := strings.TrimRight(options.Registry, "/") + "/stratumsim-arm64:" + revision[:12]
	if destination != "" {
		image = destination
	}
	product := "stratumsim"
	if _, err := os.Stat(filepath.Join(source, "crates/infrasim/Cargo.toml")); err == nil {
		product = "infrasim"
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("inspect simulator source layout: %w", err)
	}
	if _, err := execute("", "docker", "tag", product+"-arm64:latest", image); err != nil {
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

// The host UID can differ from the upstream compiler's UID 10001. Provision a
// matching passwd entry for SSH, then build as that user so generated files can
// be cleaned up by the host. runuser selects the account's normal environment.
const stratumBuildUserScript = `set -e
dante_build_uid=$1
dante_build_gid=$2
if ! getent group "${dante_build_gid}" >/dev/null; then
  groupadd --gid "${dante_build_gid}" dante-source-build
fi
if ! getent passwd "${dante_build_uid}" >/dev/null; then
  useradd --uid "${dante_build_uid}" --gid "${dante_build_gid}" --no-create-home --home-dir /tmp --shell /bin/bash dante-source-build
fi
dante_build_user="$(getent passwd "${dante_build_uid}" | cut -d: -f1)"
dante_build_group="$(getent group "${dante_build_gid}" | cut -d: -f1)"
exec runuser -u "${dante_build_user}" -g "${dante_build_group}" -- bash -c "$3"
`

func stratumSSHAgentArguments(arguments []string) ([]string, error) {
	// Forward the caller's agent when available; never copy private keys into a
	// build context or image. Public-source forks need no agent.
	socket := os.Getenv("SSH_AUTH_SOCK")
	if socket == "" {
		return arguments, nil
	}
	info, err := os.Stat(socket)
	if err != nil || info.Mode()&os.ModeSocket == 0 {
		return nil, fmt.Errorf("SSH_AUTH_SOCK must refer to an accessible SSH agent socket for Stratum source builds")
	}
	arguments = append(arguments, "-v", socket+":/run/dante-source-ssh-agent", "-e", "SSH_AUTH_SOCK=/run/dante-source-ssh-agent",
		"-e", "GIT_CONFIG_COUNT=1", "-e", "GIT_CONFIG_KEY_0=url.ssh://git@gitlab-master.nvidia.com:12051/.insteadOf", "-e", "GIT_CONFIG_VALUE_0=https://gitlab-master.nvidia.com/")
	hosts := ""
	if directory, err := os.UserHomeDir(); err == nil {
		candidate := filepath.Join(directory, ".ssh", "known_hosts")
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
			hosts = candidate
		}
	}
	if hosts != "" {
		arguments = append(arguments, "-v", hosts+":/run/dante-source-known-hosts:ro", "-e", "GIT_SSH_COMMAND=ssh -o BatchMode=yes -o StrictHostKeyChecking=yes -o UserKnownHostsFile=/run/dante-source-known-hosts")
	} else {
		arguments = append(arguments, "-e", "GIT_SSH_COMMAND=ssh -o BatchMode=yes -o StrictHostKeyChecking=accept-new -o UserKnownHostsFile=/workspace/.dante-known-hosts")
	}
	return arguments, nil
}
