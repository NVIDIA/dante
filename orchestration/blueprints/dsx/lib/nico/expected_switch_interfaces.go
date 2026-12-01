// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"encoding/json"
	"fmt"
	"net"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

// adaptExpectedSwitchInterfaces preserves old prepared inputs while selecting
// the NVOS declaration supported by the deployment's exact OpenAPI contract.
func adaptExpectedSwitchInterfaces(spec []byte, desired map[string]any) error {
	var document struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]any `yaml:"properties"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(spec, &document); err != nil {
		return fmt.Errorf("decode Expected Switch OpenAPI contract: %w", err)
	}
	if _, supported := document.Components.Schemas["ExpectedSwitchCreateRequest"].Properties["nvosInterfaces"]; !supported {
		if _, authored := desired["nvosInterfaces"]; authored {
			return fmt.Errorf("deployed Expected Switch contract does not support nvosInterfaces; use its legacy NVOS declaration")
		}
		return nil
	}
	if _, authored := desired["nvosInterfaces"]; !authored {
		encoded, err := json.Marshal(desired["nvosMacAddresses"])
		if err != nil {
			return fmt.Errorf("encode NVOS MAC addresses: %w", err)
		}
		var macs []string
		if err := json.Unmarshal(encoded, &macs); err != nil || len(macs) == 0 {
			return fmt.Errorf("Expected Switch requires a nonempty NVOS MAC list")
		}
		interfaces := make([]any, 0, len(macs))
		for index, mac := range macs {
			parsed, err := net.ParseMAC(mac)
			if err != nil || len(parsed) != 6 {
				return fmt.Errorf("Expected Switch has an invalid NVOS MAC address")
			}
			interfaces = append(interfaces, map[string]any{"macAddress": strings.ToLower(parsed.String()), "isPrimary": index == 0})
		}
		desired["nvosInterfaces"] = interfaces
	}
	delete(desired, "nvosMacAddresses")
	return nil
}

// equivalentExpectedNVOSInterfaces compares MAC identities without treating
// server capitalization or interface ordering as a request to modify ports.
func equivalentExpectedNVOSInterfaces(actual, desired any) bool {
	canonical := func(value any) (map[string]bool, bool) {
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil, false
		}
		var interfaces []struct {
			MAC       string `json:"macAddress"`
			IsPrimary bool   `json:"isPrimary"`
		}
		if json.Unmarshal(encoded, &interfaces) != nil || len(interfaces) == 0 {
			return nil, false
		}
		result := make(map[string]bool, len(interfaces))
		primary := false
		for _, port := range interfaces {
			mac, err := net.ParseMAC(port.MAC)
			if err != nil || len(mac) != 6 {
				return nil, false
			}
			key := strings.ToLower(mac.String())
			if _, duplicate := result[key]; duplicate {
				return nil, false
			}
			result[key] = port.IsPrimary
			primary = primary || port.IsPrimary
		}
		if !primary {
			mac, _ := net.ParseMAC(interfaces[0].MAC)
			result[strings.ToLower(mac.String())] = true
		}
		return result, true
	}
	a, aOK := canonical(actual)
	d, dOK := canonical(desired)
	return aOK && dOK && reflect.DeepEqual(a, d)
}
