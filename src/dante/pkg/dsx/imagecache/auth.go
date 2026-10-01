// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package imagecache

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

const registryKeyVariable = "DANTE_DSX_NGC_KEY"

// The runner transports the environment separately over SSH stdin. This script
// contains no credential value, and Docker receives the key only on stdin.
const registryLoginScript = `set +x
set -eu
dante_registry_key="${DANTE_DSX_NGC_KEY:?}"
export -n dante_registry_key
unset DANTE_DSX_NGC_KEY DSX_NVCR_KEY NGC_CLI_API_KEY NGC_PERSONAL_API_KEY DANTE_NGC_API_KEY
if printf '%s\n' "${dante_registry_key}" | docker login nvcr.io --username '$oauthtoken' --password-stdin >/dev/null 2>&1; then
 unset dante_registry_key
else
 unset dante_registry_key
 exit 1
fi
`

func configuredRegistryKey(config cachetypes.Config) (string, error) {
	if !config.Enabled() || !config.UsesNVCR() {
		return "", nil
	}
	key := strings.TrimSpace(config.NGCAPIKey)
	if strings.ContainsAny(key, "\x00\r\n") {
		return "", fmt.Errorf("ngc.api_key must be a single-line NGC key")
	}
	return key, nil
}

func recordRegistryLogin(target string) error {
	return danteexec.RecordActionEvent("authenticate DSX image registry", map[string]any{
		"registry": "nvcr.io", "target": target,
	})
}

// AuthenticateLocal uses the workflow's ngc.api_key before NVCR operations.
// An empty key preserves preconfigured Docker authentication. Inventory callers
// must not call this helper; dry-run callers only record a credential-free event.
func AuthenticateLocal(config cachetypes.Config) error {
	key, err := configuredRegistryKey(config)
	if err != nil || key == "" {
		return err
	}
	if danteexec.DefaultExecMode == "dry-run" {
		return recordRegistryLogin("local builder")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, "docker", "login", "nvcr.io", "--username", "$oauthtoken", "--password-stdin")
	command.Stdin = strings.NewReader(key + "\n")
	command.Stdout, command.Stderr = io.Discard, io.Discard
	command.Env = registryLoginEnvironment(os.Environ())
	if err := command.Run(); err != nil {
		return fmt.Errorf("NVCR authentication failed on the local builder; check ngc.api_key and registry access: %w", err)
	}
	return nil
}

// AuthenticateRemote requires a runner that transports env over SSH stdin, such
// as ssh.RunScriptStreamingWithEnv. The key is never placed in a script, command
// argument, or generated asset. Docker stores credentials in its normal config
// or credential helper on the selected builder account.
func AuthenticateRemote(config cachetypes.Config, run func(string, map[string]string) error) error {
	key, err := configuredRegistryKey(config)
	if err != nil || key == "" {
		return err
	}
	if danteexec.DefaultExecMode == "dry-run" {
		return recordRegistryLogin("remote builder")
	}
	if run == nil {
		return fmt.Errorf("NVCR authentication requires a remote script runner")
	}
	if err := run(registryLoginScript, map[string]string{registryKeyVariable: key}); err != nil {
		// A transport adapter's error may contain captured output. Never return
		// that output from a credential-bearing operation.
		return fmt.Errorf("NVCR authentication failed on the remote builder; check ngc.api_key and registry access")
	}
	return nil
}

func registryLoginEnvironment(environment []string) []string {
	filtered := make([]string, 0, len(environment))
	for _, value := range environment {
		name, _, _ := strings.Cut(value, "=")
		switch name {
		case registryKeyVariable, "DSX_NVCR_KEY", "NGC_CLI_API_KEY", "NGC_PERSONAL_API_KEY", "DANTE_NGC_API_KEY":
			continue
		}
		filtered = append(filtered, value)
	}
	return filtered
}
