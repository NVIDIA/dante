// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package apply_event_bus_cert_resources

// Config controls the event-bus namespace/Issuer/Certificate apply task.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip applying event-bus cert resources"`
}

// Result records that cert resources were applied.
type Result struct {
	Applied bool `yaml:"applied"`
}
