// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_qwen

import qwentypes "github.com/nvidia/dante/src/dante/pkg/qwen/types"

type Config struct {
	Skip           *bool  `yaml:"skip" default:"false" helptext:"Skip this task"`
	StateDir       string `yaml:"state_dir" default:"/var/tmp/dante-qwen" helptext:"Canonical lifecycle directory on the SSH host"`
	Instance       string `yaml:"instance" default:"dante-qwen" helptext:"Name and ownership identity for the Qwen container and Kubernetes resources"`
	TimeoutSeconds int    `yaml:"timeout_seconds" default:"1200" helptext:"Overall remote operation deadline in seconds"`
	Namespace      string `yaml:"namespace" default:"dante-nvcf-models" helptext:"Existing model namespace watched by Pylon Operator"`
	ModelName      string `yaml:"model_name" default:"qwen3.8-27b" helptext:"OpenAI model ID advertised through NVCF"`
	BackendAddress string `yaml:"backend_address" default:"" helptext:"IPv4 address on the SSH host reachable from MicroK8s pods; vLLM binds here"`
	BackendPort    int    `yaml:"backend_port" default:"8000" helptext:"vLLM listen port"`
	GPUUUID        string `yaml:"gpu_uuid" default:"" helptext:"UUID of the NVIDIA GPU used for inference"`
	GPUDevice      string `yaml:"gpu_device" default:"/dev/nvidia0" helptext:"Device node corresponding to gpu_uuid"`
	MaxModelLen    int    `yaml:"max_model_len" default:"1000000" helptext:"Maximum context length, up to 1000000 tokens"`
}

type Result = qwentypes.Result
