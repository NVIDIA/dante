// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package build_rms_tests

import (
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	"time"
)

// Config selects the RMS source checkout and generated rack used by the image build.
type Config struct {
	DanteSourcePath  string            `yaml:"dante_source_path" path:"true" helptext:"Local DANTE Go module used to build a missing test runner image"`
	DeviceSourcePath string            `yaml:"device_source_path" path:"true" helptext:"Clean device environment source checkout for missing image fallback"`
	DeviceRevision   string            `yaml:"device_revision" helptext:"Required device environment revision when its image is absent"`
	Platform         string            `yaml:"platform" default:"linux/arm64" helptext:"Image platform: linux/arm64 or linux/amd64"`
	ImageRegistry    cachetypes.Config `yaml:"image_registry" helptext:"Shared image repository, tag, and per-image overrides; inherits global.image_registry"`
	Skip             *bool             `yaml:"skip" default:"false" helptext:"Skip the RMS test stack build"`
	RuntimeDir       string            `yaml:"runtime_dir" path:"true" default:"rms-test-runtime" helptext:"Directory where DANTE stages its embedded RMS test runtime"`
	RMSPath          string            `yaml:"rms_path" path:"true" helptext:"Clean nv-rms checkout used as the RMS build context"`
	RMSRevision      string            `yaml:"rms_revision" helptext:"Required nv-rms commit or ref"`
	RackProfile      string            `yaml:"rack_profile" default:"vr_nvl72" helptext:"Rack profile exposed to the RMS test runtime"`
	RackIndex        int               `yaml:"rack_index" default:"1" helptext:"One-based rack selected from the bundled 42-rack test environment; rack identity fields must use the same index"`
	RackLabel        string            `yaml:"rack_label" default:"lab-vera-rubin-rack-01" helptext:"Equipment label lab-vera-rubin-rack-NN for the selected rack index"`
	RackName         string            `yaml:"rack_name" default:"rack-01" helptext:"Rack name rack-NN for the selected rack index"`
	RackID           string            `yaml:"rack_id" default:"00000000-0000-4000-8000-000000000001" helptext:"Persistent UUID with the selected rack index as a 12-digit decimal suffix"`
	ComposeProject   string            `yaml:"compose_project" default:"dante-rms-test" helptext:"Docker Compose project name"`
	OutputDir        string            `yaml:"output_dir" report:"true" default:"rms-tests" helptext:"Shared lifecycle directory for logs and immutable runtime metadata"`
	Timeout          time.Duration     `yaml:"timeout" default:"4h" helptext:"Maximum source validation and image build duration"`
}

// Result identifies the built RMS image and its exact test inputs.
type Result struct {
	Executed        bool   `yaml:"executed" json:"executed"`
	Built           bool   `yaml:"built" json:"built"`
	RuntimeSHA256   string `yaml:"runtime_sha256" json:"runtime_sha256"`
	RMSRevision     string `yaml:"rms_revision" json:"rms_revision"`
	ProcedureSHA256 string `yaml:"procedure_sha256" json:"procedure_sha256"`
	ConfigSHA256    string `yaml:"config_sha256" json:"config_sha256"`
	RuntimeManifest string `yaml:"runtime_manifest" json:"runtime_manifest"`
	BuildLog        string `yaml:"build_log" json:"build_log"`
}
