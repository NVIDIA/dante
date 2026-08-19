// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_cluster_state

type Config struct {
	Skip               *bool  `yaml:"skip" default:"false" helptext:"If true, skip complete NICo cluster-state cleanup"`
	Confirm            *bool  `yaml:"confirm" default:"false" helptext:"Required acknowledgement that all NICo resources and persistent data will be deleted"`
	WaitTimeoutSeconds int    `yaml:"wait_timeout_seconds" default:"600" helptext:"Maximum time to wait for each bounded cluster cleanup phase"`
	SweepImage         string `yaml:"sweep_image" helptext:"Optional container image for per-node host-path cleanup; defaults to the local-path provisioner helper image"`
	LocalPathDirectory string `yaml:"local_path_directory" path:"true" helptext:"Optional absolute remote local-path root; auto-detected when omitted"`
}

type Result struct {
	Removed                     bool `yaml:"removed"`
	Verified                    bool `yaml:"verified"`
	CertManagerPreserved        bool `yaml:"cert_manager_preserved"`
	PersistentDataRemoved       bool `yaml:"persistent_data_removed"`
	LocalPathProvisionerRemoved bool `yaml:"local_path_provisioner_removed"`
}
