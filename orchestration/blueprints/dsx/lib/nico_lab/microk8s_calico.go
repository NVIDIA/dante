// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	_ "embed"
	"fmt"
)

//go:embed microk8s_calico.py
var microk8sCalicoPython string

func configureMicrok8sCalicoScript(timeout int) string {
	return fmt.Sprintf("sudo_cmd python3 -c %s \"$(command -v microk8s)\" %d\n", shellQuote(microk8sCalicoPython), timeout)
}
