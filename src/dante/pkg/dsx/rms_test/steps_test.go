// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package rms_test

import (
	"os"
	"path/filepath"
	"testing"

	"gotest.tools/v3/assert"
)

func TestGroupProcedureSectionsSeparatesFeatureAndRMSInstance(t *testing.T) {
	path := filepath.Join(t.TempDir(), "procedure.json")
	procedure := `{
  "groups": [
    {"id":"primary","label":"Primary","scope":"primary_rms","rms_instance":"primary","sections":[1,3]},
    {"id":"secure-switch","label":"Secure switch","scope":"secure_switch","rms_instance":"secure_switch","sections":[2]}
  ],
  "steps": [
    {"action":"reset_sim","label":"setup","description":"reset state"},
    {"action":"create_nodes","rms_instance":"secure_switch","label":"secure registration"},
    {"label":"parallel reads","parallel":true,"steps":[
      {"action":"get_power_state","label":"read one"},
      {"action":"get_power_state","label":"read two"}
    ]}
  ]
}`
	assert.NilError(t, os.WriteFile(path, []byte(procedure), 0o644))
	_, sections, err := loadProcedureSections(path)
	assert.NilError(t, err)

	definitions := []testGroupDefinition{
		{
			ID:             "primary",
			Label:          "Primary",
			Scope:          "primary_rms",
			RMSInstance:    rmsInstancePrimary,
			SectionNumbers: []int{1, 3},
		},
		{
			ID:             "secure-switch",
			Label:          "Secure switch",
			Scope:          "secure_switch",
			RMSInstance:    rmsInstanceSecureSwitch,
			SectionNumbers: []int{2},
		},
	}
	testGroups, err := groupProcedureSections(sections, definitions, true)
	assert.NilError(t, err)
	assert.Equal(t, len(testGroups), 2)
	assert.Equal(t, testGroups[0].TotalTestSteps, 3)
	assert.Equal(t, testGroups[0].TestSteps[0].Number, 1)
	assert.Equal(t, testGroups[0].TestSteps[1].Number, 3)
	assert.Equal(t, testGroups[0].TestSteps[1].SectionNumber, 3)
	assert.Assert(t, testGroups[0].TestSteps[1].Parallel)
	assert.Equal(t, testGroups[1].RMSInstance, rmsInstanceSecureSwitch)
	assert.Equal(t, testGroups[1].TestSteps[0].Number, 2)
	assert.Equal(t, testGroups[1].TestSteps[0].RMSInstance, rmsInstanceSecureSwitch)
}

func TestGroupProcedureSectionsRejectsRMSInstanceMismatch(t *testing.T) {
	sections := []procedureSection{{
		Number: 1,
		TestSteps: []TestStepResult{{
			Number:      1,
			RMSInstance: rmsInstanceSecureSwitch,
		}},
	}}
	definitions := []testGroupDefinition{{
		ID:             "switch-without-mtls",
		RMSInstance:    rmsInstancePrimary,
		SectionNumbers: []int{1},
	}}

	_, err := groupProcedureSections(sections, definitions, true)
	assert.ErrorContains(t, err, "expects RMS instance \"primary\"")
}

func TestGroupProcedureSectionsAllowsExplicitMixedRMSInstances(t *testing.T) {
	sections := []procedureSection{
		{Number: 1, TestSteps: []TestStepResult{{Number: 1, RMSInstance: rmsInstanceSecureSwitch}}},
		{Number: 2, TestSteps: []TestStepResult{{Number: 2, RMSInstance: rmsInstancePrimary}}},
	}
	definitions := []testGroupDefinition{{
		ID:             "mtls-transition",
		RMSInstance:    rmsInstanceMixed,
		SectionNumbers: []int{1, 2},
	}}

	groups, err := groupProcedureSections(sections, definitions, true)
	assert.NilError(t, err)
	assert.Equal(t, groups[0].RMSInstance, rmsInstanceMixed)
	assert.Equal(t, groups[0].TestSteps[0].RMSInstance, rmsInstanceSecureSwitch)
	assert.Equal(t, groups[0].TestSteps[1].RMSInstance, rmsInstancePrimary)
}

func TestLoadProcedureTestGroupsSelectsAndRenumbersOneGroup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "procedure.json")
	procedure := `{
  "groups": [
    {"id":"first","label":"First","scope":"rack","rms_instance":"primary","sections":[1]},
    {"id":"second","label":"Second","scope":"rack","rms_instance":"primary","sections":[2]}
  ],
  "steps": [
    {"action":"reset_sim","label":"setup"},
    {"label":"reads","steps":[
      {"action":"get_power_state","label":"read one"},
      {"action":"get_power_state","label":"read two"}
    ]}
  ]
}`
	assert.NilError(t, os.WriteFile(path, []byte(procedure), 0o644))

	groups, sectionCount, err := loadProcedureTestGroups(path, "second")
	assert.NilError(t, err)
	assert.Equal(t, sectionCount, 1)
	assert.Equal(t, len(groups), 1)
	assert.Equal(t, groups[0].ID, "second")
	assert.Equal(t, len(groups[0].TestSteps), 2)
	assert.Equal(t, groups[0].TestSteps[0].Number, 1)
	assert.Equal(t, groups[0].TestSteps[1].Number, 2)
}

func TestLoadProcedureTestGroupsPrependsNamedSetup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "procedure.json")
	procedure := `{
  "setups": {
    "primary_inventory": [
      {"action":"reset_sim","label":"reset rack"},
      {"action":"create_nodes","label":"register inventory"}
    ]
  },
  "groups": [
    {"id":"power","label":"Power","scope":"rack","rms_instance":"primary","setup":"primary_inventory","sections":[1]}
  ],
  "steps": [
    {"action":"get_power_state","label":"read power"}
  ]
}`
	assert.NilError(t, os.WriteFile(path, []byte(procedure), 0o644))

	groups, sectionCount, err := loadProcedureTestGroups(path, "power")
	assert.NilError(t, err)
	assert.Equal(t, sectionCount, 1)
	assert.Equal(t, len(groups), 1)
	assert.Equal(t, len(groups[0].TestSteps), 3)
	assert.Equal(t, groups[0].TestSteps[0].Number, 1)
	assert.Equal(t, groups[0].TestSteps[0].Action, "reset_sim")
	assert.Assert(t, groups[0].TestSteps[0].Setup)
	assert.Equal(t, groups[0].TestSteps[1].Number, 2)
	assert.Assert(t, groups[0].TestSteps[1].Setup)
	assert.Equal(t, groups[0].TestSteps[2].Number, 3)
	assert.Assert(t, !groups[0].TestSteps[2].Setup)
}

func TestLoadProcedureTestGroupsRejectsUnknownSetup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "procedure.json")
	procedure := `{
  "groups": [
    {"id":"power","label":"Power","scope":"rack","rms_instance":"primary","setup":"missing","sections":[1]}
  ],
  "steps": [
    {"action":"get_power_state","label":"read power"}
  ]
}`
	assert.NilError(t, os.WriteFile(path, []byte(procedure), 0o644))

	_, _, err := loadProcedureTestGroups(path, "power")
	assert.ErrorContains(t, err, "references undefined setup")
}

func TestEmbeddedProcedureHasOneVersionCheckAnd109Tests(t *testing.T) {
	req := validRequest(t.TempDir())
	req.RuntimeDir = filepath.Join(t.TempDir(), "runtime")
	runtimePath, _, err := stageRuntime(req)
	assert.NilError(t, err)

	groups, sectionCount, err := loadProcedureTestGroups(
		filepath.Join(runtimePath, filepath.FromSlash(procedurePath)),
		"",
	)
	assert.NilError(t, err)
	assert.Equal(t, sectionCount, 66)
	assert.Equal(t, len(groups), 17)

	testCount := 0
	versionChecks := 0
	for _, group := range groups {
		for _, testStep := range group.TestSteps {
			testCount++
			if testStep.Action == "get_version" {
				versionChecks++
			}
		}
	}
	assert.Equal(t, testCount, 109)
	assert.Equal(t, versionChecks, 1)
}

func TestApplyTestLogRecordsGroupedSequentialAndParallelOutcomes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "compose.log")
	logText := `unrelated-service-1  |   [ 1/4] unrelated output
rms-test-runner-1  |   [ 1/4] reset
rms-test-runner-1  |       ok in 12ms
rms-test-runner-1  |   [2-3/4] sequential reads
rms-test-runner-1  |   [2/4] read one
rms-test-runner-1  |       skipped in 1ms: not supported by target
rms-test-runner-1  |   [3/4] read two
rms-test-runner-1  |       ok in 8ms
rms-test-runner-1  |   [4-4/4] parallel reads (parallel, 1 test)
rms-test-runner-1  |       [4/4] read all
rms-test-runner-1  |       [4/4] read all: failed in 1.25s
`
	assert.NilError(t, os.WriteFile(path, []byte(logText), 0o644))
	testGroups := []TestGroupResult{
		{
			ID: "primary",
			TestSteps: []TestStepResult{
				{Number: 1, Status: StepStatusNotRun},
				{Number: 2, Status: StepStatusNotRun},
				{Number: 3, Status: StepStatusNotRun},
			},
		},
		{
			ID:        "secure-switch",
			TestSteps: []TestStepResult{{Number: 4, Status: StepStatusNotRun}},
		},
	}

	assert.NilError(t, applyTestLog(testGroups, path))
	assert.Equal(t, testGroups[0].TestSteps[0].Status, StepStatusPassed)
	assert.Equal(t, testGroups[0].TestSteps[0].DurationMS, int64(12))
	assert.Equal(t, testGroups[0].TestSteps[1].Status, StepStatusSkipped)
	assert.Equal(t, testGroups[0].TestSteps[1].Message, "not supported by target")
	assert.Equal(t, testGroups[0].TestSteps[2].Status, StepStatusPassed)
	assert.Equal(t, testGroups[1].TestSteps[0].Status, StepStatusFailed)
	assert.Equal(t, testGroups[1].TestSteps[0].DurationMS, int64(1250))

	result := Result{TestGroups: testGroups}
	summarizeTestGroups(&result)
	assert.Equal(t, result.TotalTestGroups, 2)
	assert.Equal(t, result.TotalTestSteps, 4)
	assert.Equal(t, result.PassedTests, 2)
	assert.Equal(t, result.FailedTests, 1)
	assert.Equal(t, result.SkippedTests, 1)
	assert.Equal(t, result.NotRunTests, 0)
	assert.Equal(t, result.TestGroups[0].Status, StepStatusPassed)
	assert.Equal(t, result.TestGroups[1].Status, StepStatusFailed)
}

func TestApplyTestLogRejectsOutOfRangeTest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "compose.log")
	assert.NilError(t, os.WriteFile(path, []byte("  [2/2] unexpected: ok in 1ms\n"), 0o644))
	testGroups := []TestGroupResult{{
		ID:        "primary",
		TestSteps: []TestStepResult{{Number: 1, Status: StepStatusNotRun}},
	}}
	err := applyTestLog(testGroups, path)
	assert.ErrorContains(t, err, "outside range 1..1")
}
