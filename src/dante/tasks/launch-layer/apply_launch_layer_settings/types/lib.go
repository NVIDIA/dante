// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package apply_launch_layer_settings

// Config controls apply-launch-layer-settings.
type Config struct {
	Skip        *bool  `yaml:"skip" default:"false" helptext:"If true, skip apply-launch-layer-settings"`
	Namespace   string `yaml:"namespace" default:"launchlayer-csc" helptext:"Namespace of the CSC launch-layer release (settings-internal Service)"`
	ServiceName string `yaml:"service_name" default:"settings-internal" helptext:"Internal settings Service to PATCH (rendered by settings.internalService.enabled)"`
	Username    string `yaml:"username" default:"dante" helptext:"X-Username the PATCH is attributed to"`
}

// Result records what apply-launch-layer-settings produced.
type Result struct {
	Done bool `yaml:"done"`
}
