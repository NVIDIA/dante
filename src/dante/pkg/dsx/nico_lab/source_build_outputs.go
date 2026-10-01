// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	_ "embed"
	"encoding/base64"
	"fmt"
)

//go:embed assets/pxe/validate-build-outputs.py
var sourceBuildOutputValidator string

func sourceBuildOutputValidationScript() string {
	return fmt.Sprintf(`if [ -n "${checkout_status}" ]; then
    checkout_status="$(printf '%%s' %s | base64 -d | python3 - "${source_path}" "${checkout_status}")"
  fi`, shellQuote(base64.StdEncoding.EncodeToString([]byte(sourceBuildOutputValidator))))
}
