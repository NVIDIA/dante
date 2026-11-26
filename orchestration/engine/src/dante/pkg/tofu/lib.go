// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package tofu provides a client for managing OpenTofu/Terraform infrastructure.
// It wraps tofu command execution and provides typed methods for common operations
// like init, apply, destroy, and plan.
package tofu

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	types "github.com/nvidia/dante/src/dante/pkg/tofu/types"
)

type Client interface {
	Init(InitRequest) error
	Apply(ApplyRequest) error
	Destroy(DestroyRequest) error
	Plan(PlanRequest) ([]byte, error)
	Output(OutputRequest) ([]byte, error)
	StateList(StateListRequest) ([]string, error)
	StateRm(StateRmRequest) error
}

type Config = types.Config

func NewClient(conf Config) (Client, error) {
	base, err := newClient(conf)
	if err != nil {
		return nil, err
	}
	if exec.DefaultExecMode == "dry-run" {
		return snapshotClient{client: base}, nil
	}
	return base, nil
}

func newClient(conf Config) (client, error) {
	switch conf.Backend.Strategy {
	case "":
		conf.Backend = types.BackendConfig{
			Strategy: "file",
			File: types.FileStratConfig{
				Path: conf.StateFile,
			},
		}
	case "file":
		if conf.Backend.File.Path == "" {
			return client{}, fmt.Errorf("file backend path is required")
		}
	case "http":
		if conf.Backend.HTTP.Address == "" {
			return client{}, fmt.Errorf("HTTP backend address is required")
		}
	case "s3":
		if conf.Backend.S3.Bucket == "" {
			return client{}, fmt.Errorf("s3 backend bucket is required")
		}
		if conf.Backend.S3.Key == "" {
			return client{}, fmt.Errorf("s3 backend key is required")
		}
		if conf.Backend.S3.Region == "" {
			return client{}, fmt.Errorf("s3 backend region is required")
		}
	}
	return client{
		conf: conf,
	}, nil
}

type client struct {
	conf Config
}

type snapshotClient struct {
	client
}

func (c snapshotClient) Output(req OutputRequest) ([]byte, error) {
	// Keep dry-run deterministic and parseable for downstream tasks.
	return []byte("{}"), nil
}

// StateList returns an empty dry-run state because no real backend is queried.
func (c snapshotClient) StateList(req StateListRequest) ([]string, error) {
	// Dry-run has no real state file to inspect, so expose an empty state.
	return []string{}, nil
}

// StateRm is a no-op in dry-run mode because the snapshot client must not mutate state.
func (c snapshotClient) StateRm(req StateRmRequest) error {
	// Dry-run records command intent elsewhere and does not mutate state.
	return nil
}

type InitRequest struct {
	Module string
}

func (c client) Init(req InitRequest) error {
	// Copy IAC code to output directory
	err := c.copyIACToOutputDir(req.Module)
	if err != nil {
		return fmt.Errorf("tofu init failed: could not copy IAC code to output dir: %w", err)
	}

	flags := []string{"init", "-input=false", "-reconfigure"}
	flags, err = c.addBackendFlags(req.Module, flags)
	if err != nil {
		return fmt.Errorf("tofu init failed: could not add backend config: %w", err)
	}

	initCmd := exec.Command(c.conf.BinaryPath, flags...)

	// Set up real-time streaming of stdout and stderr
	initCmd.Stdout = log.StdoutStream()
	initCmd.Stderr = log.StderrStream()

	initCmd.Dir = c.getRootDir(req.Module)
	err = initCmd.Run()
	if err != nil {
		return fmt.Errorf("failed to init module: %w", err)
	}
	return nil
}

type ApplyRequest struct {
	Module   string
	Args     map[string]any
	PlanFile string
	VarFiles []string
}

func (c client) Apply(req ApplyRequest) error {
	varFiles := req.VarFiles

	// Only save apply values if args is provided
	if req.Args != nil {
		varFilePath, err := c.saveApplyValues(req.Module, req.Args)
		if err != nil {
			return fmt.Errorf("tofu apply failed: could not save apply values: %w", err)
		}
		// Append the generated var file to the list of var files
		varFiles = append(varFiles, varFilePath)
	}

	// Use varFiles instead of args - all variables are now in the file
	cmd := c.makeCmd(commandRequest{
		Verb:     "apply",
		Args:     map[string]any{},
		VarFiles: varFiles,
		Module:   req.Module,
		PlanFile: req.PlanFile,
	})
	err := cmd.Run()
	if err != nil {
		return fmt.Errorf("failed to apply module: %w", err)
	}
	return nil
}

type DestroyRequest struct {
	Module      string
	Args        map[string]any
	PlanFile    string
	VarFiles    []string
	SkipRefresh bool // If true, adds -refresh=false to skip state refresh during destroy
}

func (c client) Destroy(req DestroyRequest) error {
	cmd := c.makeCmd(commandRequest{
		Verb:        "destroy",
		Args:        req.Args,
		VarFiles:    req.VarFiles,
		Module:      req.Module,
		PlanFile:    req.PlanFile,
		SkipRefresh: req.SkipRefresh,
	})
	err := cmd.Run()
	if err != nil {
		return fmt.Errorf("failed to destroy module: %w", err)
	}
	return nil
}

type commandRequest struct {
	Verb        string
	Args        map[string]any
	VarFiles    []string
	Module      string
	PlanFile    string
	SkipRefresh bool
}

// convertArgsToVarFlags converts a map of arguments to terraform -var flags
// Returns empty slice if args is nil
func convertArgsToVarFlags(args map[string]any) []string {
	var flags []string
	if args == nil {
		return flags
	}
	// Iterate in sorted key order so the generated -var flags are deterministic
	// (Go map iteration order is randomized), which keeps dry-run snapshots stable.
	keys := make([]string, 0, len(args))
	for key := range args {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := args[key]
		var valueStr string
		switch v := value.(type) {
		case string:
			valueStr = v
		case int, int32, int64, float32, float64, bool:
			valueStr = fmt.Sprintf("%v", v)
		default:
			jsonBytes, err := json.Marshal(v)
			if err != nil {
				log.Warn("Failed to marshal arg", "key", key, "error", err)
				continue
			}
			valueStr = string(jsonBytes)
		}
		flags = append(flags, "-var", fmt.Sprintf("%s=%s", key, valueStr))
	}
	return flags
}

func (c client) makeCmd(req commandRequest) *exec.Cmd {
	flags := []string{req.Verb, "-input=false", "-auto-approve", "-no-color"}

	// Add -refresh=false if requested (prevents Terraform from refreshing state)
	if req.SkipRefresh {
		flags = append(flags, "-refresh=false")
	}

	for _, varFile := range req.VarFiles {
		if varFile != "" {
			flags = append(flags, "-var-file", varFile)
		}
	}
	flags = append(flags, convertArgsToVarFlags(req.Args)...)
	if req.PlanFile != "" {
		flags = append(flags, req.PlanFile)
	}
	log.Debug(fmt.Sprintf("Command: %s %s", c.conf.BinaryPath, strings.Join(flags, " ")))
	applyCmd := exec.Command(c.conf.BinaryPath, flags...)

	// Inherit from the parent's env
	// This way, we can pass AWS creds via env, or via the credentials file
	applyCmd.Env = append(applyCmd.Env, os.Environ()...)
	applyCmd.Env = append(applyCmd.Env, "ARM_USE_CLI=false")

	// Set up real-time streaming of stdout and stderr
	applyCmd.Stdout = log.StdoutStream()
	applyCmd.Stderr = log.StderrStream()

	applyCmd.Dir = c.getRootDir(req.Module)

	return applyCmd
}

type OutputRequest struct {
	Module string
}

func (c client) Output(req OutputRequest) ([]byte, error) {
	// Determine the correct state file path based on backend strategy
	stateFile := c.getStateFilePath()
	log.Notice(fmt.Sprintf("Scraping cluster info from state file: %s", stateFile))
	flags := []string{"output", "-json"}
	if stateFile != "" {
		flags = append(flags, "-state", stateFile)
	}
	outputCmd := exec.Command(c.conf.BinaryPath, flags...)

	outputCmd.Stderr = log.StderrStream()
	outputCmd.Dir = c.getRootDir(req.Module)
	out, err := outputCmd.Output()
	if err != nil {
		log.Warn(string(out))
		return nil, fmt.Errorf("failed to collect output from module: %w", err)
	}
	return out, nil
}

type PlanRequest struct {
	Module   string
	Args     map[string]any
	OutFile  string
	VarFiles []string
}

func (c client) Plan(req PlanRequest) ([]byte, error) {
	flags := []string{"plan", "-input=false", "-no-color"}
	for _, varFile := range req.VarFiles {
		if varFile != "" {
			flags = append(flags, "-var-file", varFile)
		}
	}
	flags = append(flags, convertArgsToVarFlags(req.Args)...)
	if req.OutFile != "" {
		flags = append(flags, "-out", req.OutFile)
	}
	log.Notice(fmt.Sprintf("Command: %s %s", c.conf.BinaryPath, strings.Join(flags, " ")))
	planCmd := exec.Command(c.conf.BinaryPath, flags...)

	// Capture output while streaming to stdout
	// DO NOT capture stderr
	// We want the plan output as terraform intended it, don't mix your colors
	var output bytes.Buffer
	planCmd.Stdout = io.MultiWriter(log.StdoutStream(), &output)
	planCmd.Stderr = log.StderrStream()

	planCmd.Dir = c.getRootDir(req.Module)
	err := planCmd.Run()
	if err != nil {
		log.Warn(output.String())
		return nil, fmt.Errorf("failed to gather plan: %w", err)
	}
	return output.Bytes(), nil
}

func (c client) getRootDir(module string) string {
	return filepath.Join(c.conf.OutputDir, module)
}

// getStateFilePath returns the correct state file path based on backend strategy
func (c client) getStateFilePath() string {
	switch c.conf.Backend.Strategy {
	case "file":
		// When using file backend, use the configured path
		return c.conf.Backend.File.Path
	case "http":
		// HTTP backend stores state remotely, no local file to read
		return ""
	case "s3":
		// S3 backend stores state remotely, no local file to read
		return ""
	default:
		// Fall back to legacy StateFile config
		return c.conf.StateFile
	}
}

// copyIACToOutputDir stages the selected IAC tree into the task output directory before tofu runs.
func (c client) copyIACToOutputDir(module string) error {
	// Copy the entire IAC directory to preserve terraform module dependencies
	srcDir, err := c.resolveIACDirectory(module)
	if err != nil {
		return err
	}

	dstDir := c.conf.OutputDir

	log.Debug("tofu::copyIACToOutputDir", "src", srcDir, "dst", dstDir, "module", module)

	err = os.MkdirAll(dstDir, 0755)
	if err != nil {
		return fmt.Errorf("failed to create output directory %s: %w", dstDir, err)
	}

	return filepath.Walk(srcDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		relPath, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}

		dstPath := filepath.Join(dstDir, relPath)

		if info.IsDir() {
			return os.MkdirAll(dstPath, info.Mode())
		}

		return copyFile(path, dstPath, info.Mode())
	})
}

// resolveIACDirectory chooses the configured source IAC directory, or a bundled
// Dante IAC directory when local and container paths differ.
func (c client) resolveIACDirectory(module string) (string, error) {
	srcDir, err := filepath.Abs(c.conf.IACDirectory)
	if err != nil {
		return "", fmt.Errorf("failed to resolve absolute path for IAC directory %s: %w", c.conf.IACDirectory, err)
	}

	// The output directory is a working copy target. If it matches the source,
	// copying would read and write the same tree, so keep looking for bundled IAC.
	outputDir, outputErr := filepath.Abs(c.conf.OutputDir)
	srcMatchesOutput := outputErr == nil && samePath(srcDir, outputDir)

	info, err := os.Stat(srcDir)
	if err == nil {
		if !info.IsDir() {
			return "", fmt.Errorf("IAC directory %s is not a directory", srcDir)
		}
		if !srcMatchesOutput {
			return srcDir, nil
		}
	}
	if err != nil && !os.IsNotExist(err) {
		return "", fmt.Errorf("failed to stat IAC directory %s: %w", srcDir, err)
	}

	// Local Go runs and Docker runs have different bundled IAC locations. Try
	// those only when the configured path is missing or points at the work dir.
	for _, candidate := range builtInIACDirectoryCandidates() {
		if samePath(candidate, srcDir) {
			continue
		}
		if directoryContainsModule(candidate, module) {
			log.Debug("tofu::resolveIACDirectory fallback", "configured", srcDir, "resolved", candidate, "module", module)
			return candidate, nil
		}
	}

	if srcMatchesOutput {
		return "", fmt.Errorf("IAC directory %s resolves to the same path as tofu.output_dir; set tofu.output_dir to a different path", srcDir)
	}
	return "", fmt.Errorf("IAC directory %s does not exist", srcDir)
}

// builtInIACDirectoryCandidates returns likely locations for Dante's bundled IAC.
// Docker images copy it to /iac; local development usually has it above src/dante.
func builtInIACDirectoryCandidates() []string {
	var starts []string
	if wd, err := os.Getwd(); err == nil {
		starts = append(starts, wd)
	}
	if exe, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		starts = append(starts, filepath.Dir(exe))
	}
	if _, file, _, ok := runtime.Caller(0); ok {
		starts = append(starts, filepath.Dir(file))
	}

	// Prefer the container path first so Docker behavior stays explicit.
	candidates := []string{"/iac"}
	seen := map[string]struct{}{}
	var unique []string
	for _, candidate := range candidates {
		if addPath(candidate, seen) {
			unique = append(unique, candidate)
		}
	}
	for _, start := range starts {
		for _, candidate := range ancestorIACDirectoryCandidates(start) {
			if addPath(candidate, seen) {
				unique = append(unique, candidate)
			}
		}
	}
	return unique
}

// ancestorIACDirectoryCandidates walks upward from a start directory and checks
// each ancestor for an iac directory, which covers source checkouts run via go run.
func ancestorIACDirectoryCandidates(start string) []string {
	dir, err := filepath.Abs(start)
	if err != nil {
		return nil
	}

	var candidates []string
	for {
		candidates = append(candidates, filepath.Join(dir, "iac"))
		parent := filepath.Dir(dir)
		if parent == dir {
			return candidates
		}
		dir = parent
	}
}

// directoryContainsModule prevents fallback to an unrelated iac directory by
// requiring the exact module path requested by the task.
func directoryContainsModule(iacDir, module string) bool {
	if strings.TrimSpace(module) == "" || filepath.IsAbs(module) {
		return false
	}
	info, err := os.Stat(filepath.Join(iacDir, module))
	return err == nil && info.IsDir()
}

// addPath normalizes and de-duplicates candidate paths while preserving discovery order.
func addPath(path string, seen map[string]struct{}) bool {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	if _, ok := seen[absPath]; ok {
		return false
	}
	seen[absPath] = struct{}{}
	return true
}

// samePath compares paths after absolute normalization so fallback checks are stable.
func samePath(a, b string) bool {
	absA, err := filepath.Abs(a)
	if err != nil {
		return false
	}
	absB, err := filepath.Abs(b)
	if err != nil {
		return false
	}
	return absA == absB
}

func copyFile(src, dst string, mode os.FileMode) error {
	sourceFile, err := os.Open(src)
	if err != nil {
		return err
	}
	defer sourceFile.Close()

	destFile, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer destFile.Close()

	if _, err := io.Copy(destFile, sourceFile); err != nil {
		return err
	}

	return os.Chmod(dst, mode)
}

func (c client) saveApplyValues(module string, args map[string]any) (string, error) {
	outputDir := filepath.Join(c.conf.OutputDir, module)
	valuesFile := filepath.Join(outputDir, "apply_values.tfvars.json")

	jsonData, err := json.MarshalIndent(args, "", "  ")
	if err != nil {
		return "", fmt.Errorf("failed to marshal terraform vars: %w", err)
	}

	log.Debug("tofu::saveApplyValues", "file", valuesFile, "vars", len(args))

	// Write to file
	if err := os.WriteFile(valuesFile, jsonData, 0644); err != nil {
		return "", fmt.Errorf("failed to write terraform vars to %s: %w", valuesFile, err)
	}

	return valuesFile, nil
}

func (c client) validateBackendStrat() error {
	switch c.conf.Backend.Strategy {
	case "file", "http", "s3", "":
		return nil
	default:
		return fmt.Errorf("ERROR - invalid tofu backend strategy used: %s", c.conf.Backend.Strategy)
	}
}

func (c client) addBackendFlags(module string, flags []string) ([]string, error) {
	switch c.conf.Backend.Strategy {
	case "file":
		err := c.addFileBackend(module)
		if err != nil {
			return nil, fmt.Errorf("could not add file backend file: %w", err)
		}
		return append(flags, fmt.Sprintf("-backend-config=path=%s", c.conf.Backend.File.Path)), nil
	case "http":
		err := c.addHTTPBackend(module)
		if err != nil {
			return nil, fmt.Errorf("could not add http backend file: %w", err)
		}
		flags = append(flags, fmt.Sprintf("-backend-config=address=%s", c.conf.Backend.HTTP.Address))
		if c.conf.Backend.HTTP.Username != "" {
			flags = append(flags, fmt.Sprintf("-backend-config=username=%s", c.conf.Backend.HTTP.Username))
		}
		if c.conf.Backend.HTTP.Password != "" {
			flags = append(flags, fmt.Sprintf("-backend-config=password=%s", c.conf.Backend.HTTP.Password))
		}
		return flags, nil
	case "s3":
		err := c.addS3Backend(module)
		if err != nil {
			return nil, fmt.Errorf("could not add s3 backend file: %w", err)
		}
		flags = append(flags, fmt.Sprintf("-backend-config=bucket=%s", c.conf.Backend.S3.Bucket))
		flags = append(flags, fmt.Sprintf("-backend-config=key=%s", c.conf.Backend.S3.Key))
		flags = append(flags, fmt.Sprintf("-backend-config=region=%s", c.conf.Backend.S3.Region))
		return flags, nil
	case "":
		return flags, nil
	default:
		return nil, c.validateBackendStrat()
	}
}

func (c client) getBackendFilename(module string) string {
	return filepath.Join(c.conf.OutputDir, module, "_backend.tf")
}

// TEMPLATES FOR TF BACKENDS
// INJECTING THESE INTO THE CODEBACK LETS US CONTROL THE VALUES
// WITH BACKEND-CONFIG OPTIONS
const (
	fileBackend = `
terraform {
	backend "local" {
	}
}
`

	httpBackend = `
terraform {
	backend "http" {
	}
}
`

	s3Backend = `
terraform {
	backend "s3" {
	}
}
`
)

func (c client) addFileBackend(module string) error {
	return c.addBackend(module, fileBackend)
}

func (c client) addHTTPBackend(module string) error {
	return c.addBackend(module, httpBackend)
}

func (c client) addS3Backend(module string) error {
	return c.addBackend(module, s3Backend)
}

func (c client) addBackend(module, content string) error {
	backendFile := c.getBackendFilename(module)
	// Some tests and helper paths add backend flags before Init stages the module.
	// Create the module output directory here so backend injection is self-contained.
	if err := os.MkdirAll(filepath.Dir(backendFile), 0755); err != nil {
		return fmt.Errorf("failed to create backend directory %s: %w", filepath.Dir(backendFile), err)
	}
	return os.WriteFile(backendFile, []byte(content), 0600)
}

// StateListRequest defines parameters for listing terraform state resources
type StateListRequest struct {
	Module string
}

// StateList lists all resources in the terraform state
func (c client) StateList(req StateListRequest) ([]string, error) {
	flags := []string{"state", "list"}

	cmd := exec.Command(c.conf.BinaryPath, flags...)
	cmd.Dir = c.getRootDir(req.Module)

	stdout, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("failed to list terraform state: %w", err)
	}

	// Parse output into lines
	output := string(stdout)
	lines := strings.Split(strings.TrimSpace(output), "\n")

	// Filter out empty lines
	var resources []string
	for _, line := range lines {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			resources = append(resources, trimmed)
		}
	}

	return resources, nil
}

// StateRmRequest defines parameters for removing resources from terraform state
type StateRmRequest struct {
	Module    string
	Resources []string
}

// StateRm removes specified resources from the terraform state
func (c client) StateRm(req StateRmRequest) error {
	if len(req.Resources) == 0 {
		log.Info("No resources to remove from state")
		return nil
	}

	log.Info("Removing resources from terraform state", "count", len(req.Resources))

	// Build flags: state rm <resource1> <resource2> ...
	flags := []string{"state", "rm"}
	flags = append(flags, req.Resources...)

	cmd := exec.Command(c.conf.BinaryPath, flags...)
	cmd.Dir = c.getRootDir(req.Module)

	// Set up real-time streaming of stdout and stderr
	cmd.Stdout = log.StdoutStream()
	cmd.Stderr = log.StderrStream()

	err := cmd.Run()
	if err != nil {
		return fmt.Errorf("failed to remove resources from terraform state: %w", err)
	}

	log.Notice("OK: Removed resources from terraform state", "count", len(req.Resources))
	return nil
}
