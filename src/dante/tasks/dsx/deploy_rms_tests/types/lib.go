// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_rms_tests

import (
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	"time"
)

// Config selects the local Compose stack or MicroK8s test image sources.
type Config struct {
	Platform         string            `yaml:"platform" default:"linux/arm64" helptext:"Image platform: linux/arm64 or linux/amd64"`
	ImageRegistry    cachetypes.Config `yaml:"image_registry" helptext:"Shared image repository, tag, and per-image overrides; inherits global.image_registry"`
	Skip             *bool             `yaml:"skip" default:"false" helptext:"Skip RMS test stack deployment"`
	RuntimeDir       string            `yaml:"runtime_dir" path:"true" default:"rms-test-runtime" helptext:"Directory where DANTE stages its embedded RMS test runtime"`
	RMSPath          string            `yaml:"rms_path" path:"true" helptext:"Clean nv-rms source checkout"`
	RMSRevision      string            `yaml:"rms_revision" helptext:"Required nv-rms commit or ref"`
	RackProfile      string            `yaml:"rack_profile" default:"vr_nvl72" helptext:"Rack profile exposed to the RMS test runtime"`
	RackIndex        int               `yaml:"rack_index" default:"1" helptext:"One-based rack selected from the bundled 42-rack test environment; rack identity fields must use the same index"`
	RackLabel        string            `yaml:"rack_label" default:"lab-vera-rubin-rack-01" helptext:"Equipment label lab-vera-rubin-rack-NN for the selected rack index"`
	RackName         string            `yaml:"rack_name" default:"rack-01" helptext:"Rack name rack-NN for the selected rack index"`
	RackID           string            `yaml:"rack_id" default:"00000000-0000-4000-8000-000000000001" helptext:"Persistent UUID with the selected rack index as a 12-digit decimal suffix"`
	ComposeProject   string            `yaml:"compose_project" default:"dante-rms-test" helptext:"Docker Compose project name"`
	OutputDir        string            `yaml:"output_dir" report:"true" default:"rms-tests" helptext:"Shared lifecycle directory produced by build-rms-tests"`
	Timeout          time.Duration     `yaml:"timeout" default:"30m" helptext:"Maximum deployment and readiness duration"`
	DanteSourcePath  string            `yaml:"dante_source_path" path:"true" helptext:"Local DANTE Go module used to build the RMS test runner image for MicroK8s"`
	DeviceSourcePath string            `yaml:"device_source_path" path:"true" helptext:"Clean local device-environment checkout used to build the MicroK8s image"`
	DeviceRevision   string            `yaml:"device_revision" helptext:"Required device-environment source commit"`
}

// Result records the deployed Compose stack or published MicroK8s images.
type Result struct {
	Executed        bool   `yaml:"executed" json:"executed"`
	Deployed        bool   `yaml:"deployed" json:"deployed"`
	ProjectName     string `yaml:"project_name" json:"project_name"`
	RuntimeManifest string `yaml:"runtime_manifest" json:"runtime_manifest"`
	DeployLog       string `yaml:"deploy_log" json:"deploy_log"`
	DiagnosticsLog  string `yaml:"diagnostics_log" json:"diagnostics_log"`
	Published       bool   `yaml:"published,omitempty" json:"published,omitempty"`
	RuntimeSHA256   string `yaml:"runtime_sha256,omitempty" json:"runtime_sha256,omitempty"`
	DeviceRevision  string `yaml:"device_revision,omitempty" json:"device_revision,omitempty"`
	DeviceImage     string `yaml:"device_image,omitempty" json:"device_image,omitempty"`
	RunnerImage     string `yaml:"runner_image,omitempty" json:"runner_image,omitempty"`
}
