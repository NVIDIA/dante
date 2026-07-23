// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package report_generator generates execution reports for Dante workflows.
// It captures workflow results, logs, and metrics for analysis and debugging.
package report_generator

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/nvidia/dante/src/dante/pkg/log"
	types "github.com/nvidia/dante/src/dante/pkg/report_generator/types"
	"github.com/nvidia/dante/src/dante/pkg/stats"
	"github.com/nvidia/dante/src/dante/pkg/utils"
	"github.com/nvidia/dante/src/dante/tasks"
)

func GenerateReport(conf tasks.WorkflowConfig, r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	switch conf.Global.Reporter.OutputMode {
	case types.OutputModeFile:
		return outputFileMode(conf, r)
	default:
		panic(fmt.Sprintf("Dev error - output mode '%s' not understood. Validate output mode in InitTask method.", conf.Global.Reporter.OutputMode))
	}
}

func outputFileMode(conf tasks.WorkflowConfig, r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	r, err := outputResultsFile(conf, r)
	if err != nil {
		return r, err
	}
	r, err = outputLogFile(conf, r)
	if err != nil {
		return r, err
	}
	r, err = outputMetricsFile(conf, r)
	if err != nil {
		return r, err
	}
	return r, err
}

func outputResultsFile(conf tasks.WorkflowConfig, r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	outFile := filepath.Join(conf.Global.Reporter.File.Directory, "report.json")
	out, err := json.Marshal(r)
	if err != nil {
		return r, fmt.Errorf("failed to marshal report into json binary data: %w", err)
	}
	return r, outputFile(outFile, out)
}

func outputMetricsFile(conf tasks.WorkflowConfig, r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	outFile := filepath.Join(conf.Global.Reporter.File.Directory, "stats.json")
	metrics, err := stats.Export(context.Background())
	if err != nil {
		return r, err
	}
	return r, outputFile(outFile, []byte(metrics))
}

func outputLogFile(conf tasks.WorkflowConfig, r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	outFile := filepath.Join(conf.Global.Reporter.File.Directory, "log.json")
	return r, outputFile(outFile, []byte(log.GetReport()))
}

func outputFile(path string, content []byte) error {
	err := utils.MkdirAllWorldReadable(filepath.Dir(path))
	if err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}

	err = utils.WriteFileWorldReadable(path, content)
	if err != nil {
		return fmt.Errorf("failed to write file: %w", err)
	}

	return nil
}
