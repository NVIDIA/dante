// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import _ "embed"

//go:embed assets/values/kamaji.yaml
var kamajiValuesTemplate string

//go:embed assets/manifests/tenant-control-plane.yaml
var tenantControlPlaneTemplate string
