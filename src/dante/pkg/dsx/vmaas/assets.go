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

//go:embed assets/manifests/tenant/kubevirt-operator/kubevirt-resources.yaml
var kubevirtResourcesManifest string

//go:embed assets/manifests/tenant/kubevirt-operator/kubevirt-crd.yaml
var kubevirtCRDManifest string

//go:embed assets/manifests/tenant/kubevirt-operator/kubevirt-operator.yaml
var kubevirtOperatorManifest string

//go:embed assets/manifests/tenant/kubevirt-cr.yaml
var kubevirtCRTemplate string

//go:embed assets/manifests/tenant/cdi-operator/cdi-operator.yaml
var cdiOperatorManifest string

//go:embed assets/manifests/tenant/cdi-cr.yaml
var cdiCRManifest string

//go:embed assets/manifests/tenant/gpu-operator-resources.yaml
var gpuOperatorResourcesManifest string

//go:embed assets/values/gpu-operator.yaml
var gpuOperatorValues string

//go:embed assets/manifests/tenant/kyverno-vm-launcher-imagepullsecret.yaml
var kyvernoVMLauncherPullSecretManifest string

//go:embed assets/values/longhorn.yaml
var longhornValues string

//go:embed assets/values/longhorn-lab.yaml
var longhornLabValues string

//go:embed assets/manifests/tenant/sriov-device-plugin.yaml
var sriovDevicePluginTemplate string
