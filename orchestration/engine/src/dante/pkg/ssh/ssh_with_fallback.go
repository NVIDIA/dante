// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ssh

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	types "github.com/nvidia/dante/src/dante/pkg/ssh/types"
)

// ConnectWithFallbackRequest describes an opt-in SSH connection flow that tries
// configured and workspace keys before falling back to password auth.
type ConnectWithFallbackRequest struct {
	Base         types.Config
	IPAddress    string
	Port         int
	User         string
	WorkspaceDir string
}

// ConnectWithFallbackResult identifies the successful SSH authentication path.
type ConnectWithFallbackResult struct {
	Client  Client
	Method  string
	KeyPath string
}

type fallbackAuthCandidate struct {
	method  string
	keyPath string
	config  types.Config
}

var connectWithFallback = Connect

// ConnectWithFallback is an additive SSH API. It does not change Connect's
// behavior; callers explicitly opt in when they want workspace-key discovery
// and password fallback after failed key attempts.
func ConnectWithFallback(req ConnectWithFallbackRequest) (ConnectWithFallbackResult, error) {
	base := req.Base
	if strings.TrimSpace(req.IPAddress) != "" {
		base.IPAddress = req.IPAddress
	}
	if req.Port > 0 {
		base.Port = req.Port
	}
	if strings.TrimSpace(req.User) != "" {
		base.User = req.User
	}

	if dante_exec.DefaultExecMode == "dry-run" {
		if err := dante_exec.RecordActionEvent("ssh connect", map[string]interface{}{
			"host": base.IPAddress,
			"port": base.Port,
			"user": base.User,
		}); err != nil {
			return ConnectWithFallbackResult{}, err
		}
		log.Info("dry-run: would connect over SSH", "host", base.IPAddress, "port", base.Port, "user", base.User)
		return ConnectWithFallbackResult{
			Method: "dry-run",
		}, nil
	}

	var failures []string
	keyCandidates := fallbackKeyAuthCandidates(base, req.WorkspaceDir)
	if len(keyCandidates) == 0 {
		log.Debug("No usable SSH key candidates found; password auth will be tried if configured", "host", base.IPAddress, "user", base.User)
	}

	for _, candidate := range keyCandidates {
		log.Debug("Trying SSH key auth", "host", candidate.config.IPAddress, "user", candidate.config.User, "key_path", candidate.keyPath)
		client, err := connectWithFallback(candidate.config)
		if err == nil {
			log.Debug("SSH key auth succeeded", "host", candidate.config.IPAddress, "user", candidate.config.User, "key_path", candidate.keyPath)
			return ConnectWithFallbackResult{
				Client:  client,
				Method:  candidate.method,
				KeyPath: candidate.keyPath,
			}, nil
		}
		failures = append(failures, fmt.Sprintf("key %s: %v", candidate.keyPath, err))
		log.Debug("SSH key auth failed; password fallback remains available if configured", "host", candidate.config.IPAddress, "user", candidate.config.User, "key_path", candidate.keyPath, "error", err)
	}

	if strings.TrimSpace(base.Password) != "" {
		passwordConfig := base
		passwordConfig.SSHKeyPath = ""
		log.Debug("Trying SSH password auth", "host", passwordConfig.IPAddress, "user", passwordConfig.User)
		client, err := connectWithFallback(passwordConfig)
		if err == nil {
			log.Debug("SSH password auth succeeded", "host", passwordConfig.IPAddress, "user", passwordConfig.User)
			return ConnectWithFallbackResult{
				Client: client,
				Method: "password",
			}, nil
		}
		failures = append(failures, fmt.Sprintf("password: %v", err))
		log.Debug("SSH password auth failed", "host", passwordConfig.IPAddress, "user", passwordConfig.User, "error", err)
	} else {
		log.Debug("SSH password auth is not configured", "host", base.IPAddress, "user", base.User)
		failures = append(failures, "password: not configured")
	}

	if len(failures) == 0 {
		failures = append(failures, "key: not configured", "password: not configured")
	}
	return ConnectWithFallbackResult{}, fmt.Errorf("failed to connect to %s@%s using SSH key or password auth: %s", base.User, base.IPAddress, strings.Join(failures, "; "))
}

func fallbackKeyAuthCandidates(base types.Config, workspaceDir string) []fallbackAuthCandidate {
	candidates := make([]fallbackAuthCandidate, 0)
	seen := map[string]struct{}{}
	addKey := func(path, method string) {
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		expanded, err := expandPath(path)
		if err != nil {
			log.Debug("Skipping SSH key path that could not be expanded", "key_path", path, "error", err)
			return
		}
		if _, ok := seen[expanded]; ok {
			return
		}
		info, err := os.Stat(expanded)
		if err != nil {
			log.Debug("Skipping SSH key path that is not present", "key_path", expanded, "error", err)
			return
		}
		if !info.Mode().IsRegular() {
			log.Debug("Skipping SSH key path that is not a regular file", "key_path", expanded)
			return
		}
		seen[expanded] = struct{}{}
		conf := base
		conf.SSHKeyPath = expanded
		conf.Password = ""
		candidates = append(candidates, fallbackAuthCandidate{
			method:  method,
			keyPath: expanded,
			config:  conf,
		})
	}

	addKey(base.SSHKeyPath, "key")
	for _, path := range workspacePrivateKeyPaths(workspaceDir) {
		addKey(path, "workspace-key")
	}
	return candidates
}

func workspacePrivateKeyPaths(workspaceDir string) []string {
	workspaceDir = strings.TrimSpace(workspaceDir)
	if workspaceDir == "" {
		return nil
	}
	expandedWorkspaceDir, err := expandPath(workspaceDir)
	if err != nil {
		log.Debug("Could not expand workspace SSH key directory", "directory", workspaceDir, "error", err)
		expandedWorkspaceDir = workspaceDir
	}

	keyDir := filepath.Join(expandedWorkspaceDir, ".dante", "ssh")
	entries, err := os.ReadDir(keyDir)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Debug("Could not inspect workspace SSH key directory", "directory", keyDir, "error", err)
		}
		return nil
	}

	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if strings.HasSuffix(entry.Name(), ".pub") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			log.Debug("Could not inspect workspace SSH key candidate", "path", filepath.Join(keyDir, entry.Name()), "error", err)
			continue
		}
		if !info.Mode().IsRegular() {
			continue
		}
		paths = append(paths, filepath.Join(keyDir, entry.Name()))
	}
	sort.Strings(paths)
	return paths
}
