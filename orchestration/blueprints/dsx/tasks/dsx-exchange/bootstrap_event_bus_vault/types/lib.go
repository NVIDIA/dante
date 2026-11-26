// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package bootstrap_event_bus_vault

// Config controls the event-bus Vault bootstrap task.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip event-bus Vault bootstrap"`
}

// Result records that Vault bootstrap ran.
type Result struct {
	Bootstrapped bool `yaml:"bootstrapped"`
}
