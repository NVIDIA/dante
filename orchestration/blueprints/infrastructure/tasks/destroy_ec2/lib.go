// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_ec2

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/tofu"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_ec2/types"
)

const (
	TaskName    = "destroy-ec2"
	Description = "Destroys EC2 instance via Terraform"
	EC2Module   = "one_shots/aws/test-instance"
)

type Task struct {
	conf         types.Config
	clients      tasks.ClientConfig
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:         conf.Tasks.DestroyEc2,
		clients:      conf.Clients(),
		workflowConf: conf,
	}

	t.validateOptions()
	return t, nil
}

func (t *Task) validateOptions() {
	if t.conf.Name == "" {
		log.Suggestion("Name is a required field", &t.workflowConf, &t.workflowConf.Tasks.DestroyEc2.Name, "dante-ec2")
	}
	if t.conf.PublicKey == "" {
		log.Suggestion("PublicKey is a required field", &t.workflowConf, &t.workflowConf.Tasks.DestroyEc2.PublicKey, "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAB")
	}
	if len(t.conf.AllowedCIDRs) == 0 {
		log.Suggestion("AllowedCIDRs is a required field", &t.workflowConf, &t.workflowConf.Tasks.DestroyEc2.AllowedCIDRs, "10.0.0.0/24")
	}
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: DestroyEC2 skipped")
		return r, nil
	}

	tc, err := tofu.NewClient(t.clients.Tofu)
	if err != nil {
		return r, fmt.Errorf("failed to create tofu client for EC2: %w", err)
	}
	err = tc.Init(tofu.InitRequest{
		Module: EC2Module,
	})
	if err != nil {
		log.Error("Failed: Init tofu for EC2")
		return r, fmt.Errorf("failed to init tofu for EC2: %w", err)
	}

	req := tofu.DestroyRequest{
		Module: EC2Module,
		Args: map[string]any{
			"name":          t.conf.Name,
			"public_key":    t.conf.PublicKey,
			"allowed_cidrs": t.conf.AllowedCIDRs,
		},
	}

	err = tc.Destroy(req)
	if err != nil {
		log.Notice("Failed: Destroy tofu for EC2")
		return r, fmt.Errorf("failed to destroy tofu for EC2: %w", err)
	}
	log.Notice("OK: Destroy tofu for EC2")

	r.DestroyEc2 = &types.Result{}
	return r, nil
}

func (t Task) GetName() string {
	return TaskName
}
