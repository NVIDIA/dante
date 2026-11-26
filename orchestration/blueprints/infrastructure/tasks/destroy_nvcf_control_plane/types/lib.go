// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nvcf_control_plane

// Config contains configuration for destroying NVCF Control Plane components
type Config struct {
	Skip bool `yaml:"skip" default:"false" helptext:"Skip this task entirely"`
}

// Result contains any outputs from the destroy_nvcf_control_plane task
type Result struct {
}
