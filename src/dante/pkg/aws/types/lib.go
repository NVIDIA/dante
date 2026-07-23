// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package aws

type Config struct {
	AccessKeyID           string `yaml:"access_key_id" envconfig:"access_key_id" envalias:"AWS_ACCESS_KEY_ID" secret:"true"`
	SecretAccessKey       string `yaml:"secret_access_key" envconfig:"secret_access_key" envalias:"AWS_SECRET_ACCESS_KEY" secret:"true"`
	SessionToken          string `yaml:"session_token" envconfig:"session_token" envalias:"AWS_SESSION_TOKEN" secret:"true"`
	Region                string `yaml:"region" envconfig:"region" envalias:"AWS_REGION" default:"us-west-2"`
	Profile               string `yaml:"profile" envconfig:"profile" envalias:"AWS_PROFILE" helptext:"AWS shared config profile used by SDK, AWS CLI, and OpenTofu subprocesses"`
	SharedConfigFile      string `yaml:"shared_config_file" envconfig:"shared_config_file" envalias:"AWS_CONFIG_FILE" path:"true" helptext:"Optional path to the mounted AWS shared config file, such as /root/.aws/config"`
	SharedCredentialsFile string `yaml:"shared_credentials_file" envconfig:"shared_credentials_file" envalias:"AWS_SHARED_CREDENTIALS_FILE" path:"true" helptext:"Optional path to the mounted AWS shared credentials file, such as /root/.aws/credentials"`
	SDKLoadConfig         *bool  `yaml:"sdk_load_config" envconfig:"sdk_load_config" envalias:"AWS_SDK_LOAD_CONFIG" default:"false" helptext:"If true, sets AWS_SDK_LOAD_CONFIG=1 for AWS SDK and Terraform/OpenTofu subprocesses"`
	AllowEnvCredentials   *bool  `yaml:"allow_env_credentials" envconfig:"allow_env_credentials" default:"false" helptext:"If true, skips DANTE suggestion to set creds in your DANTE workflow file. Useful if volume mounting ~/.aws in the DANTE container."`
}
