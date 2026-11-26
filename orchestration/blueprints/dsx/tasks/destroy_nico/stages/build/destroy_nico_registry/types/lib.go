// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_registry

type Config struct {
	Skip             *bool  `yaml:"skip" default:"false" helptext:"If true, skip NICo registry cleanup"`
	Confirm          *bool  `yaml:"confirm" default:"false" helptext:"Required acknowledgement for destructive registry cleanup"`
	Name             string `yaml:"name" default:"nico-registry" helptext:"Exact Docker registry container to remove"`
	DataVolume       string `yaml:"data_volume" default:"nico-registry-data" helptext:"Exact Docker volume used by the registry"`
	RemoveDataVolume *bool  `yaml:"remove_data_volume" default:"true" helptext:"Remove the registry data volume as well as the container"`
}

type Result struct {
	Name              string `yaml:"name"`
	Removed           bool   `yaml:"removed"`
	DataVolume        string `yaml:"data_volume"`
	DataVolumeRemoved bool   `yaml:"data_volume_removed"`
}
