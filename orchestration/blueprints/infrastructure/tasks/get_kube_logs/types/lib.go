// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package get_kube_logs

type Config struct {
	DisableDefaultSelections bool                  `yaml:"disable_default_selections" helptext:"If false, collect logs from default OVAS pods in addition to specified collections"`
	OutputDirectory          string                `yaml:"output_directory,omitempty" path:"true" default:"kube_logs" helptext:"Path to save logs to disk"`
	Parallelism              int                   `yaml:"parallelism" default:"8" helptext:"Maximum number of pods or namespaces to collect from concurrently"`
	NamespaceCollections     []NamespaceCollection `yaml:"namespaces" helptext:"Additional pod selections beyond defaults"`
	Skip                     bool                  `yaml:"skip" default:"false" helptext:"If true, skip this task"`
}

type NamespaceCollection struct {
	Namespace    string        `yaml:"namespace" helptext:"The namespace to filter the pod log scraping to. If the empty string is used, uses all namespaces instead (e.g. -A instead of -n foo)"`
	PodSelectors []PodSelector `yaml:"pod_selectors"`
}

type PodSelector struct {
	LabelSelector  string   `yaml:"label_selector,omitempty"`
	NamePattern    string   `yaml:"name_pattern,omitempty"`
	ContainerNames []string `yaml:"container_names,omitempty"`
}

type Result struct {
	OutputDirectory   string
	LogsDirectory     string
	EventsDirectory   string
	PodSpecsDirectory string
}
