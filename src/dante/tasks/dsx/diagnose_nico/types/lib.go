// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package diagnose_nico

type Config struct {
	Skip          *bool    `yaml:"skip" default:"false" helptext:"If true, skip NICo Kubernetes diagnostics"`
	SourcePath    string   `yaml:"source_path" path:"true" helptext:"Unified infra-controller checkout used to record the deployed source revision; may come from configure-nico"`
	ConfigPaths   []string `yaml:"config_paths" helptext:"Configuration files hashed into the deployment inventory; defaults to configure-nico values paths"`
	Namespaces    []string `yaml:"namespaces" helptext:"Namespaces whose resources, pod descriptions, and logs are captured"`
	TailLines     int      `yaml:"tail_lines" default:"-1" helptext:"Maximum current and previous log lines captured per container; -1 captures all available lines"`
	FollowSeconds int      `yaml:"follow_seconds" default:"15" helptext:"Seconds to follow live stdout and stderr from every current Kubernetes pod after the snapshot"`
	RegistryName  string   `yaml:"registry_name" default:"nico-registry" helptext:"Remote local registry container to inspect"`
}

type HelmReleaseInventory struct {
	Name       string `yaml:"name"`
	Namespace  string `yaml:"namespace"`
	Revision   string `yaml:"revision"`
	Status     string `yaml:"status"`
	Chart      string `yaml:"chart"`
	AppVersion string `yaml:"app_version"`
}

type ContainerImageInventory struct {
	Namespace string `yaml:"namespace"`
	Pod       string `yaml:"pod"`
	Container string `yaml:"container"`
	Image     string `yaml:"image"`
	ImageID   string `yaml:"image_id"`
}

type ConfigurationVersion struct {
	Path   string `yaml:"path"`
	SHA256 string `yaml:"sha256"`
}

type Result struct {
	Namespaces               []string                  `yaml:"namespaces"`
	ClusterStatus            string                    `yaml:"cluster_status"`
	KubernetesVersion        string                    `yaml:"kubernetes_version"`
	SourceRevision           string                    `yaml:"source_revision"`
	RegistryPresent          bool                      `yaml:"registry_present"`
	NodeCount                int                       `yaml:"node_count"`
	ReadyNodeCount           int                       `yaml:"ready_node_count"`
	PodCount                 int                       `yaml:"pod_count"`
	RunningPodCount          int                       `yaml:"running_pod_count"`
	CompletedPodCount        int                       `yaml:"completed_pod_count"`
	PendingPodCount          int                       `yaml:"pending_pod_count"`
	FailedPodCount           int                       `yaml:"failed_pod_count"`
	TerminatingPodCount      int                       `yaml:"terminating_pod_count"`
	RestartingPodCount       int                       `yaml:"restarting_pod_count"`
	DeploymentCount          int                       `yaml:"deployment_count"`
	ReadyDeploymentCount     int                       `yaml:"ready_deployment_count"`
	StatefulSetCount         int                       `yaml:"stateful_set_count"`
	ReadyStatefulSetCount    int                       `yaml:"ready_stateful_set_count"`
	DaemonSetCount           int                       `yaml:"daemon_set_count"`
	ReadyDaemonSetCount      int                       `yaml:"ready_daemon_set_count"`
	JobCount                 int                       `yaml:"job_count"`
	FailedJobCount           int                       `yaml:"failed_job_count"`
	PVCCount                 int                       `yaml:"pvc_count"`
	BoundPVCCount            int                       `yaml:"bound_pvc_count"`
	HelmReleaseCount         int                       `yaml:"helm_release_count"`
	DeployedHelmReleaseCount int                       `yaml:"deployed_helm_release_count"`
	WarningEventCount        int                       `yaml:"warning_event_count"`
	HelmReleases             []HelmReleaseInventory    `yaml:"helm_releases"`
	ContainerImages          []ContainerImageInventory `yaml:"container_images"`
	ConfigurationVersions    []ConfigurationVersion    `yaml:"configuration_versions"`
}
