// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_rms

import rms_deploy "github.com/nvidia/dante/src/dante/pkg/dsx/rms_deploy/types"

// Config selects a DANTE-owned RMS Helm release; removal preserves persistent data.
type Config struct {
	Skip                 *bool  `yaml:"skip" default:"false" helptext:"Skip RMS removal"`
	Namespace            string `yaml:"namespace" default:"rms" helptext:"Dedicated RMS Kubernetes namespace"`
	Release              string `yaml:"release" default:"rms" helptext:"DANTE-owned RMS Helm release name"`
	NICoNamespace        string `yaml:"nico_namespace" default:"nico-system" helptext:"Namespace checked for a running nico-api Deployment"`
	ClientsDetached      *bool  `yaml:"clients_detached" default:"false" helptext:"Acknowledge RMS callers were detached; permits removal while NICo remains running"`
	SkipIfMicroK8sAbsent *bool  `yaml:"skip_if_microk8s_absent" default:"false" helptext:"Skip cleanup only when remote MicroK8s installation and data directories are proven absent"`
	WaitTimeoutSeconds   int    `yaml:"wait_timeout_seconds" default:"600" helptext:"Overall removal timeout in seconds, up to 3600"`
}

type Result = rms_deploy.DestroyResult
