// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_flow

type Config struct {
	Skip               *bool `yaml:"skip" default:"false" helptext:"If true, skip NICo Flow cleanup"`
	Confirm            *bool `yaml:"confirm" default:"false" helptext:"Required acknowledgement for destructive NICo Flow cleanup"`
	WaitTimeoutSeconds int   `yaml:"wait_timeout_seconds" default:"300" helptext:"Maximum time to wait for the Helm uninstall and namespace deletion"`
}

type Result struct {
	Release          string `yaml:"release"`
	Removed          bool   `yaml:"removed"`
	NamespaceRemoved bool   `yaml:"namespace_removed"`
}
