// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package rms_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

type runtimeManifest struct {
	RuntimeSHA256            string `json:"runtime_sha256"`
	RMSRevision              string `json:"rms_revision"`
	ProcedureSHA256          string `json:"procedure_sha256"`
	ConfigSHA256             string `json:"config_sha256"`
	RunnerImageID            string `json:"runner_image_id"`
	RMSImageID               string `json:"rms_image_id"`
	DeviceEnvironmentImageID string `json:"device_environment_image_id"`
}

var sha256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Build validates the clean RMS checkout, stages test inputs, and builds the RMS image.
func (Client) Build(parent context.Context, req Request) (BuildResult, error) {
	result := BuildResult{
		RMSRevision:     strings.TrimSpace(req.RMSRevision),
		RuntimeManifest: manifestPath(req),
		BuildLog:        filepath.Join(req.OutputDir, "build.log"),
	}
	if err := validateRequest(req); err != nil {
		return result, err
	}

	ctx, cancel := context.WithTimeout(parent, requestTimeout(req, 4*time.Hour))
	defer cancel()

	manifest := runtimeManifest{}
	if req.ImageRegistry.Enabled() {
		if _, err := PublishImages(ctx, PublishImagesRequest{ImageRegistry: req.ImageRegistry, RuntimeDir: req.RuntimeDir, DanteSourcePath: req.DanteSourcePath, DeviceSourcePath: req.DeviceSourcePath, DeviceRevision: req.DeviceRevision, RMSPath: req.RMSPath, RMSRevision: req.RMSRevision, Platform: req.Platform}); err != nil {
			return result, err
		}
	}
	if dante_exec.DefaultExecMode != "dry-run" {
		var err error
		manifest, err = validateSourceCheckouts(ctx, req)
		if err != nil {
			return result, err
		}
		result.RuntimeSHA256 = manifest.RuntimeSHA256
		result.RMSRevision = manifest.RMSRevision
		result.ProcedureSHA256 = manifest.ProcedureSHA256
		result.ConfigSHA256 = manifest.ConfigSHA256
		if err := os.MkdirAll(req.OutputDir, 0o755); err != nil {
			return result, fmt.Errorf("create RMS test output directory: %w", err)
		}
	}

	runtime, err := runtimePath(req)
	if err != nil {
		return result, err
	}
	buildArgs := append(composeArgs(req.ProjectName), "--profile", "runner", "build")
	var buildErr error
	if !req.ImageRegistry.Enabled() {
		buildErr = runLoggedCommand(ctx, req, runtime, composeEnvironment(req, runtime, manifest), buildArgs, result.BuildLog, false)
	}
	result.Executed = dante_exec.DefaultExecMode != "dry-run"
	result.Built = buildErr == nil && result.Executed
	if buildErr != nil {
		return result, fmt.Errorf("build RMS test stack: %w", buildErr)
	}
	if result.Executed {
		if req.ImageRegistry.Enabled() {
			if err := os.WriteFile(result.BuildLog, []byte("RMS test images prepared from the shared registry; missing images were built and published. Docker output is retained in the workflow task log.\n"), 0o600); err != nil {
				return result, fmt.Errorf("write registry image preparation log: %w", err)
			}
		}
		manifest.RMSImageID, err = resolveLocalImage(ctx, "RMS test service", requestedRMSImage())
		if err != nil {
			return result, err
		}
		if err := writeRuntimeManifest(result.RuntimeManifest, manifest); err != nil {
			return result, err
		}
	}
	return result, nil
}

// Deploy starts the previously built stack and waits for service readiness.
func (Client) Deploy(parent context.Context, req Request) (DeployResult, error) {
	result := DeployResult{
		ProjectName:     req.ProjectName,
		RuntimeManifest: manifestPath(req),
		DeployLog:       filepath.Join(req.OutputDir, "deploy.log"),
		DiagnosticsLog:  filepath.Join(req.OutputDir, "deploy-diagnostics.log"),
	}
	if err := validateRequest(req); err != nil {
		return result, err
	}

	ctx, cancel := context.WithTimeout(parent, requestTimeout(req, 30*time.Minute))
	defer cancel()
	manifest := runtimeManifest{}
	if dante_exec.DefaultExecMode != "dry-run" {
		var err error
		manifest, err = validateRuntime(ctx, req)
		if err != nil {
			return result, err
		}
	}

	baseArgs := composeArgs(req.ProjectName)
	runtime, err := runtimePath(req)
	if err != nil {
		return result, err
	}
	environment := composeEnvironment(req, runtime, manifest)

	deployArgs := append(append([]string{}, baseArgs...), "up", "--detach", "--no-build", "--wait")
	deployErr := runLoggedCommand(ctx, req, runtime, environment, deployArgs, result.DeployLog, false)
	result.Executed = dante_exec.DefaultExecMode != "dry-run"
	result.Deployed = deployErr == nil && result.Executed

	if deployErr == nil {
		return result, nil
	}

	var diagnosticsErr error
	if result.Executed {
		diagnosticsCtx, cancelDiagnostics := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancelDiagnostics()
		diagnosticsErr = captureDiagnostics(diagnosticsCtx, req, environment, baseArgs, result.DiagnosticsLog)
	}

	return result, fmt.Errorf("deploy RMS test stack: %w", errors.Join(deployErr, diagnosticsErr))
}

// Destroy removes the Compose stack and volumes. The runtime manifest remains
// available so validate-rms can reuse all pinned runtime images.
func (Client) Destroy(parent context.Context, req Request) (DestroyResult, error) {
	result := DestroyResult{
		ProjectName:     req.ProjectName,
		RuntimeManifest: manifestPath(req),
		DestroyLog:      filepath.Join(req.OutputDir, "destroy.log"),
	}
	if err := validateRequest(req); err != nil {
		return result, err
	}

	ctx, cancel := context.WithTimeout(parent, requestTimeout(req, 10*time.Minute))
	defer cancel()
	runtime, manifest, err := cleanupRuntime(req)
	if err != nil {
		return result, err
	}
	destroyArgs := append(composeArgs(req.ProjectName), "--profile", "runner", "down", "--volumes", "--remove-orphans")
	destroyErr := runLoggedCommand(ctx, req, runtime, composeEnvironment(req, runtime, manifest), destroyArgs, result.DestroyLog, false)
	result.Executed = dante_exec.DefaultExecMode != "dry-run"
	result.Destroyed = destroyErr == nil && result.Executed
	if destroyErr != nil {
		return result, fmt.Errorf("destroy RMS test stack: %w", destroyErr)
	}
	return result, nil
}

func cleanupRuntime(req Request) (string, runtimeManifest, error) {
	if dante_exec.DefaultExecMode == "dry-run" {
		runtime, err := runtimePath(req)
		return runtime, runtimeManifest{}, err
	}

	manifest, err := readRuntimeManifest(manifestPath(req))
	if err == nil {
		if !sha256Pattern.MatchString(manifest.RuntimeSHA256) {
			return "", runtimeManifest{}, fmt.Errorf("RMS test runtime manifest contains invalid runtime SHA-256 %q", manifest.RuntimeSHA256)
		}
		runtime := filepath.Join(req.RuntimeDir, manifest.RuntimeSHA256)
		marker, markerErr := os.ReadFile(filepath.Join(runtime, runtimeMarkerName))
		_, composeErr := os.Stat(filepath.Join(runtime, composeFileName))
		if markerErr == nil && strings.TrimSpace(string(marker)) == manifest.RuntimeSHA256 && composeErr == nil {
			actual, hashErr := stagedRuntimeSHA256(runtime)
			if hashErr != nil {
				return "", runtimeManifest{}, hashErr
			}
			if actual != manifest.RuntimeSHA256 {
				return "", runtimeManifest{}, fmt.Errorf("recorded RMS test runtime contents do not match manifest SHA-256; remove %s and rebuild", runtime)
			}
			return runtime, manifest, nil
		}
	} else if !os.IsNotExist(err) {
		return "", runtimeManifest{}, fmt.Errorf("read RMS test runtime manifest for cleanup: %w", err)
	}

	runtime, _, err := stageRuntime(req)
	if err != nil {
		return "", runtimeManifest{}, fmt.Errorf("stage RMS test cleanup runtime: %w", err)
	}
	return runtime, manifest, nil
}

func validateRuntime(ctx context.Context, req Request) (runtimeManifest, error) {
	actual, err := validateSourceCheckouts(ctx, req)
	if err != nil {
		return runtimeManifest{}, err
	}
	expected, err := readRuntimeManifest(manifestPath(req))
	if err != nil {
		return runtimeManifest{}, fmt.Errorf("read RMS test runtime manifest: %w", err)
	}
	actual.RMSImageID, err = resolveLocalImage(ctx, "RMS test service", requestedRMSImage())
	if err != nil {
		return runtimeManifest{}, err
	}
	if actual != expected {
		return runtimeManifest{}, fmt.Errorf("runtime manifest does not match the current source revisions or test inputs; rebuild the RMS test stack")
	}
	return actual, nil
}

func manifestPath(req Request) string {
	if value := strings.TrimSpace(req.RuntimeManifestPath); value != "" {
		return value
	}
	return filepath.Join(req.OutputDir, "runtime.json")
}

func writeRuntimeManifest(path string, manifest runtimeManifest) error {
	contents, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal RMS test runtime manifest: %w", err)
	}
	contents = append(contents, '\n')
	if err := os.WriteFile(path, contents, 0o644); err != nil {
		return fmt.Errorf("write RMS test runtime manifest: %w", err)
	}
	return nil
}

func readRuntimeManifest(path string) (runtimeManifest, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return runtimeManifest{}, err
	}
	manifest := runtimeManifest{}
	if err := json.Unmarshal(contents, &manifest); err != nil {
		return runtimeManifest{}, fmt.Errorf("parse RMS test runtime manifest: %w", err)
	}
	return manifest, nil
}

func runLoggedCommand(
	ctx context.Context,
	req Request,
	runtime string,
	environment []string,
	args []string,
	logPath string,
	appendLog bool,
) error {
	var stdout = io.Discard
	var stderr = io.Discard
	var logFile *os.File
	if dante_exec.DefaultExecMode != "dry-run" {
		if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
			return fmt.Errorf("create RMS test lifecycle log directory: %w", err)
		}
		var err error
		flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
		if appendLog {
			flags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
		}
		logFile, err = os.OpenFile(logPath, flags, 0o644)
		if err != nil {
			return fmt.Errorf("create RMS test lifecycle log: %w", err)
		}
		defer logFile.Close()
		stdout, stderr = composeLogWriters(logFile)
	}
	command := dante_exec.CommandContext(ctx, "docker", args...)
	command.Dir = runtime
	command.Env = environment
	command.Stdout = stdout
	command.Stderr = stderr
	return command.Run()
}
