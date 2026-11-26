// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed assets/helm-download-retry.sh
var prerequisiteHelmDownloadRetry string

func normalizePrerequisiteDownloads(req *PrerequisitesRequest) error {
	allowed := map[string]bool{"metallb": true, "postgres-operator": true, "cert-manager": true, "vault": true, "external-secrets": true, "argo-cd": true, "kamaji": true, "maintenance-operator": true, "node-feature-discovery": true, "nico-prereqs": true}
	for release, selected := range req.Releases {
		if !allowed[release] {
			return fmt.Errorf("unsupported NICo prerequisite release %q", release)
		}
		seen := map[string]bool{}
		for _, file := range selected.ValuesFiles {
			if !path.IsAbs(file) || path.Clean(file) != file || strings.ContainsAny(file, "\x00\r\n") || seen[file] {
				return fmt.Errorf("NICo prerequisite %s values_files requires unique clean absolute target paths", release)
			}
			seen[file] = true
		}
	}
	if req.ChartDownloadAttempts == 0 {
		req.ChartDownloadAttempts = 3
	}
	if req.ChartDownloadRetryDelay == 0 {
		req.ChartDownloadRetryDelay = 5 * time.Second
	}
	if req.ChartDownloadAttempts < 1 || req.ChartDownloadRetryDelay < 0 {
		return fmt.Errorf("NICo chart download attempts and retry delay must be positive")
	}
	return nil
}

func prerequisiteInstallerScript(installer string, args []string, req PrerequisitesRequest) string {
	// Only strings and string slices are serialized; this cannot fail.
	releases, _ := json.Marshal(req.Releases)
	var valuesPreflight strings.Builder
	var releaseNames []string
	for name := range req.Releases {
		releaseNames = append(releaseNames, name)
	}
	sort.Strings(releaseNames)
	for _, name := range releaseNames {
		for _, file := range req.Releases[name].ValuesFiles {
			fmt.Fprintf(&valuesPreflight, "[ -f %s ] && [ -r %s ] || { echo %s >&2; exit 1; }\n", shellQuote(file), shellQuote(file), shellQuote("NICo prerequisite values file missing or unreadable: "+file))
		}
	}
	return fmt.Sprintf(`set -euo pipefail
[ -f %s ] || { echo %s >&2; exit 1; }
%s
dante_helm_retry_dir="$(mktemp -d "${TMPDIR:-/tmp}/dante-nico-helm.XXXXXXXX")"
trap 'rm -rf -- "${dante_helm_retry_dir}"' EXIT
dante_real_helm="$(command -v "${HELMFILE_HELM_BINARY:-helm}")"
export DANTE_NICO_HELM_BINARY="$(cd -- "$(dirname -- "${dante_real_helm}")" && pwd)/$(basename -- "${dante_real_helm}")"
export DANTE_NICO_HELM_DOWNLOAD_ATTEMPTS=%d
export DANTE_NICO_HELM_DOWNLOAD_DELAY=%s
export DANTE_NICO_HELM_RETRY_DIR="${dante_helm_retry_dir}"
export DANTE_NICO_HELM_RELEASE_VALUES=%s
cat >"${dante_helm_retry_dir}/helm" <<'DANTE_HELM_DOWNLOAD_RETRY'
%s
DANTE_HELM_DOWNLOAD_RETRY
chmod 0700 "${dante_helm_retry_dir}/helm"
export HELMFILE_HELM_BINARY="${dante_helm_retry_dir}/helm"
cd %s
bash %s
`, shellQuote(installer), shellQuote("NICo prerequisites installer not found: "+installer), valuesPreflight.String(),
		req.ChartDownloadAttempts, shellQuote(strconv.FormatFloat(req.ChartDownloadRetryDelay.Seconds(), 'f', -1, 64)),
		shellQuote(string(releases)), prerequisiteHelmDownloadRetry, shellQuote(filepath.ToSlash(filepath.Dir(installer))), shellJoin(args))
}
