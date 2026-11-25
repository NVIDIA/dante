// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package types

type SiteRequest struct {
	ImagePullSecrets     []string `yaml:"image_pull_secrets" helptext:"Registry Secret names copied from base_core_namespace into the owned site and Flow namespaces"`
	Name                 string   `yaml:"name" helptext:"Stable deployment owner and dedicated Core namespace"`
	SiteID               string   `yaml:"site_id" helptext:"Site UUID returned by register-nico-simulator-site"`
	SiteName             string   `yaml:"site_name" helptext:"Name of the separate simulator site"`
	CoreChart            string   `yaml:"core_chart" helptext:"Remote NICo Core Helm chart path"`
	AgentChart           string   `yaml:"agent_chart" helptext:"Remote NICo site-agent Helm chart path"`
	FlowChart            string   `yaml:"flow_chart" helptext:"Remote NICo Flow Helm chart path"`
	CoreRepository       string   `yaml:"core_repository" helptext:"Operator-published NICo Core image repository"`
	CoreTag              string   `yaml:"core_tag" helptext:"Pinned Core image tag or tag@sha256 digest"`
	AgentRepository      string   `yaml:"agent_repository" helptext:"NICo site-agent image repository prefix"`
	AgentTag             string   `yaml:"agent_tag" helptext:"Pinned site-agent image tag"`
	FlowRepository       string   `yaml:"flow_repository" helptext:"Operator-published Flow image repository"`
	FlowTag              string   `yaml:"flow_tag" helptext:"Pinned Flow image tag"`
	RMSAddress           string   `yaml:"rms_address" helptext:"Dedicated RMS endpoint; defaults to the deploy-rms result"`
	BaseCoreNamespace    string   `yaml:"base_core_namespace" default:"nico-system" helptext:"Existing DANTE platform namespace supplying Vault trust and operator token"`
	DatabaseNamespace    string   `yaml:"database_namespace" default:"postgres" helptext:"Namespace with the Zalando PostgreSQL operator"`
	DatabaseStorageClass string   `yaml:"database_storage_class" helptext:"PostgreSQL volume storage class; empty uses the default"`
	RESTNamespace        string   `yaml:"rest_namespace" default:"nico-rest" helptext:"Existing NICo REST site-manager namespace"`
	TemporalNamespace    string   `yaml:"temporal_namespace" default:"temporal" helptext:"Existing Temporal installation namespace"`
	CertificateIssuer    string   `yaml:"certificate_issuer" default:"vault-nico-issuer" helptext:"Existing cert-manager ClusterIssuer trusted by Core and Temporal"`
	BMCNetwork           string   `yaml:"bmc_network" default:"198.18.0.0/20" helptext:"Pod-local simulated BMC prefix"`
	HostNetwork          string   `yaml:"host_network" default:"198.19.0.0/20" helptext:"Pod-local simulated host prefix"`
	TimeoutSeconds       int      `yaml:"timeout_seconds" default:"900" helptext:"Bootstrap deadline, 1 to 3600 seconds"`
}
type SiteResult struct {
	Planned       bool   `yaml:"planned"`
	SiteID        string `yaml:"site_id"`
	Namespace     string `yaml:"namespace"`
	CoreService   string `yaml:"core_service"`
	FlowNamespace string `yaml:"flow_namespace"`
}
