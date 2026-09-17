// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package configure_event_bus_keycloak_realm

// Config controls the event-bus Keycloak realm/clients setup.
type Config struct {
	FrontendURL string `yaml:"frontend_url" helptext:"Optional stable Keycloak base URL used in the event-bus token issuer"`
	Skip        *bool  `yaml:"skip" default:"false" helptext:"If true, skip Keycloak event-bus realm configuration"`
	// SecretsDir is where client secrets get written on the target host
	// (mode 600, directory mode 700), never returned or logged. Defaults
	// to eventbus.DefaultKeycloakSecretsDir if empty.
	SecretsDir string `yaml:"secrets_dir" helptext:"Target-host directory client secrets are written to; defaults to ~/dsx-exchange-secrets"`
}

// Result records where client secrets were written, so validate-event-bus
// can read from the same place.
type Result struct {
	Configured bool   `yaml:"configured"`
	SecretsDir string `yaml:"secrets_dir"`
}
