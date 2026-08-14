// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_rest

type Config struct {
	Skip               *bool  `yaml:"skip" default:"false" helptext:"If true, skip NICo REST and Temporal cleanup"`
	Confirm            *bool  `yaml:"confirm" default:"false" helptext:"Required acknowledgement for destructive NICo REST cleanup"`
	SourcePath         string `yaml:"source_path" path:"true" helptext:"NICo deployment source containing optional Keycloak cleanup"`
	WaitTimeoutSeconds int    `yaml:"wait_timeout_seconds" default:"300" helptext:"Maximum time to wait for release and namespace deletion"`
}

type Result struct {
	Removed          bool `yaml:"removed"`
	NamespaceRemoved bool `yaml:"namespace_removed"`
}
