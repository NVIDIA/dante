// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package tofu

type Config struct {
	BinaryPath   string `yaml:"binary_path" default:"terraform"`
	IACDirectory string `yaml:"iac_directory" default:"/iac" path:"true" helptext:"Directory containing Terraform infrastructure-as-code files."`
	StateFile    string `yaml:"state_file" default:"terraform.tfstate" path:"true"`
	OutputDir    string `yaml:"output_dir" default:"iac" path:"true" helptext:"Directory where IAC code will be copied and applied values will be saved as JSON."`

	Backend BackendConfig `yaml:"backend" helptext:"This field is used to configure how Dante stores the tofu statefile. If not used, then the parent's state_file field is used."`
}

type BackendConfig struct {
	Strategy string `yaml:"strategy" default:"" helptext:"The strategy to use for storing the tofu statefile. Allowed values are 'file', 'http', 's3', and ''."`

	File FileStratConfig `yaml:"file"`
	HTTP HTTPStratConfig `yaml:"http"`
	S3   S3StratConfig   `yaml:"s3"`
}

type FileStratConfig struct {
	Path string `yaml:"path" default:"terraform.tfstate" helptext:"The path to use as a tofu state file"`
}

type HTTPStratConfig struct {
	Address  string `yaml:"address" helptext:"The address to store the tofu state in" envalias:"TF_HTTP_ADDRESS"`
	Username string `yaml:"username" helptext:"The username to log into the remote" envalias:"TF_HTTP_USERNAME"`
	Password string `yaml:"password" helptext:"the password to log into the remote" envalias:"TF_HTTP_PASSWORD" secret:"true"`
}

type S3StratConfig struct {
	Bucket string `yaml:"bucket" helptext:"The S3 bucket used to store the tofu state" envalias:"TF_S3_BUCKET"`
	Key    string `yaml:"key" helptext:"The S3 object key used to store the tofu state" envalias:"TF_S3_KEY"`
	Region string `yaml:"region" helptext:"The AWS region where the S3 backend bucket lives" envalias:"TF_S3_REGION"`
}
