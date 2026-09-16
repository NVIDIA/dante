// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	_ "embed"
	"fmt"
	"path/filepath"
	"strconv"
	"time"
)

//go:embed assets/helm-download-retry.sh
var prerequisiteHelmDownloadRetry string

func normalizePrerequisiteDownloads(req *PrerequisitesRequest) error {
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
	return fmt.Sprintf(`set -euo pipefail
[ -f %s ] || { echo %s >&2; exit 1; }
dante_helm_retry_dir="$(mktemp -d "${TMPDIR:-/tmp}/dante-nico-helm.XXXXXXXX")"
trap 'rm -rf -- "${dante_helm_retry_dir}"' EXIT
dante_real_helm="$(command -v "${HELMFILE_HELM_BINARY:-helm}")"
export DANTE_NICO_HELM_BINARY="$(cd -- "$(dirname -- "${dante_real_helm}")" && pwd)/$(basename -- "${dante_real_helm}")"
export DANTE_NICO_HELM_DOWNLOAD_ATTEMPTS=%d
export DANTE_NICO_HELM_DOWNLOAD_DELAY=%s
export DANTE_NICO_HELM_RETRY_DIR="${dante_helm_retry_dir}"
cat >"${dante_helm_retry_dir}/helm" <<'DANTE_HELM_DOWNLOAD_RETRY'
%s
DANTE_HELM_DOWNLOAD_RETRY
chmod 0700 "${dante_helm_retry_dir}/helm"
export HELMFILE_HELM_BINARY="${dante_helm_retry_dir}/helm"
cd %s
bash %s
`, shellQuote(installer), shellQuote("NICo prerequisites installer not found: "+installer),
		req.ChartDownloadAttempts, shellQuote(strconv.FormatFloat(req.ChartDownloadRetryDelay.Seconds(), 'f', -1, 64)),
		prerequisiteHelmDownloadRetry, shellQuote(filepath.ToSlash(filepath.Dir(installer))), shellJoin(args))
}
