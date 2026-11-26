// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package terraform_destroy

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/tofu"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/terraform_destroy/types"
)

const (
	TaskName    = "terraform-destroy"
	Description = "Destroy Terraform infrastructure resources"
)

type Task struct {
	conf         types.Config
	clients      tasks.ClientConfig
	workflowConf tasks.WorkflowConfig
}

func (t Task) validateConfig() {
	// Validate required fields
	if t.conf.IACDirectory == "" {
		log.Suggestion("An iac_directory is required for task apply_terraform", &t.workflowConf, &t.workflowConf.Tasks.TerraformDestroy.IACDirectory, "./iac-module")

	}
	if t.conf.TFVarsFile == "" {
		log.Suggestion("An tfvars_file is required for task apply_terraform", &t.workflowConf, &t.workflowConf.Tasks.TerraformDestroy.TFVarsFile, "./terraform.tfvars")

	}

	// Validate that IACDirectory exists
	iacAbsPath, err := filepath.Abs(t.conf.IACDirectory)
	if err != nil {
		log.Suggestion(fmt.Sprintf("The given iac_directory path (%s)is malformed", t.conf.IACDirectory), &t.workflowConf, &t.workflowConf.Tasks.TerraformDestroy.IACDirectory, "./iac-module")
	}

	if _, err := os.Stat(iacAbsPath); os.IsNotExist(err) {
		log.Suggestion(fmt.Sprintf("The given iac_directory (%s) does not exist", t.conf.IACDirectory), &t.workflowConf, &t.workflowConf.Tasks.TerraformDestroy.IACDirectory, "./iac-module")
	}

	// Validate that TFVarsFile exists
	tfvarsAbsPath, err := filepath.Abs(t.conf.TFVarsFile)
	if err != nil {
		log.Suggestion(fmt.Sprintf("The given tfvars_file path (%s) is malformed", t.conf.TFVarsFile), &t.workflowConf, &t.workflowConf.Tasks.TerraformDestroy.TFVarsFile, "./terraform.tfvars")
	}

	if _, err := os.Stat(tfvarsAbsPath); os.IsNotExist(err) {
		log.Suggestion(fmt.Sprintf("The given tfvars_file path (%s) does not exist", t.conf.TFVarsFile), &t.workflowConf, &t.workflowConf.Tasks.TerraformDestroy.TFVarsFile, "./terraform.tfvars")
	}
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.TerraformDestroy,
		clients:      conf.Clients(),
		workflowConf: conf,
	}
	t.validateConfig()

	return t, nil
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: TerraformDestroy skipped")
		return r, nil
	}

	tofuConfig := tofu.Config{
		// The tofu client allows you to specify a new root directory that all tofu modules are relative to.
		// For this task, we're not using this feature. We cast our user's input to an absolute path and so
		// our IACDirectory is the root of the file system.
		IACDirectory: "/",
		StateFile:    t.conf.StateFile,
		BinaryPath:   t.clients.Tofu.BinaryPath,
	}
	tc, err := tofu.NewClient(tofuConfig)
	if err != nil {
		return r, fmt.Errorf("failed to init tofu client: %w", err)
	}

	err = tc.Init(tofu.InitRequest{
		Module: t.conf.IACDirectory,
	})
	if err != nil {
		return r, fmt.Errorf("failed to init tofu: %w", err)
	}

	tfvarsAbsPath, err := filepath.Abs(t.conf.TFVarsFile)
	if err != nil {
		return r, fmt.Errorf("failed to resolve absolute path for tfvars_file '%s': %w", t.conf.TFVarsFile, err)
	}

	danteTFVars := make(map[string]any)
	for _, tfvar := range t.conf.TFVars {
		danteTFVars[tfvar.Key] = tfvar.Value
	}

	req := tofu.DestroyRequest{
		Module:   t.conf.IACDirectory,
		Args:     danteTFVars,
		VarFiles: []string{tfvarsAbsPath},
	}

	err = tc.Destroy(req)
	if err != nil {
		return r, fmt.Errorf("failed to destroy tofu: %w", err)
	}

	log.Notice("OK: Destroy tofu")

	return r, nil
}

func (t Task) GetName() string {
	return TaskName
}
