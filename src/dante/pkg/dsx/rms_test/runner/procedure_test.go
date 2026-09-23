// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package runner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEmbeddedProcedureOnlyUsesImplementedActions(t *testing.T) {
	path := filepath.Join("..", "runtime", "procedures", "main", "vr_nvl72_full_rack_tests.json")

	steps, err := loadSteps(path, "")
	if err != nil {
		t.Fatal(err)
	}

	if len(steps) != 111 {
		t.Fatalf("procedure contains %d tests, expected 111", len(steps))
	}
}

func TestEmbeddedProcedureLoadsAssertionAndTimeoutFields(t *testing.T) {
	path := filepath.Join("..", "runtime", "procedures", "main", "vr_nvl72_full_rack_tests.json")

	steps, err := loadSteps(path, "")
	if err != nil {
		t.Fatal(err)
	}

	foundCreateCount := false
	foundTargetState := false
	foundUnchanged := false
	foundFirmwareObjectTimeouts := false
	foundImageInstall := false
	foundImageReadback := false

	for _, test := range steps {
		switch {
		case test.Action == "create_nodes" && test.ExpectedSuccessful != nil:
			foundCreateCount = *test.ExpectedSuccessful == 27
		case test.Action == "expect_fabric_manager_status":
			foundTargetState = test.ExpectedFabricManagerStatus == "ok" &&
				test.ExpectedTopologyType != "" && test.TimeoutSeconds > 0 && test.RetryIntervalMillis > 0
		case test.Action == "batch_set_scale_up_fabric_state" && test.ExpectStateUnchanged:
			foundUnchanged = true
		case test.Action == "firmware_object_lifecycle":
			foundFirmwareObjectTimeouts = test.ObjectAvailabilityTimeoutSeconds == 120 &&
				test.FirmwareJobTimeoutSeconds == 180 && test.SwitchImageJobTimeoutSeconds == 600
		case test.Action == "update_switch_system_image" && test.ExpectedImageJobOutcome == "success":
			foundImageInstall = test.ImageFilename == "nvos-9.8.8.bin" && test.PollTimeoutSeconds == 600
		case test.Action == "list_switch_system_images" && test.ExpectedImagePresent != nil && *test.ExpectedImagePresent:
			foundImageReadback = test.ExpectedImageFilename == "nvos-9.8.8.bin"
		}
	}

	if !foundCreateCount || !foundTargetState || !foundUnchanged || !foundFirmwareObjectTimeouts || !foundImageInstall || !foundImageReadback {
		t.Fatalf(
			"procedure assertions were not loaded: create_count=%t target_state=%t unchanged=%t firmware_timeouts=%t image_install=%t image_readback=%t",
			foundCreateCount,
			foundTargetState,
			foundUnchanged,
			foundFirmwareObjectTimeouts,
			foundImageInstall,
			foundImageReadback,
		)
	}
}

func TestEmbeddedProcedureUsesRMSForImageStaging(t *testing.T) {
	path := filepath.Join("..", "runtime", "procedures", "main", "vr_nvl72_full_rack_tests.json")
	steps, err := loadSteps(path, "")
	if err != nil {
		t.Fatal(err)
	}

	if steps[43].Action != "list_switch_system_images" || steps[43].ExpectedImagePresent == nil || *steps[43].ExpectedImagePresent {
		t.Fatal("step 44 must show the target image is absent before RMS updates it")
	}
	if steps[44].Action != "update_switch_system_image" || steps[44].ExpectedImageJobOutcome != "success" {
		t.Fatal("step 45 must require a real RMS image install")
	}
	if steps[45].Action != "list_switch_system_images" || steps[45].ExpectedImagePresent == nil || !*steps[45].ExpectedImagePresent {
		t.Fatal("step 46 must show the target image is present after RMS updates it")
	}
	for _, test := range steps {
		if test.Action == "sftp_put" {
			t.Fatal("RMS procedure must not upload directly to a switch")
		}
	}
}

func TestEmbeddedProcedureEndsWithSwitchReadbackWithoutUnsupportedResets(t *testing.T) {
	path := filepath.Join("..", "runtime", "procedures", "main", "vr_nvl72_full_rack_tests.json")
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	document := procedure{}
	if err := json.Unmarshal(contents, &document); err != nil {
		t.Fatal(err)
	}

	for _, test := range document.Steps[51].Steps {
		switch test.Action {
		case "list_switch_firmware", "push_switch_firmware", "list_switch_system_images":
			t.Fatalf("mTLS RPC group repeats already-covered action %q", test.Action)
		}
	}

	terminalReadbacks := document.Steps[65].Steps
	if len(terminalReadbacks) != 2 ||
		terminalReadbacks[0].Action != "list_switch_system_images" ||
		terminalReadbacks[1].Action != "get_scale_up_fabric_state" {
		t.Fatalf("terminal switch readbacks are missing: %+v", document.Steps[65])
	}
	for _, test := range flatten(document.Steps) {
		if test.Action == "batch_reset_switch_sdn_factory_default" || test.Action == "batch_reset_switch_factory_default" {
			t.Fatalf("procedure includes unsupported switch reset action %q", test.Action)
		}
	}
}

func TestLoadStepsRejectsFabricReadWithoutExpectedState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "procedure.json")

	contents := []byte(`{
  "steps": [
    {"action":"get_scale_up_fabric_state","label":"read state","nodes":"switches"}
  ]
}`)
	if err := os.WriteFile(path, contents, 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := loadSteps(path, "")
	if err == nil || !strings.Contains(err.Error(), "requires expected_enabled") {
		t.Fatalf("loadSteps returned %v, expected missing expected_enabled error", err)
	}
}

func TestLoadStepsRejectsUnqualifiedResetFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "procedure.json")
	contents := []byte(`{"steps":[{"action":"batch_reset_switch_factory_default","label":"reset","nodes":"switch-01","expected_job_state":"failed"}]}`)
	if err := os.WriteFile(path, contents, 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := loadSteps(path, "")
	if err == nil || !strings.Contains(err.Error(), "requires expected_error_contains") {
		t.Fatalf("loadSteps returned %v, expected missing failure assertion error", err)
	}
}

func TestEmbeddedProcedureGroupsPartitionAllTests(t *testing.T) {
	path := filepath.Join("..", "runtime", "procedures", "main", "vr_nvl72_full_rack_tests.json")

	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	document := procedure{}
	if err := json.Unmarshal(contents, &document); err != nil {
		t.Fatal(err)
	}

	if len(document.Groups) != 17 {
		t.Fatalf("procedure contains %d groups, expected 17", len(document.Groups))
	}

	sections := make(map[int]string, len(document.Steps))
	groupTests := 0

	for _, group := range document.Groups {
		for _, section := range group.Sections {
			if previous, found := sections[section]; found {
				t.Fatalf("section %d belongs to both %q and %q", section, previous, group.ID)
			}

			if section < 1 || section > len(document.Steps) {
				t.Fatalf("group %q references missing section %d", group.ID, section)
			}

			sections[section] = group.ID
			groupTests += len(flatten([]step{document.Steps[section-1]}))
		}
	}

	if len(sections) != len(document.Steps) {
		t.Fatalf("groups cover %d of %d procedure sections", len(sections), len(document.Steps))
	}

	if groupTests != 111 {
		t.Fatalf("groups contain %d tests, expected 111", groupTests)
	}
}

func TestEmbeddedProcedureVerifiesFabricRepairAndCredentialRefresh(t *testing.T) {
	path := filepath.Join("..", "runtime", "procedures", "main", "vr_nvl72_full_rack_tests.json")

	fabricTests, err := loadSteps(path, "switch-fabric-manager-v2")
	if err != nil {
		t.Fatal(err)
	}
	lastFabricTest := fabricTests[len(fabricTests)-1]
	if lastFabricTest.Action != "get_scale_up_fabric_status" ||
		lastFabricTest.ExpectedStatus != "RETURN_CODE_SUCCESS" ||
		len(lastFabricTest.ExpectedEnabledNodes) != 1 ||
		lastFabricTest.ExpectedEnabledNodes[0] != "switch-01" ||
		len(lastFabricTest.ExpectedDisabledNodes) != 8 {
		t.Fatalf("fabric repair lacks full-rack RMS status readback: %+v", lastFabricTest)
	}

	credentialTests, err := loadSteps(path, "switch-credential-refresh-and-readback")
	if err != nil {
		t.Fatal(err)
	}
	lastCredentialTest := credentialTests[len(credentialTests)-1]
	if lastCredentialTest.Action != "get_scale_up_fabric_state" ||
		lastCredentialTest.Nodes != "primary_switch" ||
		lastCredentialTest.ExpectedEnabled == nil ||
		!*lastCredentialTest.ExpectedEnabled {
		t.Fatalf("credential refresh lacks RMS NVUE state readback: %+v", lastCredentialTest)
	}
}

func TestEmbeddedProcedureRunsSwitchCoverageBeforeAndAfterMtlsRemoval(t *testing.T) {
	path := filepath.Join("..", "runtime", "procedures", "main", "vr_nvl72_full_rack_tests.json")

	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	document := procedure{}
	if err := json.Unmarshal(contents, &document); err != nil {
		t.Fatal(err)
	}

	tests := flatten(document.Steps)
	installIndex := -1
	unsetIndex := -1

	for index, test := range tests {
		if test.Action != "configure_switch_certificate" {
			continue
		}

		switch test.ExpectedOperation {
		case "install":
			if installIndex != -1 {
				t.Fatal("procedure installs switch mTLS more than once")
			}

			installIndex = index
		case "unset_mtls":
			if unsetIndex != -1 {
				t.Fatal("procedure unsets switch mTLS more than once")
			}

			unsetIndex = index
		}
	}

	if installIndex == -1 || unsetIndex == -1 || installIndex >= unsetIndex {
		t.Fatalf("switch mTLS install index %d must precede unset index %d", installIndex, unsetIndex)
	}

	switchActions := map[string]bool{
		"batch_get_scale_up_fabric_service_status":      true,
		"batch_set_scale_up_fabric_state":               true,
		"configure_scale_up_fabric_manager_v2":          true,
		"get_scale_up_fabric_state":                     true,
		"list_switch_firmware":                          true,
		"list_switch_system_images":                     true,
		"push_switch_firmware":                          true,
		"set_scale_up_fabric_telemetry_interface_state": true,
		"update_switch_system_image":                    true,
		"update_switch_system_password":                 true,
	}
	withMtls := map[string]bool{}
	withoutMtls := map[string]bool{}

	for index, test := range tests {
		if !switchActions[test.Action] {
			continue
		}

		switch {
		case index > installIndex && index < unsetIndex:
			if test.RMSInstance != "secure_switch" {
				t.Fatalf("mTLS step %q uses RMS instance %q", test.Label, test.RMSInstance)
			}

			withMtls[test.Action] = true
		case index > unsetIndex:
			if test.RMSInstance != "" {
				t.Fatalf("post-unset step %q uses RMS instance %q", test.Label, test.RMSInstance)
			}

			withoutMtls[test.Action] = true
		}
	}

	for action := range switchActions {
		if !withMtls[action] {
			t.Errorf("mTLS phase does not cover %q", action)
		}

		if !withoutMtls[action] {
			t.Errorf("post-unset phase does not cover %q", action)
		}
	}
}

func TestFabricV1PrecedesMtlsUnsetAndV2Retry(t *testing.T) {
	path := filepath.Join("..", "runtime", "procedures", "main", "vr_nvl72_full_rack_tests.json")
	cases := []struct {
		name  string
		group string
	}{
		{name: "complete procedure"},
		{name: "targeted mTLS removal", group: "switch-rpc-coverage-after-mtls-removal"},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			steps, err := loadSteps(path, testCase.group)
			if err != nil {
				t.Fatal(err)
			}

			v1Index, unsetIndex, v2Index := -1, -1, -1
			for index, test := range steps {
				switch {
				case test.Action == "configure_scale_up_fabric_manager":
					if v1Index != -1 || test.RMSInstance != "secure_switch" {
						t.Fatalf("unexpected V1 fabric configuration at step %d on RMS instance %q", index+1, test.RMSInstance)
					}
					v1Index = index
				case test.Action == "configure_switch_certificate" && test.ExpectedOperation == "unset_mtls":
					unsetIndex = index
				case unsetIndex >= 0 && v2Index == -1 && test.Action == "configure_scale_up_fabric_manager_v2":
					if test.RMSInstance != "" {
						t.Fatalf("post-unset V2 fabric configuration uses RMS instance %q", test.RMSInstance)
					}
					v2Index = index
				}
			}
			if v1Index < 0 || unsetIndex <= v1Index || v2Index <= unsetIndex {
				t.Fatalf("V1, mTLS unset, and V2 order is invalid: V1=%d unset=%d V2=%d", v1Index, unsetIndex, v2Index)
			}
		})
	}
}

func TestMtlsRemovalGroupRecreatesFullRunBaseline(t *testing.T) {
	path := filepath.Join("..", "runtime", "procedures", "main", "vr_nvl72_full_rack_tests.json")

	steps, err := loadSteps(path, "switch-rpc-coverage-after-mtls-removal")
	if err != nil {
		t.Fatal(err)
	}

	configuredWithMtls := false
	enabledWithMtls := false
	unsetIndex := -1
	readEnabledAfterUnset := false

	for index, test := range steps {
		switch {
		case test.Action == "configure_scale_up_fabric_manager_v2" && test.RMSInstance == "secure_switch" && test.ExpectedJobState == "completed":
			configuredWithMtls = true
		case test.Action == "batch_set_scale_up_fabric_state" && test.RMSInstance == "secure_switch" && test.Enabled:
			enabledWithMtls = true
		case test.Action == "configure_switch_certificate" && test.ExpectedOperation == "unset_mtls":
			if test.RMSInstance != "secure_switch" {
				t.Fatalf("mTLS unset uses RMS instance %q", test.RMSInstance)
			}

			unsetIndex = index
		case unsetIndex >= 0 && index > unsetIndex && test.Action == "get_scale_up_fabric_state":
			readEnabledAfterUnset = test.ExpectedEnabled != nil && *test.ExpectedEnabled
		}
	}

	if !configuredWithMtls || !enabledWithMtls || unsetIndex < 0 || !readEnabledAfterUnset {
		t.Fatalf(
			"targeted mTLS removal baseline is incomplete: configured=%t enabled=%t unset=%d read_enabled=%t",
			configuredWithMtls,
			enabledWithMtls,
			unsetIndex,
			readEnabledAfterUnset,
		)
	}
}

func TestPasswordRotationBatchRemainsParallel(t *testing.T) {
	path := filepath.Join("..", "runtime", "procedures", "main", "vr_nvl72_full_rack_tests.json")

	steps, err := loadSteps(path, "switch-password-rotation-without-mtls")
	if err != nil {
		t.Fatal(err)
	}

	groups := map[int]int{}

	for _, test := range steps {
		if test.parallelGroup != 0 {
			groups[test.parallelGroup]++
		}
	}

	if len(groups) != 1 {
		t.Fatalf("password rotation has %d parallel batches, expected 1", len(groups))
	}

	for _, count := range groups {
		if count != 3 {
			t.Fatalf("password rotation parallel batch contains %d tests, expected 3", count)
		}
	}
}
