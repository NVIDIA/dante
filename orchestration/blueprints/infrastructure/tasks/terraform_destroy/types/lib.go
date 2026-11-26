// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package terraform_destroy

import tasks "github.com/nvidia/dante/src/dante/tasks/types"

type Config struct {
	Skip         bool        `yaml:"skip" default:"false" helptext:"If true, skip this task"`
	IACDirectory string      `yaml:"iac_directory" path:"true" default:"" helptext:"Directory containing infrastructure as code (required)"`
	TFVarsFile   string      `yaml:"tfvars_file" path:"true" default:"" helptext:"Terraform variables file (required)"`
	StateFile    string      `yaml:"state_file" default:"terraform.tfstate" path:"true" helptext:"Terraform state file"`
	TFVars       []tasks.KVP `yaml:"tfvars" helptext:"Terraform variables as key-value pairs"`
}

type Result struct {
	// Add any result fields if needed in the future
}
