// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_stratum_sim

import stratumsim "github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/types"

type Config struct {
	Skip                 *bool  `yaml:"skip" default:"false" helptext:"Skip simulator cleanup"`
	SkipIfMicroK8sAbsent *bool  `yaml:"skip_if_microk8s_absent" default:"false" helptext:"MicroK8s lab only: skip cluster cleanup when remote installation and data directories are proven absent"`
	Confirm              *bool  `yaml:"confirm" default:"false" helptext:"Required acknowledgement to remove this simulator and its device Services"`
	Namespace            string `yaml:"namespace" default:"stratumsim" helptext:"Namespace containing the simulator; retained after cleanup"`
	Name                 string `yaml:"name" default:"stratumsim" helptext:"Exact instance name created by deploy-stratum-sim"`
}

type Result = stratumsim.DestroyResult
