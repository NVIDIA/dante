// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package rms_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// StepStatus is the observed state of a procedure test step.
type StepStatus string

const (
	StepStatusNotRun  StepStatus = "not_run"
	StepStatusPassed  StepStatus = "passed"
	StepStatusFailed  StepStatus = "failed"
	StepStatusSkipped StepStatus = "skipped"
)

const (
	rmsInstancePrimary      = "primary"
	rmsInstanceSecureSwitch = "secure_switch"
	rmsInstanceMixed        = "mixed"
)

// TestGroupResult groups executable procedure steps by feature and target.
type TestGroupResult struct {
	ID             string
	Label          string
	Description    string
	Scope          string
	RMSInstance    string
	Status         StepStatus
	TotalTestSteps int
	PassedTests    int
	FailedTests    int
	SkippedTests   int
	NotRunTests    int
	TestSteps      []TestStepResult
}

// TestStepResult records one executable procedure step.
type TestStepResult struct {
	Number        int
	SectionNumber int
	SectionLabel  string
	Label         string
	Description   string
	Action        string
	RMSInstance   string
	Parallel      bool
	Setup         bool
	Status        StepStatus
	Passed        bool
	Skipped       bool
	DurationMS    int64
	Message       string
}

type procedureDocument struct {
	Setups map[string][]procedureEntry `json:"setups"`
	Groups []testGroupDefinition       `json:"groups"`
	Steps  []procedureEntry            `json:"steps"`
}

type procedureEntry struct {
	Action      string           `json:"action"`
	Label       string           `json:"label"`
	Description string           `json:"description"`
	RMSInstance string           `json:"rms_instance"`
	Parallel    bool             `json:"parallel"`
	Steps       []procedureEntry `json:"steps"`
}

type procedureSection struct {
	Number      int
	Label       string
	Description string
	TestSteps   []TestStepResult
}

type testGroupDefinition struct {
	ID             string `json:"id"`
	Label          string `json:"label"`
	Description    string `json:"description"`
	Scope          string `json:"scope"`
	RMSInstance    string `json:"rms_instance"`
	Setup          string `json:"setup"`
	SectionNumbers []int  `json:"sections"`
}

var (
	numberedTestResultPattern = regexp.MustCompile(
		`^\s*\[\s*([0-9]+)/[0-9]+\]\s+.*:\s+(ok|failed|skipped) in ([^:]+)(?:: (.*))?$`,
	)
	numberedTestStartPattern = regexp.MustCompile(`^\s*\[\s*([0-9]+)/[0-9]+\]\s+`)
	testResultPattern        = regexp.MustCompile(`^\s*(ok|failed|skipped) in ([^:]+)(?:: (.*))?$`)
)

func loadProcedureTestGroups(path, selectedGroup string) ([]TestGroupResult, int, error) {
	document, sections, err := loadProcedureSections(path)
	if err != nil {
		return nil, 0, err
	}
	definitions := document.Groups
	if selectedGroup != "" {
		definitions = []testGroupDefinition{}
		for _, definition := range document.Groups {
			if definition.ID == selectedGroup {
				definitions = append(definitions, definition)
				break
			}
		}
		if len(definitions) == 0 {
			return nil, 0, fmt.Errorf("RMS test group %q is not defined by the procedure", selectedGroup)
		}
	}
	groups, err := groupProcedureSections(sections, definitions, selectedGroup == "")
	if err != nil {
		return nil, 0, err
	}
	if selectedGroup != "" {
		if err := prependGroupSetup(&groups[0], document.Setups, definitions[0].Setup); err != nil {
			return nil, 0, err
		}
		renumberTestSteps(groups)
		return groups, len(definitions[0].SectionNumbers), nil
	}
	return groups, len(sections), nil
}

func prependGroupSetup(
	group *TestGroupResult,
	setups map[string][]procedureEntry,
	setupName string,
) error {
	if setupName == "" {
		return nil
	}
	entries, ok := setups[setupName]
	if !ok {
		return fmt.Errorf("test group %q references undefined setup %q", group.ID, setupName)
	}
	setupSteps := []TestStepResult{}
	nextTestNumber := 1
	for index, entry := range entries {
		section, err := newProcedureSection(-(index + 1), entry, &nextTestNumber)
		if err != nil {
			return fmt.Errorf("parse setup %q: %w", setupName, err)
		}
		for _, step := range section.TestSteps {
			step.Setup = true
			setupSteps = append(setupSteps, step)
		}
	}

	group.TestSteps = append(setupSteps, group.TestSteps...)
	group.TotalTestSteps = len(group.TestSteps)
	group.NotRunTests = group.TotalTestSteps
	return nil
}

func loadProcedureSections(path string) (procedureDocument, []procedureSection, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return procedureDocument{}, nil, err
	}
	var document procedureDocument
	if err := json.Unmarshal(raw, &document); err != nil {
		return procedureDocument{}, nil, fmt.Errorf("parse procedure: %w", err)
	}

	if len(document.Steps) == 0 {
		return procedureDocument{}, nil, fmt.Errorf("procedure contains no test sections")
	}
	sections := make([]procedureSection, 0, len(document.Steps))
	nextTestNumber := 1
	for index, entry := range document.Steps {
		section, err := newProcedureSection(index+1, entry, &nextTestNumber)
		if err != nil {
			return procedureDocument{}, nil, err
		}
		sections = append(sections, section)
	}

	return document, sections, nil
}

func newProcedureSection(number int, entry procedureEntry, nextTestNumber *int) (procedureSection, error) {
	label := strings.TrimSpace(entry.Label)
	if label == "" {
		return procedureSection{}, fmt.Errorf("procedure section %d is missing label", number)
	}
	section := procedureSection{
		Number:      number,
		Label:       label,
		Description: entry.Description,
		TestSteps:   []TestStepResult{},
	}
	if err := appendTestSteps(
		&section.TestSteps,
		entry,
		section,
		strings.TrimSpace(entry.RMSInstance),
		entry.Parallel,
		nextTestNumber,
	); err != nil {
		return procedureSection{}, err
	}
	if len(section.TestSteps) == 0 {
		return procedureSection{}, fmt.Errorf("procedure section %d contains no executable test steps", number)
	}
	return section, nil
}

func appendTestSteps(
	results *[]TestStepResult,
	entry procedureEntry,
	section procedureSection,
	inheritedRMSInstance string,
	inheritedParallel bool,
	nextTestNumber *int,
) error {
	rmsInstance := strings.TrimSpace(entry.RMSInstance)
	if rmsInstance == "" {
		rmsInstance = inheritedRMSInstance
	}
	if rmsInstance == "" {
		rmsInstance = rmsInstancePrimary
	}
	parallel := inheritedParallel || entry.Parallel
	if len(entry.Steps) > 0 {
		for _, child := range entry.Steps {
			if err := appendTestSteps(
				results,
				child,
				section,
				rmsInstance,
				parallel,
				nextTestNumber,
			); err != nil {
				return err
			}
		}
		return nil
	}
	if strings.TrimSpace(entry.Action) == "" {
		return fmt.Errorf("procedure test %d is missing action", *nextTestNumber)
	}
	if strings.TrimSpace(entry.Label) == "" {
		return fmt.Errorf("procedure test %d is missing label", *nextTestNumber)
	}
	if rmsInstance != rmsInstancePrimary && rmsInstance != rmsInstanceSecureSwitch {
		return fmt.Errorf("procedure test %d uses unsupported RMS instance %q", *nextTestNumber, rmsInstance)
	}
	*results = append(*results, TestStepResult{
		Number:        *nextTestNumber,
		SectionNumber: section.Number,
		SectionLabel:  section.Label,
		Action:        entry.Action,
		Label:         entry.Label,
		Description:   entry.Description,
		RMSInstance:   rmsInstance,
		Parallel:      parallel,
		Status:        StepStatusNotRun,
	})
	*nextTestNumber = *nextTestNumber + 1
	return nil
}

func groupProcedureSections(
	sections []procedureSection,
	definitions []testGroupDefinition,
	requireCompleteCoverage bool,
) ([]TestGroupResult, error) {
	sectionsByNumber := make(map[int]procedureSection, len(sections))
	for _, section := range sections {
		if _, ok := sectionsByNumber[section.Number]; ok {
			return nil, fmt.Errorf("procedure section %d is duplicated", section.Number)
		}
		sectionsByNumber[section.Number] = section
	}

	assignedSections := make(map[int]string, len(sections))
	groupIDs := make(map[string]struct{}, len(definitions))
	groups := make([]TestGroupResult, 0, len(definitions))
	for _, definition := range definitions {
		if strings.TrimSpace(definition.ID) == "" {
			return nil, fmt.Errorf("test group ID is required")
		}
		if _, ok := groupIDs[definition.ID]; ok {
			return nil, fmt.Errorf("test group ID %q is duplicated", definition.ID)
		}
		groupIDs[definition.ID] = struct{}{}
		group := TestGroupResult{
			ID:          definition.ID,
			Label:       definition.Label,
			Description: definition.Description,
			Scope:       definition.Scope,
			RMSInstance: definition.RMSInstance,
			Status:      StepStatusNotRun,
			TestSteps:   []TestStepResult{},
		}
		for _, sectionNumber := range definition.SectionNumbers {
			section, ok := sectionsByNumber[sectionNumber]
			if !ok {
				return nil, fmt.Errorf("test group %q references missing procedure section %d", definition.ID, sectionNumber)
			}
			if existingGroup, ok := assignedSections[sectionNumber]; ok {
				return nil, fmt.Errorf(
					"procedure section %d is assigned to test groups %q and %q",
					sectionNumber,
					existingGroup,
					definition.ID,
				)
			}
			assignedSections[sectionNumber] = definition.ID
			for _, testStep := range section.TestSteps {
				if definition.RMSInstance != rmsInstanceMixed && testStep.RMSInstance != definition.RMSInstance {
					return nil, fmt.Errorf(
						"test group %q expects RMS instance %q but procedure test %d uses %q",
						definition.ID,
						definition.RMSInstance,
						testStep.Number,
						testStep.RMSInstance,
					)
				}
				group.TestSteps = append(group.TestSteps, testStep)
			}
		}
		group.TotalTestSteps = len(group.TestSteps)
		group.NotRunTests = group.TotalTestSteps
		groups = append(groups, group)
	}

	if requireCompleteCoverage && len(assignedSections) != len(sections) {
		missing := make([]string, 0, len(sections)-len(assignedSections))
		for _, section := range sections {
			if _, ok := assignedSections[section.Number]; !ok {
				missing = append(missing, strconv.Itoa(section.Number))
			}
		}
		return nil, fmt.Errorf("procedure sections are not assigned to a test group: %s", strings.Join(missing, ", "))
	}
	return groups, nil
}

func renumberTestSteps(groups []TestGroupResult) {
	number := 1
	for groupIndex := range groups {
		for stepIndex := range groups[groupIndex].TestSteps {
			groups[groupIndex].TestSteps[stepIndex].Number = number
			number++
		}
	}
}

func applyTestLog(testGroups []TestGroupResult, logPath string) error {
	file, err := os.Open(logPath)
	if err != nil {
		return err
	}
	defer file.Close()

	currentTest := 0
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)

	for scanner.Scan() {
		line, ok := runnerLogLine(scanner.Text())
		if !ok {
			continue
		}
		if matches := numberedTestResultPattern.FindStringSubmatch(line); matches != nil {
			number, err := strconv.Atoi(matches[1])
			if err != nil {
				return fmt.Errorf("parse procedure test number %q: %w", matches[1], err)
			}
			if err := setTestResult(testGroups, number, matches[2], matches[3], matches[4]); err != nil {
				return err
			}

			continue
		}
		if matches := numberedTestStartPattern.FindStringSubmatch(line); matches != nil {
			number, err := strconv.Atoi(matches[1])
			if err != nil {
				return fmt.Errorf("parse procedure test number %q: %w", matches[1], err)
			}
			currentTest = number

			continue
		}
		if matches := testResultPattern.FindStringSubmatch(line); matches != nil && currentTest > 0 {
			if err := setTestResult(testGroups, currentTest, matches[1], matches[2], matches[3]); err != nil {
				return err
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read compose log: %w", err)
	}
	return nil
}

func runnerLogLine(line string) (string, bool) {
	separator := strings.Index(line, "|")
	if separator < 0 {
		return line, true
	}
	if !strings.Contains(line[:separator], runnerService) {
		return "", false
	}
	return line[separator+1:], true
}

func setTestResult(testGroups []TestGroupResult, number int, outcome, duration, message string) error {
	test, ok := findTestStep(testGroups, number)
	if !ok {
		return fmt.Errorf(
			"runner reported procedure test %d outside range 1..%d",
			number,
			countTestSteps(testGroups),
		)
	}
	elapsed, err := time.ParseDuration(strings.TrimSpace(duration))
	if err != nil {
		return fmt.Errorf("parse duration for procedure test %d: %w", number, err)
	}
	test.DurationMS = elapsed.Milliseconds()
	test.Message = strings.TrimSpace(message)

	switch outcome {
	case "ok":
		test.Status = StepStatusPassed
		test.Passed = true
		test.Skipped = false
	case "failed":
		test.Status = StepStatusFailed
		test.Passed = false
		test.Skipped = false
	case "skipped":
		test.Status = StepStatusSkipped
		test.Passed = false
		test.Skipped = true
	default:
		return fmt.Errorf("runner reported unsupported outcome %q for procedure test %d", outcome, number)
	}

	return nil
}

func findTestStep(testGroups []TestGroupResult, number int) (*TestStepResult, bool) {
	for groupIndex := range testGroups {
		for testStepIndex := range testGroups[groupIndex].TestSteps {
			testStep := &testGroups[groupIndex].TestSteps[testStepIndex]
			if testStep.Number == number {
				return testStep, true
			}
		}
	}
	return nil, false
}

func countTestSteps(testGroups []TestGroupResult) int {
	total := 0
	for _, testGroup := range testGroups {
		total += len(testGroup.TestSteps)
	}
	return total
}

func summarizeTestGroups(result *Result) {
	result.TotalTestGroups = len(result.TestGroups)
	result.TotalTestSteps = 0
	result.PassedTests = 0
	result.FailedTests = 0
	result.SkippedTests = 0
	result.NotRunTests = 0
	for groupIndex := range result.TestGroups {
		testGroup := &result.TestGroups[groupIndex]
		testGroup.TotalTestSteps = len(testGroup.TestSteps)
		testGroup.PassedTests = 0
		testGroup.FailedTests = 0
		testGroup.SkippedTests = 0
		testGroup.NotRunTests = 0
		for _, testStep := range testGroup.TestSteps {
			switch testStep.Status {
			case StepStatusPassed:
				testGroup.PassedTests++
				result.PassedTests++
			case StepStatusFailed:
				testGroup.FailedTests++
				result.FailedTests++
			case StepStatusSkipped:
				testGroup.SkippedTests++
				result.SkippedTests++
			case StepStatusNotRun:
				testGroup.NotRunTests++
				result.NotRunTests++
			}
		}
		result.TotalTestSteps += testGroup.TotalTestSteps
		testGroup.Status = aggregateTestGroupStatus(*testGroup)
	}
}

func aggregateTestGroupStatus(testGroup TestGroupResult) StepStatus {
	if testGroup.FailedTests > 0 {
		return StepStatusFailed
	}
	if testGroup.NotRunTests > 0 {
		return StepStatusNotRun
	}
	if testGroup.PassedTests > 0 {
		return StepStatusPassed
	}
	return StepStatusSkipped
}
