// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package runner

import (
	"encoding/json"
	"fmt"
	"os"
)

type procedure struct {
	Setups map[string][]step `json:"setups"`
	Groups []group           `json:"groups"`
	Steps  []step            `json:"steps"`
}

type group struct {
	ID       string `json:"id"`
	Setup    string `json:"setup"`
	Sections []int  `json:"sections"`
}

type step struct {
	Action                            string            `json:"action"`
	Label                             string            `json:"label"`
	Description                       string            `json:"description"`
	RMSInstance                       string            `json:"rms_instance"`
	Nodes                             string            `json:"nodes"`
	NodeID                            string            `json:"node_id"`
	NodeType                          string            `json:"node_type"`
	Operation                         string            `json:"operation"`
	Expected                          string            `json:"expected"`
	ExpectedStatus                    string            `json:"expected_status"`
	ExpectedEnabled                   *bool             `json:"expected_enabled"`
	ExpectedJobState                  string            `json:"expected_job_state"`
	ExpectedErrorContains             string            `json:"expected_error_contains"`
	ExpectedGRPCCode                  string            `json:"expected_grpc_code"`
	ExpectedResultTopologyType        string            `json:"expected_result_topology_type"`
	ExpectedResultPrimarySwitchNodeID string            `json:"expected_result_primary_switch_node_id"`
	ExpectedOperation                 string            `json:"expected_operation"`
	ExpectedTopologyType              string            `json:"expected_topology_type"`
	ExpectedEnabledNodes              []string          `json:"expected_enabled_nodes"`
	ExpectedDisabledNodes             []string          `json:"expected_disabled_nodes"`
	ExpectedSwitchErrorContains       map[string]string `json:"expected_switch_error_contains"`
	ExpectedCompletedNodes            []string          `json:"expected_completed_nodes"`
	ExpectedFailedNodes               []string          `json:"expected_failed_nodes"`
	ExpectedSuccessful                *int              `json:"expected_successful"`
	ExpectedFabricManagerStatus       string            `json:"expected_fabric_manager_status"`
	Component                         string            `json:"component"`
	ComponentType                     string            `json:"component_type"`
	Target                            string            `json:"target"`
	Filename                          string            `json:"filename"`
	ImageFilename                     string            `json:"image_filename"`
	ExpectedImageFilename             string            `json:"expected_image_filename"`
	ExpectedImagePresent              *bool             `json:"expected_image_present"`
	ExpectedImageJobOutcome           string            `json:"expected_image_job_outcome"`
	Username                          string            `json:"username"`
	Password                          string            `json:"password"`
	Domain                            string            `json:"domain"`
	TopologyType                      string            `json:"topology_type"`
	ObjectID                          string            `json:"object_id"`
	HardwareType                      string            `json:"hardware_type"`
	PrimarySwitchNodeID               string            `json:"primary_switch_node_id"`
	Services                          []string          `json:"services"`
	EndpointIPOverrides               map[string]string `json:"endpoint_ip_overrides"`
	EndpointPasswordOverrides         map[string]string `json:"endpoint_password_overrides"`
	OmitHostCredentials               []string          `json:"omit_host_credentials"`
	Activate                          bool              `json:"activate"`
	ForceUpdate                       bool              `json:"force_update"`
	Enabled                           bool              `json:"enabled"`
	Enable                            bool              `json:"enable"`
	TestHello                         bool              `json:"test_hello"`
	OmitConfig                        bool              `json:"omit_config"`
	DuplicateFirstNode                bool              `json:"duplicate_first_node"`
	ExpectStateUnchanged              bool              `json:"expect_state_unchanged"`
	PayloadSizeBytes                  int64             `json:"payload_size_bytes"`
	SizeBytes                         int64             `json:"size_bytes"`
	TimeoutSeconds                    int               `json:"timeout_seconds"`
	PollTimeoutSeconds                int               `json:"poll_timeout_seconds"`
	ObjectAvailabilityTimeoutSeconds  int               `json:"object_availability_timeout_seconds"`
	FirmwareJobTimeoutSeconds         int               `json:"firmware_job_timeout_seconds"`
	SwitchImageJobTimeoutSeconds      int               `json:"switch_image_job_timeout_seconds"`
	RetryIntervalMillis               int               `json:"retry_interval_millis"`
	Parallel                          bool              `json:"parallel"`
	Steps                             []step            `json:"steps"`
	parallelGroup                     int
}

func loadSteps(path, selectedGroup string) ([]step, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read RMS test procedure: %w", err)
	}

	document := procedure{}
	if err := json.Unmarshal(contents, &document); err != nil {
		return nil, fmt.Errorf("parse RMS test procedure: %w", err)
	}

	if selectedGroup == "" {
		return validateSupportedSteps(flatten(document.Steps))
	}

	for _, candidate := range document.Groups {
		if candidate.ID != selectedGroup {
			continue
		}

		selected := append([]step{}, document.Setups[candidate.Setup]...)
		for _, section := range candidate.Sections {
			if section < 1 || section > len(document.Steps) {
				return nil, fmt.Errorf("RMS test group %q references missing section %d", selectedGroup, section)
			}

			selected = append(selected, document.Steps[section-1])
		}

		return validateSupportedSteps(flatten(selected))
	}

	return nil, fmt.Errorf("RMS test group %q is not defined", selectedGroup)
}

func validateSupportedSteps(steps []step) ([]step, error) {
	for _, test := range steps {
		if !supportedActions[test.Action] {
			return nil, fmt.Errorf("RMS northbound action %q is not implemented by the DANTE Go runner", test.Action)
		}

		if test.Action == "get_scale_up_fabric_state" && test.ExpectedEnabled == nil {
			return nil, fmt.Errorf("RMS northbound action %q requires expected_enabled", test.Action)
		}
		if test.Action == "list_switch_system_images" && (test.ExpectedImageFilename == "") != (test.ExpectedImagePresent == nil) {
			return nil, fmt.Errorf("RMS northbound action %q requires expected_image_filename and expected_image_present together", test.Action)
		}
		if test.Action == "update_switch_system_image" {
			switch test.ExpectedImageJobOutcome {
			case "", "success", "already_up_to_date", "success_or_already_up_to_date":
			default:
				return nil, fmt.Errorf("RMS northbound action %q has unknown expected_image_job_outcome %q", test.Action, test.ExpectedImageJobOutcome)
			}
		}
		if test.Action == "batch_reset_switch_sdn_factory_default" || test.Action == "batch_reset_switch_factory_default" {
			switch test.ExpectedJobState {
			case "", "completed":
			case "failed":
				if test.ExpectedErrorContains == "" {
					return nil, fmt.Errorf("RMS northbound action %q requires expected_error_contains for an expected failure", test.Action)
				}
			default:
				return nil, fmt.Errorf("RMS northbound action %q has unknown expected_job_state %q", test.Action, test.ExpectedJobState)
			}
		}
	}

	return steps, nil
}

var supportedActions = map[string]bool{
	"batch_get_firmware_inventory":                  true,
	"batch_get_node_device_info":                    true,
	"batch_get_power_state":                         true,
	"batch_get_scale_up_fabric_service_status":      true,
	"batch_reset_switch_factory_default":            true,
	"batch_reset_switch_sdn_factory_default":        true,
	"batch_set_power_state":                         true,
	"batch_set_scale_up_fabric_state":               true,
	"batch_update_firmware":                         true,
	"batch_update_firmware_by_node_type":            true,
	"cleanup_registered_nodes":                      true,
	"configure_scale_up_fabric_manager":             true,
	"configure_scale_up_fabric_manager_v2":          true,
	"configure_switch_certificate":                  true,
	"create_nodes":                                  true,
	"cross_mode_power_state":                        true,
	"expect_inventory_component":                    true,
	"expect_fabric_manager_status":                  true,
	"firmware_object_lifecycle":                     true,
	"get_node_device_info":                          true,
	"get_power_state":                               true,
	"get_rack_firmware_inventory":                   true,
	"get_scale_up_fabric_state":                     true,
	"get_scale_up_fabric_status":                    true,
	"get_version":                                   true,
	"list_node_device_info_by_node_type":            true,
	"list_switch_firmware":                          true,
	"list_switch_system_images":                     true,
	"make_firmware_package":                         true,
	"make_switch_firmware_file":                     true,
	"push_switch_firmware":                          true,
	"set_power_state":                               true,
	"set_scale_up_fabric_telemetry_interface_state": true,
	"switch_rms_host_negative":                      true,
	"update_firmware":                               true,
	"update_switch_system_image":                    true,
	"update_switch_system_password":                 true,
}

func flatten(entries []step) []step {
	nextGroup := 1
	return flattenWithGroups(entries, &nextGroup)
}

func flattenWithGroups(entries []step, nextGroup *int) []step {
	result := []step{}

	for _, entry := range entries {
		if len(entry.Steps) == 0 {
			result = append(result, entry)
			continue
		}

		children := flattenWithGroups(entry.Steps, nextGroup)

		parallelGroup := 0
		if entry.Parallel {
			parallelGroup = *nextGroup
			*nextGroup = *nextGroup + 1
		}

		for _, child := range children {
			if child.RMSInstance == "" {
				child.RMSInstance = entry.RMSInstance
			}

			if parallelGroup != 0 && child.parallelGroup == 0 {
				child.parallelGroup = parallelGroup
			}

			result = append(result, child)
		}
	}

	return result
}
