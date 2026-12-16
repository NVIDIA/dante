// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package api

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// HardwareSnapshot is read as one current deployment so a restart or reload
// cannot mix attachments and interfaces from different inventories.
type HardwareSnapshot struct {
	Dataset   string           `json:"dataset"`
	Equipment []HardwareDevice `json:"equipment"`
}

// Use explicit hardware fields. The complete equipment document can also
// contain Redfish passwords and Forge enrollment material.
type HardwareDevice struct {
	Name      string   `json:"name,omitempty"`
	Category  string   `json:"category,omitempty"`
	Children  []string `json:"children,omitempty"`
	Label     string   `json:"label"`
	Type      string   `json:"type"`
	Container string   `json:"container,omitempty"`
	Parent    string   `json:"parent,omitempty"`
	Enabled   *bool    `json:"enabled"`
	Identity  []struct {
		Kind     string `json:"kind"`
		Resource string `json:"resource_id"`
		Serial   string `json:"serial_number"`
	} `json:"hardware_identity,omitempty"`
	Attachments []struct {
		Kind      string `json:"kind"`
		Slot      string `json:"slot"`
		Equipment string `json:"equipment"`
	} `json:"attachments,omitempty"`
	// Select public transport and boot attributes explicitly. Protocols may also carry credentials.
	Protocols []struct {
		Type                string `json:"type"`
		Address             string `json:"address,omitempty"`
		Port                int    `json:"port,omitempty"`
		EndpointMode        string `json:"endpoint_mode,omitempty"`
		ManagementInterface string `json:"management_interface,omitempty"`
		ProfileSelection    *struct {
			Version  string `json:"nvos_version"`
			Platform string `json:"hardware_platform"`
		} `json:"profile_selection,omitempty"`
	} `json:"protocols,omitempty"`
	Metadata *struct {
		Devlab *struct {
			ConnectXIPv4 string `json:"connectx_ipv4,omitempty"`
			NVLinkSwitch string `json:"nvlink_switch,omitempty"`
			Firmware     *struct {
				Managers  map[string]string `json:"managers,omitempty"`
				Inventory map[string]string `json:"inventory,omitempty"`
			} `json:"firmware,omitempty"`
		} `json:"devlab,omitempty"`
	} `json:"metadata,omitempty"`
	Hardware        json.RawMessage `json:"hardware,omitempty"`
	DMI             json.RawMessage `json:"dmi,omitempty"`
	PhysicalNetwork json.RawMessage `json:"physical_network,omitempty"`
	Storage         json.RawMessage `json:"storage_media,omitempty"`
	Boot            []struct {
		System    string `json:"system"`
		Method    string `json:"method"`
		Interface struct {
			Equipment string `json:"equipment"`
			ID        string `json:"id"`
		} `json:"interface"`
	} `json:"boot_options,omitempty"`
	Interfaces []struct {
		ID         string          `json:"id"`
		Kind       string          `json:"kind"`
		Network    string          `json:"network"`
		MAC        string          `json:"mac"`
		Assignment json.RawMessage `json:"assignment"`
		LinkState  string          `json:"link_state,omitempty"`
		PXE        *struct {
			ArchitectureCode int    `json:"architecture_code"`
			BootMethod       string `json:"boot_method"`
			BuildArch        string `json:"buildarch"`
			ClientIPSource   string `json:"client_ip_source"`
			Enabled          bool   `json:"enabled"`
			Product          string `json:"product"`
			UNDIMajor        int    `json:"undi_major"`
			UNDIMinor        int    `json:"undi_minor"`
			UUID             string `json:"uuid"`
		} `json:"pxe,omitempty"`
	} `json:"management_interfaces,omitempty"`
}

// ReadEquipmentHardware projects the equipment file bound to the enrollment
// plan onto the hardware fields used by the Incus tray containers.
func ReadEquipmentHardware(workspace, filename, expectedDigest string) (*HardwareSnapshot, error) {
	dataset, err := ReadDataset(workspace, filename)
	if err != nil {
		return nil, err
	}
	if dataset.SHA256 != expectedDigest {
		return nil, ErrDatasetMismatch
	}
	var inventory struct {
		Equipment []HardwareDevice `json:"equipment"`
	}
	if err := json.Unmarshal(dataset.Payload(), &inventory); err != nil {
		return nil, fmt.Errorf("invalid equipment hardware fields")
	}
	if len(inventory.Equipment) != len(dataset.Equipment) {
		return nil, fmt.Errorf("hardware projection differs from the equipment inventory")
	}
	for i, equipment := range dataset.Equipment {
		inventory.Equipment[i].Enabled = &equipment.Enabled
	}
	return &HardwareSnapshot{Dataset: dataset.SHA256, Equipment: inventory.Equipment}, nil
}

func (c *Client) ReadHardware(ctx context.Context, dataset string) (*HardwareSnapshot, error) {
	digest, err := hex.DecodeString(dataset)
	if err != nil || len(digest) != 32 || hex.EncodeToString(digest) != dataset {
		return nil, fmt.Errorf("expected selected dataset digest")
	}
	if c.options.DryRun {
		return nil, fmt.Errorf("live hardware discovery requires an active simulator")
	}
	var current struct {
		Loaded bool `json:"loaded"`
		Config struct {
			Metadata struct {
				Description string `json:"description"`
			} `json:"metadata"`
			Equipment []HardwareDevice `json:"equipment"`
		} `json:"config"`
	}
	if err := c.request(ctx, http.MethodGet, "/api/v1/deployments/current", nil, &current); err != nil {
		return nil, err
	}
	if !current.Loaded || !strings.HasSuffix(current.Config.Metadata.Description, "\n"+marker(dataset)) {
		return nil, ErrDatasetMismatch
	}
	items := current.Config.Equipment
	if len(items) == 0 || len(items) > 100000 {
		return nil, fmt.Errorf("unexpected live equipment count %d", len(items))
	}
	seen := make(map[string]bool, len(items))
	for _, device := range items {
		if !labelPattern.MatchString(device.Label) || !labelPattern.MatchString(device.Type) || seen[device.Label] || device.Enabled == nil {
			return nil, fmt.Errorf("missing or duplicate live equipment identity")
		}
		seen[device.Label] = true
	}
	return &HardwareSnapshot{Dataset: dataset, Equipment: items}, nil
}
