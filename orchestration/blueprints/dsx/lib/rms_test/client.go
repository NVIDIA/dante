// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package rms_test builds, deploys, tests, and removes the focused RMS test stack.
package rms_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
)

const (
	composeFileName         = "compose.yaml"
	procedurePath           = "procedures/main/vr_nvl72_full_rack_tests.json"
	runtimeConfigPath       = "configs/vr_nvl72_42_racks.yaml"
	runtimeDeployConfigPath = "configs/vr_nvl72_42_racks.json"
	runnerService           = "rms-test-runner"
	defaultRunnerImage      = "dante-local-run:latest"
	defaultRMSImage         = "rms-test-service:local"
	defaultDeviceImage      = "rms-test-device-environment:local"
	minimumRackIndex        = 1
	maximumRackIndex        = 42
)

var composeProjectPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]*$`)

// Request identifies the RMS source checkout and rack selected for one lifecycle operation.
type Request struct {
	ImageRegistry                                               cachetypes.Config
	DanteSourcePath, DeviceSourcePath, DeviceRevision, Platform string
	RuntimeDir                                                  string
	RMSPath                                                     string
	RMSRevision                                                 string
	RackProfile                                                 string
	RackIndex                                                   int
	RackLabel                                                   string
	RackName                                                    string
	RackID                                                      string
	ProjectName                                                 string
	OutputDir                                                   string
	RuntimeManifestPath                                         string
	Timeout                                                     time.Duration
	TestGroup                                                   string
}

// BuildResult records source identity and RMS image-build artifacts.
type BuildResult struct {
	Executed        bool
	Built           bool
	RuntimeSHA256   string
	RMSRevision     string
	ProcedureSHA256 string
	ConfigSHA256    string
	RuntimeManifest string
	BuildLog        string
}

// DeployResult records the running Compose stack identity.
type DeployResult struct {
	Executed        bool
	Deployed        bool
	ProjectName     string
	RuntimeManifest string
	DeployLog       string
	DiagnosticsLog  string
}

// DestroyResult records Compose stack cleanup.
type DestroyResult struct {
	Executed        bool
	Destroyed       bool
	ProjectName     string
	RuntimeManifest string
	DestroyLog      string
}

// Result records immutable source identity and report artifacts for one test run.
type Result struct {
	Executed               bool
	Passed                 bool
	TestGroup              string
	TotalTestGroups        int
	TotalProcedureSections int
	TotalTestSteps         int
	PassedTests            int
	FailedTests            int
	SkippedTests           int
	NotRunTests            int
	TestGroups             []TestGroupResult
	RuntimeSHA256          string
	RMSRevision            string
	DeviceRevision         string
	RMSImage               string
	DeviceImage            string
	RunnerImage            string
	ProcedurePath          string
	ProcedureSHA256        string
	ConfigPath             string
	ConfigSHA256           string
	ComposeLog             string
	DiagnosticsLog         string
}

// Client executes a local Docker Compose integration run.
type Client struct{}

// NewClient returns an RMS test client.
func NewClient() Client { return Client{} }

// Run executes the complete procedure or one selected group against a fresh stack.
func (Client) Run(parent context.Context, req Request) (Result, error) {
	result := newRunResult(req)
	if err := validateRequest(req); err != nil {
		return result, err
	}

	ctx, cancel := context.WithTimeout(parent, requestTimeout(req, 4*time.Hour))
	defer cancel()

	manifest := runtimeManifest{}
	if dante_exec.DefaultExecMode != "dry-run" {
		var err error
		manifest, err = validateRuntime(ctx, req)
		if err != nil {
			return result, err
		}
		result.RuntimeSHA256 = manifest.RuntimeSHA256
		result.RMSRevision = manifest.RMSRevision
		result.ProcedureSHA256 = manifest.ProcedureSHA256
		result.ConfigSHA256 = manifest.ConfigSHA256

		runtime, err := runtimePath(req)
		if err != nil {
			return result, err
		}
		procedure := filepath.Join(runtime, filepath.FromSlash(procedurePath))
		result.TestGroups, result.TotalProcedureSections, err = loadProcedureTestGroups(procedure, req.TestGroup)
		if err != nil {
			return result, fmt.Errorf("load RMS test procedure groups %s: %w", procedure, err)
		}
		summarizeTestGroups(&result)
		if err := os.MkdirAll(req.OutputDir, 0o755); err != nil {
			return result, fmt.Errorf("create RMS test output directory: %w", err)
		}
	}
	logTestGroupPlan(result.TestGroups)

	runtime, err := runtimePath(req)
	if err != nil {
		return result, err
	}
	baseArgs := composeArgs(req.ProjectName)
	environment := composeEnvironment(req, runtime, manifest)

	resetArgs := append(append([]string{}, baseArgs...), "--profile", "runner", "down", "--volumes", "--remove-orphans")
	if resetErr := runLoggedCommand(ctx, req, runtime, environment, resetArgs, result.ComposeLog, false); resetErr != nil {
		return result, fmt.Errorf("reset RMS test stack: %w", resetErr)
	}

	startArgs := append(append([]string{}, baseArgs...), "up", "--detach", "--no-build", "--wait")
	if startErr := runLoggedCommand(ctx, req, runtime, environment, startArgs, result.ComposeLog, true); startErr != nil {
		return result, fmt.Errorf("start fresh RMS test stack: %w", startErr)
	}

	runArgs := append(
		append([]string{}, baseArgs...),
		"--profile",
		"runner",
		"run",
		"--rm",
		"--no-deps",
		runnerService,
	)

	var composeStdout = io.Discard
	var composeStderr = io.Discard
	var composeFile *os.File
	if dante_exec.DefaultExecMode != "dry-run" {
		var err error
		composeFile, err = os.OpenFile(result.ComposeLog, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return result, fmt.Errorf("create RMS test log: %w", err)
		}
		defer composeFile.Close()
		composeStdout, composeStderr = composeLogWriters(composeFile)
	}

	run := dante_exec.CommandContext(ctx, "docker", runArgs...)
	run.Dir = runtime
	run.Env = environment
	run.Stdout = composeStdout
	run.Stderr = composeStderr
	runErr := run.Run()
	result.Executed = dante_exec.DefaultExecMode != "dry-run"

	var reportErr error
	if result.Executed {
		if err := composeFile.Sync(); err != nil {
			reportErr = fmt.Errorf("sync RMS test log: %w", err)
		} else if err := applyTestLog(result.TestGroups, result.ComposeLog); err != nil {
			reportErr = fmt.Errorf("collect RMS test results: %w", err)
		}
		summarizeTestGroups(&result)
		logTestGroupResults(result.TestGroups)
		if runErr == nil && reportErr == nil && result.NotRunTests > 0 {
			reportErr = fmt.Errorf(
				"runner exited successfully without reporting %d of %d test steps",
				result.NotRunTests,
				result.TotalTestSteps,
			)
		}
	}
	result.Passed = runErr == nil &&
		reportErr == nil &&
		result.FailedTests == 0 &&
		result.NotRunTests == 0 &&
		result.Executed

	var diagnosticsErr error
	if runErr != nil && result.Executed {
		diagnosticsCtx, cancelDiagnostics := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancelDiagnostics()
		diagnosticsErr = captureDiagnostics(diagnosticsCtx, req, environment, baseArgs, result.DiagnosticsLog)
	}
	if runErr != nil || reportErr != nil {
		return result, fmt.Errorf("run RMS test procedure: %w", errors.Join(runErr, reportErr, diagnosticsErr))
	}
	return result, nil
}

func newRunResult(req Request) Result {
	testGroups := []TestGroupResult{}
	if req.TestGroup != "" {
		testGroups = append(testGroups, TestGroupResult{ID: req.TestGroup, Status: StepStatusNotRun})
	}

	logName := "test.log"
	diagnosticsName := "diagnostics.log"
	if req.TestGroup != "" {
		logName = "test-" + req.TestGroup + ".log"
		diagnosticsName = "diagnostics-" + req.TestGroup + ".log"
	}

	_, attempt := log.GetTaskContext()
	if attempt > 0 {
		logName = addAttemptSuffix(logName, attempt)
		diagnosticsName = addAttemptSuffix(diagnosticsName, attempt)
	}

	return Result{
		TotalTestGroups: len(testGroups),
		TestGroups:      testGroups,
		TestGroup:       req.TestGroup,
		RuntimeSHA256:   "",
		RMSRevision:     strings.TrimSpace(req.RMSRevision),
		ProcedurePath:   procedurePath,
		ConfigPath:      runtimeConfigPath,
		ComposeLog:      filepath.Join(req.OutputDir, logName),
		DiagnosticsLog:  filepath.Join(req.OutputDir, diagnosticsName),
	}
}

func addAttemptSuffix(name string, attempt int) string {
	extension := filepath.Ext(name)
	base := strings.TrimSuffix(name, extension)
	return fmt.Sprintf("%s-attempt-%d%s", base, attempt, extension)
}

func logTestGroupPlan(testGroups []TestGroupResult) {
	for _, testGroup := range testGroups {
		log.Notice(
			"RMS test group planned",
			"group", testGroup.ID,
			"scope", testGroup.Scope,
			"rms_instance", testGroup.RMSInstance,
			"test_steps", testGroup.TotalTestSteps,
		)
	}
}

func logTestGroupResults(testGroups []TestGroupResult) {
	for _, testGroup := range testGroups {
		log.Notice(
			"RMS test group completed",
			"group", testGroup.ID,
			"scope", testGroup.Scope,
			"rms_instance", testGroup.RMSInstance,
			"status", testGroup.Status,
			"passed", testGroup.PassedTests,
			"failed", testGroup.FailedTests,
			"skipped", testGroup.SkippedTests,
			"not_run", testGroup.NotRunTests,
		)
	}
}

func validateRequest(req Request) error {
	paths := []struct {
		name  string
		value string
	}{
		{name: "RMS test runtime", value: req.RuntimeDir},
		{name: "RMS", value: req.RMSPath},
		{name: "output", value: req.OutputDir},
	}
	for _, path := range paths {
		if strings.TrimSpace(path.value) == "" {
			return fmt.Errorf("%s path is required", path.name)
		}
	}
	revisions := []struct {
		name  string
		value string
	}{{name: "RMS", value: req.RMSRevision}}
	for _, revision := range revisions {
		if strings.TrimSpace(revision.value) == "" {
			return fmt.Errorf("%s revision is required", revision.name)
		}
	}
	if req.RackProfile != "vr_nvl72" {
		return fmt.Errorf("rack_profile must be vr_nvl72")
	}
	if req.RackIndex < minimumRackIndex || req.RackIndex > maximumRackIndex {
		return fmt.Errorf("rack_index must be between %d and %d", minimumRackIndex, maximumRackIndex)
	}

	expectedLabel, expectedName, expectedID := rackIdentity(req.RackIndex)
	identities := []struct {
		name     string
		actual   string
		expected string
	}{
		{name: "rack_id", actual: req.RackID, expected: expectedID},
		{name: "rack_label", actual: req.RackLabel, expected: expectedLabel},
		{name: "rack_name", actual: req.RackName, expected: expectedName},
	}
	for _, identity := range identities {
		if strings.TrimSpace(identity.actual) == "" {
			return fmt.Errorf("%s is required", identity.name)
		}
		if identity.actual != identity.expected {
			return fmt.Errorf("%s must be %q for rack_index %d", identity.name, identity.expected, req.RackIndex)
		}
	}
	if !composeProjectPattern.MatchString(req.ProjectName) {
		return fmt.Errorf("compose_project must match %s", composeProjectPattern.String())
	}
	if req.TestGroup != "" && !composeProjectPattern.MatchString(req.TestGroup) {
		return fmt.Errorf("test_group must match %s", composeProjectPattern.String())
	}
	return nil
}

func rackIdentity(index int) (label, name, id string) {
	return fmt.Sprintf("lab-vera-rubin-rack-%02d", index),
		fmt.Sprintf("rack-%02d", index),
		fmt.Sprintf("00000000-0000-4000-8000-%012d", index)
}

func validateSourceCheckouts(ctx context.Context, req Request) (runtimeManifest, error) {
	manifest := runtimeManifest{}
	var err error
	runtime, digest, err := stageRuntime(req)
	if err != nil {
		return manifest, err
	}

	manifest.RuntimeSHA256 = digest

	if req.ImageRegistry.Enabled() {
		manifest.RMSRevision = req.RMSRevision
	} else {
		manifest.RMSRevision, err = validateCheckout(ctx, "RMS", req.RMSPath, req.RMSRevision)
		if err != nil {
			return manifest, err
		}
	}

	manifest.ProcedureSHA256, err = fileSHA256(filepath.Join(runtime, filepath.FromSlash(procedurePath)))
	if err != nil {
		return manifest, fmt.Errorf("hash RMS test procedure: %w", err)
	}

	manifest.ConfigSHA256, err = fileSHA256(filepath.Join(runtime, filepath.FromSlash(runtimeConfigPath)))
	if err != nil {
		return manifest, fmt.Errorf("hash RMS test runtime configuration: %w", err)
	}

	manifest.RunnerImageID, err = resolveRunnerImage(ctx, requestedRunnerImage())
	if err != nil {
		return manifest, err
	}

	manifest.DeviceEnvironmentImageID, err = resolveLocalImage(ctx, "RMS test device-environment", requestedDeviceEnvironmentImage())
	if err != nil {
		return manifest, err
	}

	return manifest, nil
}

func requestedRunnerImage() string {
	if value := strings.TrimSpace(os.Getenv("DANTE_RMS_TEST_RUNNER_IMAGE")); value != "" {
		return value
	}
	return defaultRunnerImage
}

func requestedRMSImage() string {
	if value := strings.TrimSpace(os.Getenv("RMS_TEST_RMS_IMAGE")); value != "" {
		return value
	}
	return defaultRMSImage
}

func requestedDeviceEnvironmentImage() string {
	if value := strings.TrimSpace(os.Getenv("RMS_TEST_DEVICE_ENVIRONMENT_IMAGE")); value != "" {
		return value
	}
	return defaultDeviceImage
}

func resolveRunnerImage(ctx context.Context, image string) (string, error) {
	id, err := resolveLocalImage(ctx, "RMS test runner", image)
	if err != nil {
		return "", fmt.Errorf("%w; build it with just container-blueprint dsx before running the RMS workflow", err)
	}
	return id, nil
}

func resolveLocalImage(ctx context.Context, name, image string) (string, error) {
	command := dante_exec.CommandContext(ctx, "docker", "image", "inspect", "--format", "{{.Id}}", image)
	output, err := command.Output()
	if err != nil {
		return "", fmt.Errorf("resolve %s image %s: %w", name, image, err)
	}
	id := strings.TrimSpace(string(output))
	if id == "" {
		return "", fmt.Errorf("resolve %s image %s: docker returned an empty image ID", name, image)
	}

	return id, nil
}

func validateCheckout(ctx context.Context, name, path, expectedRevision string) (string, error) {
	head := dante_exec.CommandContext(ctx, "git", "-C", path, "rev-parse", "HEAD")
	output, err := head.Output()
	if err != nil {
		return "", fmt.Errorf("resolve %s revision: %w", name, err)
	}

	actualRevision := strings.TrimSpace(string(output))
	expected := dante_exec.CommandContext(
		ctx,
		"git",
		"-C",
		path,
		"rev-parse",
		"--verify",
		strings.TrimSpace(expectedRevision)+"^{commit}",
	)
	expectedOutput, err := expected.Output()
	if err != nil {
		return actualRevision, fmt.Errorf("resolve required %s revision %s: %w", name, expectedRevision, err)
	}
	resolvedExpected := strings.TrimSpace(string(expectedOutput))
	if actualRevision != resolvedExpected {
		return actualRevision, fmt.Errorf("%s checkout is at %s, required %s", name, actualRevision, resolvedExpected)
	}
	status := dante_exec.CommandContext(ctx, "git", "-C", path, "status", "--porcelain", "--untracked-files=all")
	statusOutput, err := status.Output()
	if err != nil {
		return actualRevision, fmt.Errorf("inspect %s checkout: %w", name, err)
	}
	if strings.TrimSpace(string(statusOutput)) != "" {
		return actualRevision, fmt.Errorf("%s checkout has local changes or untracked files", name)
	}
	return actualRevision, nil
}

func fileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func composeArgs(project string) []string {
	return []string{"compose", "--project-name", project, "-f", composeFileName}
}

func composeEnvironment(req Request, runtime string, manifests ...runtimeManifest) []string {
	values := map[string]string{
		"DANTE_RMS_TEST_RUNNER_IMAGE":       requestedRunnerImage(),
		"RACK_MANAGEMENT_SERVICE_REPO":      req.RMSPath,
		"RMS_TEST_DEVICE_ENVIRONMENT_IMAGE": requestedDeviceEnvironmentImage(),
		"RMS_TEST_RMS_IMAGE":                requestedRMSImage(),
		"RMS_TEST_RUNTIME_DIR":              runtime,
		"RMS_TEST_RACK_ID":                  req.RackID,
		"RMS_TEST_RACK_INDEX":               strconv.Itoa(req.RackIndex),
		"RMS_TEST_RACK_LABEL":               req.RackLabel,
		"RMS_TEST_RACK_NAME":                req.RackName,
		"RMS_TEST_RACK_PROFILE":             req.RackProfile,
	}
	if len(manifests) > 0 {
		manifest := manifests[0]
		if manifest.RunnerImageID != "" {
			values["DANTE_RMS_TEST_RUNNER_IMAGE"] = manifest.RunnerImageID
		}
		if manifest.RMSImageID != "" {
			values["RMS_TEST_RMS_IMAGE"] = manifest.RMSImageID
		}
		if manifest.DeviceEnvironmentImageID != "" {
			values["RMS_TEST_DEVICE_ENVIRONMENT_IMAGE"] = manifest.DeviceEnvironmentImageID
		}
	}
	if req.TestGroup != "" {
		values["RMS_TEST_GROUP"] = req.TestGroup
	}
	for _, key := range []string{
		"DOCKER_CONFIG",
		"DOCKER_CONTEXT",
		"DOCKER_HOST",
		"DOCKER_TLS_VERIFY",
		"HOME",
		"LANG",
		"PATH",
		"SSH_AUTH_SOCK",
		"TMPDIR",
	} {
		if value, ok := os.LookupEnv(key); ok {
			values[key] = value
		}
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	environment := make([]string, 0, len(keys))
	for _, key := range keys {
		environment = append(environment, key+"="+values[key])
	}

	return environment
}

func captureDiagnostics(
	ctx context.Context,
	req Request,
	environment,
	baseArgs []string,
	outputPath string,
) error {
	file, err := os.Create(outputPath)
	if err != nil {
		return fmt.Errorf("create RMS test diagnostics log: %w", err)
	}
	defer file.Close()
	stdout, stderr := composeLogWriters(file)
	var errs []error
	diagnosticCommands := [][]string{
		{"--profile", "runner", "ps", "--all"},
		{"--profile", "runner", "logs", "--no-color", "--timestamps"},
	}
	for _, suffix := range diagnosticCommands {
		args := append(append([]string{}, baseArgs...), suffix...)
		command := dante_exec.CommandContext(ctx, "docker", args...)
		runtime, runtimeErr := runtimePath(req)
		if runtimeErr != nil {
			errs = append(errs, runtimeErr)
			continue
		}
		command.Dir = runtime
		command.Env = environment
		command.Stdout = stdout
		command.Stderr = stderr
		if err := command.Run(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func composeLogWriters(artifact io.Writer) (io.Writer, io.Writer) {
	return io.MultiWriter(log.StdoutStream(), artifact), io.MultiWriter(log.StderrStream(), artifact)
}

func requestTimeout(req Request, fallback time.Duration) time.Duration {
	if req.Timeout > 0 {
		return req.Timeout
	}
	return fallback
}
