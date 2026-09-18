// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_rms

import rms "github.com/nvidia/dante/src/dante/pkg/dsx/rms/types"

type Config struct {
	Skip                 *bool  `yaml:"skip" default:"false" helptext:"Skip RMS removal"`
	SkipIfMicroK8sAbsent *bool  `yaml:"skip_if_microk8s_absent" default:"false" helptext:"MicroK8s lab only: skip cluster cleanup when remote installation and data directories are proven absent"`
	Confirm              *bool  `yaml:"confirm" default:"false" helptext:"Required acknowledgement for RMS release removal"`
	Namespace            string `yaml:"namespace" default:"rack-manager" helptext:"Dedicated namespace of the DANTE-owned RMS release"`
	Release              string `yaml:"release" default:"rack-manager" helptext:"DANTE-owned RMS Helm release name"`
	NICoNamespace        string `yaml:"nico_namespace" default:"nico-system" helptext:"Namespace checked for a running nico-api Deployment"`
	ClientsDetached      *bool  `yaml:"clients_detached" default:"false" helptext:"Acknowledge all RMS callers were already detached; permits removal while NICo remains running"`
	WaitTimeoutSeconds   int    `yaml:"wait_timeout_seconds" default:"600" helptext:"Overall removal timeout in seconds, up to 3600"`
}

type Result = rms.DestroyResult
