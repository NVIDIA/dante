// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import _ "embed"

//go:embed assets/values/kamaji.yaml
var kamajiValuesTemplate string

//go:embed assets/manifests/tenant-control-plane.yaml
var tenantControlPlaneTemplate string

//go:embed assets/values/multus.yaml
var multusValuesTemplate string

//go:embed assets/values/frr-k8s.yaml
var frrK8sValuesTemplate string

//go:embed assets/values/ovn-kubernetes.yaml
var ovnKubernetesValuesTemplate string

//go:embed assets/manifests/jump-server.yaml
var jumpServerTemplate string
