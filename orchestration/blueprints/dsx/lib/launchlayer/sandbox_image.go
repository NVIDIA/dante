// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	launchtypes "github.com/nvidia/dante/src/dante/pkg/dsx/launchlayer/types"
)

//go:embed scripts/sandbox_image.py
var sandboxImageProgram string

func sandboxImageEnabled(c launchtypes.SandboxImage) bool {
	return c != (launchtypes.SandboxImage{})
}

func validateSandboxImage(c launchtypes.SandboxImage) error {
	if !sandboxImageEnabled(c) {
		return nil
	}
	if c.ClusterNodeProfile == "" || strings.ContainsAny(c.ClusterNodeProfile, "\x00\r\n") {
		return fmt.Errorf("sandbox_image requires a selected cluster_node_profile")
	}
	if c.Architecture != "arm64" && c.Architecture != "amd64" {
		return fmt.Errorf("sandbox_image.architecture must be arm64 or amd64")
	}
	if !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(c.ArchiveSHA256) {
		return fmt.Errorf("sandbox_image.archive_sha256 must be the full lowercase SHA-256")
	}
	image := regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*(?::[0-9]+)?(?:/[a-z0-9]+(?:[._-]+[a-z0-9]+)*)+(?::[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}|@sha256:[a-f0-9]{64})$`)
	if !image.MatchString(c.Image) {
		return fmt.Errorf("sandbox_image.image must be a full registry image with an explicit tag or SHA-256 digest")
	}
	u, err := url.Parse(c.ArchiveURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(c.ArchiveURL, "\x00\r\n") {
		return fmt.Errorf("sandbox_image.archive_url must be an HTTP(S) URL without credentials, query or fragment")
	}
	return nil
}

func sandboxImageScript(c launchtypes.SandboxImage, verify bool) string {
	data, _ := json.Marshal(c)
	argument := base64.StdEncoding.EncodeToString(data)
	runner := "sandbox_python=(python3)\n[ \"$(id -u)\" -eq 0 ] || sandbox_python=(sudo -n python3)\n"
	if verify {
		runner = "sandbox_python=(python3)\n"
	}
	suffix := ""
	if verify {
		suffix = " --verify-only"
	}
	return "\n# Dante verified OCI sandbox preload; no registry credentials.\nset -euo pipefail\n" + runner + "\"${sandbox_python[@]}\" - '" + argument + "'" + suffix + " <<'DANTE_SANDBOX_IMAGE_PY'\n" + sandboxImageProgram + "\nDANTE_SANDBOX_IMAGE_PY\nunset sandbox_python\n"
}

// settingsPatchWithSandbox changes only the selected profile's pre-join script.
// It starts from the original bundled payload each time, so retries do not append
// duplicate imports and an empty selection preserves historical bytes exactly.
func settingsPatchWithSandbox(patch []byte, c launchtypes.SandboxImage) ([]byte, error) {
	if err := validateSandboxImage(c); err != nil {
		return nil, err
	}
	if !sandboxImageEnabled(c) {
		return patch, nil
	}
	var document map[string]any
	if err := json.Unmarshal(patch, &document); err != nil {
		return nil, err
	}
	profiles, _ := document["cluster_node_profiles"].(map[string]any)
	selected, ok := profiles[c.ClusterNodeProfile].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("sandbox_image cluster-node profile %q does not exist", c.ClusterNodeProfile)
	}
	previous, ok := selected["pre_join_script"].(string)
	if !ok || strings.TrimSpace(previous) == "" {
		return nil, fmt.Errorf("sandbox_image profile has no pre-join readiness script")
	}
	selected["pre_join_script"] = previous + sandboxImageScript(c, false)
	return json.Marshal(document)
}
