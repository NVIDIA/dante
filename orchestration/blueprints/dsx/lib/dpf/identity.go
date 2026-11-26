// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dpf

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"
)

// IsAdaptedService reports whether the service's cache tag carries a digest of
// the NICo source commit and Dante's service Dockerfile. The DPU agent is built
// by that Dockerfile. The DHCP server was until it moved to NICo's own recipe,
// and keeps the digest so images cached from the earlier build are not reused.
func IsAdaptedService(name string) bool {
	return name == "forge-dpu-agent" || name == "forge-dhcp-server"
}

func ServiceRevision(req BuildRequest) (string, error) {
	revision := req.SourceRevision
	if revision == "" {
		revision = req.Tag
	}
	if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(revision) {
		return "", fmt.Errorf("DPF service cache requires source_revision or tag to be the full lowercase 40-character NICo source commit")
	}
	return revision, nil
}

func ServiceIdentity(req BuildRequest, name, platform, dockerfile string) (string, error) {
	revision, err := ServiceRevision(req)
	if err != nil {
		return "", err
	}
	version := req.DPFBuildVersion
	if version == "" {
		version = "v0.0.0-dante"
	}
	input := struct {
		Schema, Revision, Service, Platform, BuildVersion, Dockerfile string
	}{"dante-dpf-service/v1", revision, name, platform, version, dockerfile}
	raw, err := json.Marshal(input)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw)), nil
}
