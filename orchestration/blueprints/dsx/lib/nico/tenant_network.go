// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

// TenantSitePrefix is the site prefix LaunchLayer's vpc-shard carves tenant
// subnets from (values/vpc-shard.yaml site-prefix). It is the single source
// for every place that has to know where tenant instances live: the
// baremetal-instance-controller's return route (pkg/dsx/launchlayer), and
// the nico-local lab router's egress NAT and return-path rule
// (pkg/dsx/nico_vm, rendered into k8s/router.yaml by attach-nico.sh).
const TenantSitePrefix = "7.243.100.0/25"
