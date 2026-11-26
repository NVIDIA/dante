// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

// HelmReleaseOverride selects a chart and final values files on the target host.
// An explicit chart does not inherit the default chart's version pin.
type HelmReleaseOverride struct {
	Ref         string   `yaml:"ref" helptext:"Chart directory on the target host, repository/chart, or OCI reference; empty retains the default chart"`
	Version     string   `yaml:"version" helptext:"Optional version for the selected chart"`
	ValuesFiles []string `yaml:"values_files" helptext:"Values files on the target host, applied after the bundled defaults"`
}

// Resolve returns the selected chart reference and its version.
func (o HelmReleaseOverride) Resolve(ref, version string) (string, string) {
	if o.Ref != "" {
		ref, version = o.Ref, o.Version
	} else if o.Version != "" {
		version = o.Version
	}
	return ref, version
}
