// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package ocicopy

import (
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecache"
	"github.com/nvidia/dante/src/dante/pkg/dsx/ocicopy/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var sourcePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]+@sha256:[0-9a-f]{64}$`)
var destinationPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]+:[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
var missingPattern = regexp.MustCompile(`(?i)(manifest_unknown|manifest unknown|name_unknown|: not found\s*$)`)

// Pull copies immutable OCI manifests and their blobs, without a build fallback.
func Pull(config types.Config) (types.Result, error) {
	result := types.Result{}
	if len(config.Artifacts) == 0 {
		return result, fmt.Errorf("artifacts must not be empty")
	}
	seen := map[string]bool{}
	for _, item := range config.Artifacts {
		if !sourcePattern.MatchString(item.Source) || !destinationPattern.MatchString(item.Destination) || strings.Contains(item.Source, "://") || strings.Contains(item.Destination, "://") || seen[item.Destination] {
			return result, fmt.Errorf("artifacts require digest-pinned sources and unique tagged destinations")
		}
		seen[item.Destination] = true
	}
	if danteexec.DefaultExecMode == "dry-run" {
		return result, danteexec.RecordActionEvent("copy published OCI artifacts", map[string]any{"artifacts": config.Artifacts, "destination_tls": config.DestinationTLS == nil || *config.DestinationTLS})
	}
	if err := imagecache.AuthenticateLocal(config.ImageRegistry); err != nil {
		return result, err
	}
	authDir := os.Getenv("DOCKER_CONFIG")
	if authDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return result, err
		}
		authDir = filepath.Join(home, ".docker")
	}
	auth := filepath.Join(authDir, "config.json")
	_, authErr := os.Stat(auth)
	insecure := config.DestinationTLS != nil && !*config.DestinationTLS
	for _, item := range config.Artifacts {
		expected := strings.Split(item.Source, "@")[1]
		resolve := []string{"resolve", item.Destination}
		if insecure {
			resolve = append(resolve, "--plain-http")
		}
		if authErr == nil {
			resolve = append(resolve, "--registry-config", auth)
		}
		out, err := danteexec.Command("oras", resolve...).CombinedOutput()
		if err == nil {
			if strings.TrimSpace(string(out)) != expected {
				return result, fmt.Errorf("refusing to replace different artifact at %s", item.Destination)
			}
		} else {
			if !missingPattern.Match(out) {
				return result, fmt.Errorf("inspect %s: %w: %s", item.Destination, err, out)
			}
			args := []string{"cp", item.Source, item.Destination}
			if insecure {
				args = append(args, "--to-plain-http")
			}
			if authErr == nil {
				args = append(args, "--from-registry-config", auth, "--to-registry-config", auth)
			}
			cmd := danteexec.Command("oras", args...)
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			if err := cmd.Run(); err != nil {
				return result, fmt.Errorf("copy %s: %w", item.Destination, err)
			}
			out, err = danteexec.Command("oras", resolve...).CombinedOutput()
			if err != nil || strings.TrimSpace(string(out)) != expected {
				return result, fmt.Errorf("copied artifact digest verification failed for %s: %s", item.Destination, out)
			}
		}
		result.References = append(result.References, item.Destination)
	}
	result.Complete = true
	return result, nil
}
