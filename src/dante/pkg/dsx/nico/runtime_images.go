// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	_ "embed"
	"encoding/json"
	runtimeimagetypes "github.com/nvidia/dante/src/dante/pkg/dsx/runtimeimages/types"
	"strings"
)

//go:embed assets/runtime-images.py
var runtimeImageScript string

func (c Client) WithRuntimeImages(config runtimeimagetypes.Config) Client {
	c.runtimeImages = config
	return c
}

func (c Client) wrapRuntimeImages(script string) (string, error) {
	if err := c.runtimeImages.Validate(); err != nil {
		return "", err
	}
	if !c.runtimeImages.Enabled() || strings.Contains(script, "DANTE_RUNTIME_IMAGE_HELPER_PY") {
		return script, nil
	}
	raw, err := json.Marshal(c.runtimeImages)
	if err != nil {
		return "", err
	}
	return `set +x
set -eu
dante_runtime_original_umask=$(umask)
umask 077
dante_runtime_work=$(mktemp -d "${TMPDIR:-/tmp}/dante-runtime-images.XXXXXXXX")
trap 'rm -rf -- "$dante_runtime_work"' EXIT
trap 'exit 1' HUP INT TERM
export DANTE_RUNTIME_IMAGE_WORK="$dante_runtime_work"
export DANTE_RUNTIME_IMAGE_CONFIG=` + shellQuote(string(raw)) + `
export DANTE_RUNTIME_IMAGE_HELPER="$dante_runtime_work/runtime-images.py"
export DANTE_RUNTIME_REAL_HELM="$(command -v helm)"
export DANTE_RUNTIME_REAL_KUBECTL="$(command -v kubectl)"
cat > "$DANTE_RUNTIME_IMAGE_HELPER" <<'DANTE_RUNTIME_IMAGE_HELPER_PY'
` + runtimeImageScript + `
DANTE_RUNTIME_IMAGE_HELPER_PY
mkdir "$dante_runtime_work/bin"
for dante_runtime_tool in helm kubectl; do
  printf '#!/bin/sh\nexec python3 "$DANTE_RUNTIME_IMAGE_HELPER" %s "$@"\n' "$dante_runtime_tool" > "$dante_runtime_work/bin/$dante_runtime_tool"
  chmod 700 "$dante_runtime_work/bin/$dante_runtime_tool"
done
cat > "$dante_runtime_work/render" <<'DANTE_RUNTIME_IMAGE_RENDER'
#!/bin/sh
exec python3 "$DANTE_RUNTIME_IMAGE_HELPER" render
DANTE_RUNTIME_IMAGE_RENDER
chmod 700 "$dante_runtime_work/render"
export PATH="$dante_runtime_work/bin:$PATH"
export HELMFILE_HELM_BINARY="$dante_runtime_work/bin/helm"
umask "$dante_runtime_original_umask"
(
` + script + `
)
`, nil
}
