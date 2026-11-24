// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dsx_os_sim

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestNVKELockMatchesTheCollectionPins compares nvke-arm64.lock.json with the
// NVKE pins of the DSX Ansible Collection in an NCPDK checkout: the Kubernetes
// version that nkectlKubernetesProvision passes to nkectl, and the NVKE node
// image release that the collection boots. A lock that drifts from the
// collection builds a csc-host that NCPDK's NVKE path does not expect. Set
// DANTE_NCPDK_DIR to an NCPDK checkout at the pinned commit to run it.
func TestNVKELockMatchesTheCollectionPins(t *testing.T) {
	dir := os.Getenv("DANTE_NCPDK_DIR")
	if dir == "" {
		t.Skip("set DANTE_NCPDK_DIR to an NCPDK checkout to compare the NVKE lock with the collection")
	}
	data, err := assets.ReadFile("assets/site/nvke/nvke-arm64.lock.json")
	if err != nil {
		t.Fatal(err)
	}
	var lock struct {
		Components struct {
			Node struct {
				Ref string `json:"ref"`
			} `json:"node"`
		} `json:"components"`
		NodeImage struct {
			KubernetesVersions string `json:"kubernetesVersions"`
		} `json:"nodeImage"`
	}
	if err := json.Unmarshal(data, &lock); err != nil {
		t.Fatal(err)
	}
	collections := filepath.Join(dir, "dsx-ansible-collections")
	read := func(rel string, out any) {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(collections, rel))
		if err != nil {
			t.Fatal(err)
		}
		if err := yaml.Unmarshal(raw, out); err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
	}
	var component struct {
		Spec struct {
			ParameterSchema struct {
				Properties struct {
					K8sPatchVersion struct {
						Default string `yaml:"default"`
					} `yaml:"k8sPatchVersion"`
				} `yaml:"properties"`
			} `yaml:"parameterSchema"`
		} `yaml:"spec"`
	}
	read("deployctl/cluster-bootstrap/components/nkectlKubernetesProvision/component-definition.yaml", &component)
	want := component.Spec.ParameterSchema.Properties.K8sPatchVersion.Default
	if want == "" || strings.TrimPrefix(lock.NodeImage.KubernetesVersions, "v") != want {
		t.Errorf("the lock's node image Kubernetes is %s; nkectlKubernetesProvision passes k8sPatchVersion %q", lock.NodeImage.KubernetesVersions, want)
	}
	var versions struct {
		IPXE map[string]struct {
			ImageURL string `yaml:"image_url"`
		} `yaml:"datahall_provision_ipxe"`
	}
	read("nvidia/dsx/playbooks/vars/versions.yml", &versions)
	release := "/dsx-qcows-nvke-" + strings.TrimPrefix(lock.Components.Node.Ref, "v") + "/"
	if image := versions.IPXE["aarch64"].ImageURL; !strings.Contains(image, release) {
		t.Errorf("the lock's node image is %s; the collection boots the arm64 node image at %s", lock.Components.Node.Ref, image)
	}
}
