// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"gopkg.in/yaml.v3"
	"testing"
)

func TestArtifactPublicationInheritance(t *testing.T) {
	conf, err := LoadWorkflowConfigFromLiteral(`global:
  image_registry:
    repository: nvcr.io/org/team
    artifact_publish: true
tasks:
  deploy-nico:
    deploy-nico-vms:
      image_registry:
        artifact_publish: false
`)
	if err != nil {
		t.Fatal(err)
	}
	parent := conf.Tasks.DeployNico.ImageRegistry.WithDefaults(conf.ImageRegistryDefaults())
	legacy := conf.Tasks.DeployNico.DeployNicoVms.ImageRegistry.WithDefaults(parent)
	dpf := conf.Tasks.DeployNico.PrepareNicoDpf.ImageRegistry.WithDefaults(parent)
	if parent.ArtifactPublish == nil || !*parent.ArtifactPublish {
		t.Fatal("parent lost workflow publication opt-in")
	}
	if legacy.ArtifactPublish == nil || *legacy.ArtifactPublish {
		t.Fatal("explicit read-only override lost")
	}
	if dpf.ArtifactPublish == nil || !*dpf.ArtifactPublish {
		t.Fatal("DPF lost inherited publication opt-in")
	}
	rendered, err := yaml.Marshal(conf.Tasks.DeployNico.PrepareNicoDpf.ImageRegistry)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := yaml.Unmarshal(rendered, &fields); err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["artifact_publish"]; ok {
		t.Fatal("rendering converted an inherited default into an explicit setting")
	}
}

func TestArtifactBundleTagInheritance(t *testing.T) {
	conf, err := LoadWorkflowConfigFromLiteral(`global:
  image_registry:
    repository: nvcr.io/org/team
    artifact_tag: bundle-1.0.3
tasks:
  deploy-nico:
    deploy-nico-vms:
      image_registry:
        artifact_tag: explicit-2.0.0
`)
	if err != nil {
		t.Fatal(err)
	}
	parent := conf.Tasks.DeployNico.ImageRegistry.WithDefaults(conf.ImageRegistryDefaults())
	legacy := conf.Tasks.DeployNico.DeployNicoVms.ImageRegistry.WithDefaults(parent)
	dpf := conf.Tasks.DeployNico.PrepareNicoDpf.ImageRegistry.WithDefaults(parent)
	if parent.ArtifactTag != "bundle-1.0.3" || dpf.ArtifactTag != parent.ArtifactTag || legacy.ArtifactTag != "explicit-2.0.0" {
		t.Fatalf("artifact bundle inheritance: parent=%q legacy=%q dpf=%q", parent.ArtifactTag, legacy.ArtifactTag, dpf.ArtifactTag)
	}
	if parent.Tag != "" || dpf.Tag != "" || legacy.Tag != "" {
		t.Fatal("artifact bundle selection changed container image tags")
	}
	data, err := yaml.Marshal(dpf)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := yaml.Unmarshal(data, &fields); err != nil || fields["artifact_tag"] != "bundle-1.0.3" {
		t.Fatalf("rendering lost artifact bundle: %s %v", data, err)
	}
}
