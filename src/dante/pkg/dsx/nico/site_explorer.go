// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	_ "embed"
	"strconv"
)

//go:embed assets/set-site-explorer-machine-creation.sh
var persistSiteExplorerMachineCreationScript string

func (c Client) persistSiteExplorerMachineCreation(enabled bool) error {
	return c.runBash("", "NICO_MACHINE_CREATION_ENABLED="+strconv.FormatBool(enabled)+"\n"+persistSiteExplorerMachineCreationScript)
}
