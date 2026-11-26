// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nvcf_function

type Result struct {
}

type Config struct {
	FunctionID   string `yaml:"function_id" helptext:"The ID of the NVCF function to delete. If not provided, will be taken from deploy-infra or create-nvcf-function results."`
	VersionID    string `yaml:"version_id" helptext:"The version of the function to delete. If not provided, will be taken from deploy-infra or create-nvcf-function results."`
	FunctionName string `yaml:"function_name" helptext:"The name of the function to delete (alternative to function_id). Will search for function by name."`
	DestroyAll   bool   `yaml:"destroy_all" default:"false" helptext:"If true, destroys all NVCF functions visible to the client."`
	Skip         bool   `yaml:"skip" default:"false" helptext:"If true, skips this task entirely"`
}
