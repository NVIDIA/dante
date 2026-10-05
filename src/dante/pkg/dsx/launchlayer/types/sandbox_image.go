// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

// SandboxImage selects a verified OCI archive for one worker join profile.
// Registry credentials never enter the worker profile or cloud-init payload.
type SandboxImage struct {
	ClusterNodeProfile string `yaml:"cluster_node_profile" json:"cluster_node_profile" helptext:"Existing cluster-node profile to extend; other profiles are unchanged"`
	Image              string `yaml:"image" json:"image" helptext:"Exact fully qualified image reference already named in the OCI archive"`
	Architecture       string `yaml:"architecture" json:"architecture" helptext:"Required worker architecture: arm64 or amd64"`
	ArchiveURL         string `yaml:"archive_url" json:"archive_url" helptext:"Existing HTTP(S) URL for an OCI archive, for example on the NICo PXE artifact service; no credentials or redirects"`
	ArchiveSHA256      string `yaml:"archive_sha256" json:"archive_sha256" helptext:"Required lowercase SHA-256 of the exact OCI archive bytes"`
}
