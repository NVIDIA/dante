// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// publish_dsx_charts runs chart-publication workflows as a batch command.
// Interactive Dante workflows retain their Visualizer and block_on_exit policy.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/nvidia/dante/src/dante/pkg/config"
	"github.com/nvidia/dante/src/dante/pkg/dsx/chartcatalog"
	catalogtypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcatalog/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

type publishFunc func(context.Context, catalogtypes.Config) (catalogtypes.Result, error)

type publicationProfile struct {
	ID              string            `json:"id"`
	WorkDir         string            `json:"work_dir"`
	Groups          []string          `json:"groups,omitempty"`
	SourceRevisions map[string]string `json:"source_revisions,omitempty"`
}

type batchReport struct {
	catalogtypes.Result
	Workflow string               `json:"workflow"`
	Profiles []publicationProfile `json:"profiles"`
}

func main() {
	// Legacy Docker-only credentials are not chart configuration. Chart auth
	// is loaded from ngc.api_key and its documented environment aliases.
	if err := os.Unsetenv("DSX_NVCR_KEY"); err != nil {
		fmt.Fprintln(os.Stderr, "cannot remove DSX_NVCR_KEY from the build environment:", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr, chartcatalog.Publish); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, "DSX chart publication:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer, publish publishFunc) error {
	flags := flag.NewFlagSet("publish_dsx_charts", flag.ContinueOnError)
	flags.SetOutput(stderr)
	workspace := flags.String("workspace", ".", "Directory containing the publication workspace YAML")
	filename := flags.String("config", "dante.yaml", "Workspace configuration file")
	workflow := flags.String("workflow", "charts-inventory", "Workflow containing only publish-dsx-charts tasks")
	report := flags.String("report", "reports/chart-publication.json", "Result JSON path, relative to the workspace unless absolute")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments")
	}
	configPath := *filename
	if !filepath.IsAbs(configPath) {
		configPath = filepath.Join(*workspace, configPath)
	}
	conf, err := config.LoadWorkflowConfig(configPath)
	if err != nil {
		return err
	}
	steps, ok := conf.Workflows[*workflow]
	if !ok || len(steps) == 0 {
		return fmt.Errorf("workflow %q must contain one or more publish-dsx-charts tasks", *workflow)
	}
	settings := make([]catalogtypes.Config, len(steps))
	workDirectories := map[string]bool{}
	for index, step := range steps {
		if step.Name != "publish-dsx-charts" {
			return fmt.Errorf("workflow %q must contain only publish-dsx-charts tasks; use Dante for other task types", *workflow)
		}
		invocation, err := conf.WithTaskInvocationConfig(step)
		if err != nil {
			return err
		}
		settings[index] = invocation.Tasks.PublishDsxCharts
		settings[index].ChartRegistry = settings[index].ChartRegistry.WithDefaults(conf.ChartRegistryDefaults())
		workDir := filepath.Clean(settings[index].WorkDir)
		if workDirectories[workDir] {
			return fmt.Errorf("publication invocations must have distinct work_dir values: %s", workDir)
		}
		workDirectories[workDir] = true
	}
	danteexec.ConfigureExec(conf)
	reportPath := *report
	if !filepath.IsAbs(reportPath) {
		reportPath = filepath.Join(conf.Global.WorkspaceDir, reportPath)
	}
	profiles := make([]publicationProfile, len(settings))
	allInventory := true
	for index, selection := range settings {
		revisions := make(map[string]string, len(selection.Sources))
		for key, source := range selection.Sources {
			revisions[key] = source.Revision
		}
		profiles[index] = publicationProfile{
			ID: fmt.Sprintf("publication-%02d", index+1), WorkDir: selection.WorkDir,
			Groups: append([]string(nil), selection.Groups...), SourceRevisions: revisions,
		}
		allInventory = allInventory && selection.InventoryOnly != nil && *selection.InventoryOnly
	}
	writeAggregate := func(result catalogtypes.Result) error {
		return writeReport(reportPath, batchReport{Result: result, Workflow: *workflow, Profiles: profiles})
	}
	// Replace any previous successful run before the first profile can block or
	// be interrupted. Keep the selected profile identities visible throughout.
	if err := writeAggregate(catalogtypes.Result{
		Planned: allInventory || danteexec.DefaultExecMode == "dry-run", Failures: map[string]string{},
	}); err != nil {
		return err
	}
	result := catalogtypes.Result{Complete: true, Planned: true, Failures: map[string]string{}}
	var failures []error
	for index, selection := range settings {
		if err := ctx.Err(); err != nil {
			result.Complete = false
			result.Failures["context"] = err.Error()
			failures = append(failures, err)
			break
		}
		profile, publicationErr := publish(ctx, selection)
		if publicationErr == nil && !profile.Planned && !profile.Complete {
			publicationErr = fmt.Errorf("chart publication returned an incomplete result")
		}
		if publicationErr != nil {
			profile.Complete = false
			if len(profile.Failures) == 0 {
				profile.Failures = map[string]string{"publication": publicationErr.Error()}
			}
			failures = append(failures, fmt.Errorf("publication %d: %w", index+1, publicationErr))
		}
		mergeResult(&result, profile, index+1, len(settings) > 1)
		if len(settings) > 1 {
			if err := writeReport(profileReportPath(reportPath, index+1), profile); err != nil {
				result.Complete = false
				result.Failures[fmt.Sprintf("publication-%02d/report", index+1)] = err.Error()
				failures = append(failures, err)
			}
		}
		progress := result
		if index+1 < len(settings) {
			progress.Complete = false
		}
		if err := writeAggregate(progress); err != nil {
			return errors.Join(append(failures, err)...)
		}
	}
	if err := writeAggregate(result); err != nil {
		return errors.Join(append(failures, err)...)
	}
	fmt.Fprintf(stdout, "Chart publication report: %s\n", reportPath)
	return errors.Join(failures...)
}

func profileReportPath(path string, ordinal int) string {
	extension := filepath.Ext(path)
	return strings.TrimSuffix(path, extension) + fmt.Sprintf("-%02d", ordinal) + extension
}

func mergeResult(result *catalogtypes.Result, profile catalogtypes.Result, ordinal int, multiple bool) {
	for _, excluded := range profile.Excluded {
		found := false
		for _, existing := range result.Excluded {
			found = found || existing == excluded
		}
		if !found {
			result.Excluded = append(result.Excluded, excluded)
		}
	}
	result.Complete = result.Complete && profile.Complete
	result.Planned = result.Planned && profile.Planned
	for name, failure := range profile.Failures {
		if multiple {
			name = fmt.Sprintf("publication-%02d/%s", ordinal, name)
		}
		result.Failures[name] = failure
	}
	for _, candidate := range profile.Charts {
		found := false
		for index, existing := range result.Charts {
			if candidate.Reference != "" && existing.Reference == candidate.Reference {
				// A later failed group does not invalidate a verified image from
				// an earlier profile. A later successful retry improves its status.
				if existing.Status != "available" && candidate.Status == "available" {
					result.Charts[index] = candidate
				}
				found = true
				break
			}
		}
		if !found {
			result.Charts = append(result.Charts, candidate)
		}
	}
}

func writeReport(path string, result any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create report directory: %w", err)
	}
	data, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return fmt.Errorf("encode publication report: %w", err)
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".chart-publication-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(append(data, '\n')); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
