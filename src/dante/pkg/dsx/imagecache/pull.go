// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package imagecache

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

// PullImages never invokes a builder. Every image must exist for its requested
// platform before it can be staged or used as an extracted VM-build input.
func PullImages(config cachetypes.PullConfig) (cachetypes.PullResult, error) {
	result := cachetypes.PullResult{Extracted: map[string]string{}}
	seen := map[string]bool{}
	for _, image := range config.Images {
		if !regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`).MatchString(image.Name) || image.Name == "." || image.Name == ".." || seen[image.Name] {
			return result, fmt.Errorf("invalid or duplicate image name %q", image.Name)
		}
		seen[image.Name] = true
		if !validPullReference(image.Source) {
			return result, fmt.Errorf("invalid published reference %q", image.Source)
		}
		if image.Destination != "" {
			if !validPullReference(image.Destination) || strings.Contains(image.Destination, "@") {
				return result, fmt.Errorf("destination must be a tagged registry reference")
			}
		}
		if image.Platform != "linux/arm64" && image.Platform != "linux/amd64" {
			return result, fmt.Errorf("image %s requires linux/arm64 or linux/amd64", image.Name)
		}
		if image.ExtractPath != "" {
			if !filepath.IsAbs(image.ExtractPath) || filepath.Clean(image.ExtractPath) != image.ExtractPath || image.ExtractPath == "/" {
				return result, fmt.Errorf("extract_path must be an absolute container directory other than root")
			}
			if !filepath.IsAbs(config.WorkingDirectory) || filepath.Clean(config.WorkingDirectory) != config.WorkingDirectory || len(strings.Split(strings.Trim(config.WorkingDirectory, "/"), "/")) < 3 {
				return result, fmt.Errorf("extraction requires a dedicated absolute working_directory")
			}
		}
	}
	if len(config.Images) == 0 {
		return result, fmt.Errorf("images must not be empty")
	}
	if danteexec.DefaultExecMode == "dry-run" {
		return result, danteexec.RecordActionEvent("pull DSX containers without build fallback", map[string]any{"images": config.Images, "working_directory": config.WorkingDirectory})
	}
	if err := AuthenticateLocal(config.ImageRegistry); err != nil {
		return result, err
	}
	for _, image := range config.Images {
		found, err := Pull(image.Source, image.Platform, image.Destination)
		if err != nil {
			return result, err
		}
		if !found {
			return result, fmt.Errorf("required published container %s is missing; container builds are disabled", image.Source)
		}
		if image.Destination != "" {
			tls := config.DestinationTLS == nil || *config.DestinationTLS
			cmd := danteexec.Command("skopeo", "copy", "--dest-tls-verify="+strconv.FormatBool(tls), "docker-daemon:"+image.Destination, "docker://"+image.Destination)
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			if err = cmd.Run(); err != nil {
				return result, err
			}
		}
		result.References = append(result.References, image.Source)
		if image.ExtractPath != "" {
			output := filepath.Join(config.WorkingDirectory, image.Name)
			script := `set -euo pipefail
output=` + Quote(output) + `
[[ ! -L "$output" ]] || exit 1
mkdir -p "$output"
container=$(docker create --pull=never --platform ` + Quote(image.Platform) + ` ` + Quote(image.Source) + ` /bin/true)
trap 'docker rm "$container" >/dev/null' EXIT
docker cp "$container":` + Quote(image.ExtractPath+"/.") + ` "$output/"
`
			cmd := danteexec.Command("bash", "-c", script)
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			if err = cmd.Run(); err != nil {
				return result, err
			}
			result.Extracted[image.Name] = output
		}
	}
	result.Complete = true
	return result, nil
}

func validPullReference(ref string) bool {
	return regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]*(?::[A-Za-z0-9_][A-Za-z0-9_.-]*|@sha256:[a-f0-9]{64})$`).MatchString(ref) && !strings.Contains(ref, "://")
}
