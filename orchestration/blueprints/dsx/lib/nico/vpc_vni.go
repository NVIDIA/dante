// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

// VPCVNIPoolRangesTOML is the canonical `[pools.vpc-vni]` ranges declaration
// for a dante-deployed NICo site. It is the single source of truth shared by
// the lab site bring-up (pkg/dsx/nico_lab writes it into
// nico-api-site-config.toml) and the post-deploy repair task
// (pkg/dsx/launchlayer's fix-nico-vpc-vni-pool rewrites already-deployed
// sites to it), so the two can never drift apart again.
//
// Why this exact shape. LaunchLayer's `vpc` service hands every VPC an
// explicit VNI drawn sequentially from its own `vni-range` (values/vpc.yaml:
// 61226-61258, first VNI issued is 61226, deleted VPCs are not recycled) and
// asks NICo to allocate *that* value. NICo's allocator only honors a
// requested value on rows declared `auto_assign = false`; a row that is
// `auto_assign = true` (the default) is reserved for "pick any" allocation
// and a requested-value allocation against it fails with "VNI cannot be
// requested or is already allocated". So every VNI LaunchLayer can ever
// issue has to sit on an `auto_assign = false` row, and NICo's ranges are
// end-exclusive, so covering 61226-61258 inclusive means end = "61259".
//
// The earlier split (61226-61230 auto / 61231-61258 requestable) was the
// documented intent but is unusable with that `vni-range`: LaunchLayer's
// first five VNIs land on auto rows and 61230 falls in the boundary gap, so
// the first several VPC creates fail deterministically. The small
// auto-assign range is kept for non-LaunchLayer "pick any" callers but moved
// directly *below* LaunchLayer's range so the two never overlap.
const VPCVNIPoolRangesTOML = `ranges = [
  { start = "61221", end = "61226" },
  { start = "61226", end = "61259", auto_assign = false },
]`

// VPCVNIPoolExpectedRows describes the resource_pool rows NICo's
// reconcile_pool_defs seeds from VPCVNIPoolRangesTOML, grouped by
// auto_assign, as `auto_assign|min|max|count` -- the postcondition the repair
// task asserts against the live database.
var VPCVNIPoolExpectedRows = []string{
	"f|61226|61258|33",
	"t|61221|61225|5",
}
