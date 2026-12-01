// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package simscout implements an explicitly simulated, source-bound NICo Scout fleet.
package simscout

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"regexp"
)

// Config is immutable after admission. Hosts share a runtime, never an identity.
type Config struct {
	ProbeImage         string `json:"probe_image"`
	HardwareGeneration uint64 `json:"hardware_generation"`
	HardwareRevision   string `json:"hardware_revision"`
	Simulation         *bool  `json:"simulation" default:"false"`
	Endpoint           string `json:"endpoint"`
	CAFile             string `json:"ca_file"`
	HardwareURL        string `json:"hardware_url"`
	CatalogTag         string `json:"catalog_tag"`
	Hosts              []Host `json:"hosts"`
}

type DPUIdentity struct {
	MachineID       string `json:"machine_id"`
	ParentIP        string `json:"parent_ip"`
	ParentMAC       string `json:"parent_mac"`
	ParentInterface string `json:"parent_interface"`
}
type Host struct {
	DPU         *DPUIdentity   `json:"dpu,omitempty"`
	Label       string         `json:"label"`
	SourceIP    string         `json:"source_ip"`
	InterfaceID string         `json:"interface_id"`
	Serial      string         `json:"serial"`
	MAC         string         `json:"mac"`
	Discovery   map[string]any `json:"discovery"`
}

func (c Config) Validate() error {
	u, e := url.Parse(c.Endpoint)
	if !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/-]*@sha256:[0-9a-f]{64}$`).MatchString(c.ProbeImage) {
		return fmt.Errorf("simulation probe image must use an immutable registry digest")
	}
	if c.Simulation == nil || !*c.Simulation || e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || c.CAFile == "" {
		return fmt.Errorf("explicit simulation, HTTPS Core endpoint and CA file are required")
	}
	h, e := url.Parse(c.HardwareURL)
	if e != nil || (h.Scheme != "http" && h.Scheme != "https") || h.Hostname() == "" || h.User != nil || h.RawQuery != "" || h.Fragment != "" || h.Path != "" {
		return fmt.Errorf("an explicit hardware API origin is required")
	}
	if c.HardwareGeneration == 0 || !regexp.MustCompile(`^sha256:[0-9a-f]{64}$`).MatchString(c.HardwareRevision) {
		return fmt.Errorf("accepted hardware generation and SHA256 revision are required")
	}
	if len(c.Hosts) == 0 || len(c.Hosts) > 4096 || c.CatalogTag == "" {
		return fmt.Errorf("one to 4096 hosts and an explicit validation catalog tag are required")
	}
	labels, ips, ids, macs, serials := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, h := range c.Hosts {
		ip := net.ParseIP(h.SourceIP)
		mac, e := net.ParseMAC(h.MAC)
		if h.Label == "" || ip == nil || ip.To4() == nil || ip.IsUnspecified() || ip.IsMulticast() || e != nil || len(mac) != 6 || h.InterfaceID == "" || h.Serial == "" || len(h.Discovery) == 0 {
			return fmt.Errorf("invalid host identity: %s", h.Label)
		}
		info := obj(h.Discovery["info"])
		nics := list(info["network_interfaces"])
		reporter := "MACHINE_DISCOVERY_REPORTER_SCOUT"
		if h.DPU != nil {
			reporter = "MACHINE_DISCOVERY_REPORTER_DPU_AGENT"
			pf, err := net.ParseMAC(h.DPU.ParentMAC)
			if !regexp.MustCompile(`^fm[0-9a-z]+$`).MatchString(h.DPU.MachineID) || h.DPU.ParentInterface == "" || net.ParseIP(h.DPU.ParentIP).To4() == nil || err != nil || len(pf) != 6 || obj(info["dpu_info"])["factory_mac_address"] != h.DPU.ParentMAC || info["machine_arch"] != "AARCH64" {
				return fmt.Errorf("invalid DPU identity for %s", h.Label)
			}
		}
		if h.Discovery["create_machine"] != false || h.Discovery["discovery_reporter"] != reporter || obj(h.Discovery["machine_interface_id"])["value"] != h.InterfaceID || obj(info["dmi_data"])["product_serial"] != h.Serial || len(nics) != 1 || str(obj(nics[0])["mac_address"]) != h.MAC {
			return fmt.Errorf("discovery payload does not match host identity")
		}
		key := mac.String()
		if labels[h.Label] || ips[h.SourceIP] || ids[h.InterfaceID] || macs[key] || serials[h.Serial] {
			return fmt.Errorf("duplicate host identity")
		}
		labels[h.Label] = true
		ips[h.SourceIP] = true
		ids[h.InterfaceID] = true
		macs[key] = true
		serials[h.Serial] = true
	}
	return nil
}
func digest(v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func (c Config) DPUFleet() bool {
	if len(c.Hosts) == 0 {
		return false
	}
	for _, h := range c.Hosts {
		if h.DPU == nil {
			return false
		}
	}
	return true
}
