// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_site_agent

import shared "github.com/nvidia/dante/src/dante/pkg/dsx/nico/release/types"

// Config prepares the stable site identity and certificates before installation.
type Config struct {
	shared.Config       `yaml:",inline"`
	CoreAddress         string `yaml:"core_address" helptext:"Explicit Core gRPC host:port for a separately registered site; required outside the default nico-rest namespace"`
	PrepareDependencies *bool  `yaml:"prepare_dependencies" default:"true" helptext:"Prepare the site record, NICo client certificate, and per-site Temporal namespace"`
	SiteUUID            string `yaml:"site_uuid" helptext:"Stable UUID for this NICo site; reuses the prior site-agent UUID or generates one when omitted"`
	SiteName            string `yaml:"site_name" helptext:"Site name used to seed the REST site record; defaults to siteName in helm-prereqs/values.yaml"`
	Organization        string `yaml:"organization" default:"ncx" helptext:"NICo organization used for the REST site record"`
	FlowEnabled         *bool  `yaml:"flow_enabled" default:"true" helptext:"Enable the site-agent Flow gRPC integration"`
}

// Result adds the resolved stable site UUID to the release result.
type Result struct {
	shared.Result `yaml:",inline"`
	SiteUUID      string `yaml:"site_uuid"`
}
