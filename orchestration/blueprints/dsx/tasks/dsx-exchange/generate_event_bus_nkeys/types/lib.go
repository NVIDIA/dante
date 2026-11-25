// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package generate_event_bus_nkeys

// Config controls NATS NKey generation and Vault seeding.
type Config struct {
	// NKey generation is NOT idempotent, unlike every other task in this
	// group -- every run overwrites Vault's existing seeds/pubkeys with
	// fresh ones, which desynchronizes CSC and DH's leafnode federation
	// until both nats-event-bus releases are redeployed. Set skip: true
	// once keys already exist from a prior run and you don't intend to
	// rotate them.
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip NKey generation. NOT idempotent -- only skip once keys already exist from a prior run"`
}

// Result records that NKeys were generated.
type Result struct {
	Generated bool `yaml:"generated"`
}
