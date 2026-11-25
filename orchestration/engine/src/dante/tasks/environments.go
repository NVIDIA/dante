// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package tasks

type Environment string

var ValidEnvironments = map[Environment]struct{}{
	EnvironmentEKS:        {},
	EnvironmentAKS:        {},
	EnvironmentMicrok8s:   {},
	EnvironmentGenericK8s: {},
	EnvironmentNVCF:       {},
	EnvironmentNVCFBYOC:   {},
	EnvironmentNoop:       {},
}

const (
	EnvironmentEKS        Environment = "eks"
	EnvironmentAKS        Environment = "aks"
	EnvironmentMicrok8s   Environment = "microk8s"
	EnvironmentGenericK8s Environment = "generic-k8s"
	EnvironmentNVCF       Environment = "nvcf"
	EnvironmentNVCFBYOC   Environment = "nvcf-byoc"
	EnvironmentNoop       Environment = "noop"
)
