// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package api loads and observes StratumSIM equipment through its HTTP API.
// Device identities and listener addresses come from the selected dataset and
// running simulator; this package does not allocate network addresses.
package api

import (
	"encoding/json"
	"time"
)

// Dataset exposes only the non-secret inventory. The complete configuration,
// which can contain protocol credentials, is private and excluded from reports.
type Dataset struct {
	SHA256    string      `json:"sha256" yaml:"sha256"`
	Name      string      `json:"name" yaml:"name"`
	Equipment []Equipment `json:"equipment" yaml:"equipment"`
	Racks     []string    `json:"racks" yaml:"racks"`
	payload   json.RawMessage
	identity  string
	inventory []Equipment
}

// Payload returns a copy of the API configuration, including its ownership
// marker. Callers must treat these bytes as secret-bearing configuration.
func (d *Dataset) Payload() []byte {
	if d == nil {
		return nil
	}
	return append([]byte(nil), d.payload...)
}

type Equipment struct {
	Label     string     `json:"label" yaml:"label"`
	Type      string     `json:"type" yaml:"type"`
	Parent    string     `json:"parent,omitempty" yaml:"parent,omitempty"`
	Container string     `json:"container,omitempty" yaml:"container,omitempty"`
	Enabled   bool       `json:"enabled" yaml:"enabled"`
	Protocols []Protocol `json:"protocols,omitempty" yaml:"protocols,omitempty"`
}

// Protocol retains listener configuration but never authentication parameters.
// NVOS publishes several protocols from one source configuration entry.
type Protocol struct {
	Type         string          `json:"type" yaml:"type"`
	Address      string          `json:"address" yaml:"address"`
	Port         int             `json:"port,omitempty" yaml:"port,omitempty"`
	NVUEPort     int             `json:"nvue_port,omitempty" yaml:"nvue_port,omitempty"`
	SSHPort      int             `json:"ssh_port,omitempty" yaml:"ssh_port,omitempty"`
	NMXCPort     int             `json:"nmxc_port,omitempty" yaml:"nmxc_port,omitempty"`
	EndpointMode string          `json:"endpoint_mode,omitempty" yaml:"endpoint_mode,omitempty"`
	NMXC         *SurfaceOptions `json:"nmxc,omitempty" yaml:"nmxc,omitempty"`
	GNMI         *SurfaceOptions `json:"gnmi,omitempty" yaml:"gnmi,omitempty"`
}

type SurfaceOptions struct {
	Enabled *bool `json:"enabled,omitempty" yaml:"enabled,omitempty"`
	Port    int   `json:"port,omitempty" yaml:"port,omitempty"`
}

type Options struct {
	DryRun         bool
	RequestTimeout time.Duration
	ReadyTimeout   time.Duration
	PollInterval   time.Duration
}

type LoadResult struct {
	SHA256  string `json:"sha256" yaml:"sha256"`
	Loaded  bool   `json:"loaded" yaml:"loaded"`
	Reused  bool   `json:"reused" yaml:"reused"`
	Planned bool   `json:"planned" yaml:"planned"`
}

// Device is an observed equipment item with its current protocol listeners.
// Wildcard addresses are bind addresses, not IPs to advertise to NICo or RMS.
// A publisher must resolve them against the simulator Pod it owns.
type Device struct {
	Label       string       `json:"label" yaml:"label"`
	Type        string       `json:"type" yaml:"type"`
	Rack        string       `json:"rack,omitempty" yaml:"rack,omitempty"`
	Connections []Connection `json:"connections" yaml:"connections"`
}

type Connection struct {
	Protocol string `json:"protocol" yaml:"protocol"`
	Surface  string `json:"surface,omitempty" yaml:"surface,omitempty"`
	Address  string `json:"address" yaml:"address"`
	Port     int    `json:"port" yaml:"port"`
	State    string `json:"state,omitempty" yaml:"state,omitempty"`
}
