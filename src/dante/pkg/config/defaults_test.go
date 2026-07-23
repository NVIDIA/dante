// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"reflect"
	"testing"

	"gotest.tools/v3/assert"
)

// A struct containing an unsupported kind to trigger the error path
type withUnsafeKind struct {
	ChanField chan int `yaml:"chan_field"`
}

type withCollections struct {
	M map[string]string `yaml:"m"`
	S []int             `yaml:"s"`
}

func TestInitializeStructDefaults_UnsupportedKindErrors(t *testing.T) {
	cfg := &withUnsafeKind{}
	err := initializeStructDefaults(cfg)
	assert.Assert(t, err != nil)
}

func TestInitializeStructDefaults_InitializesMapAndSlice(t *testing.T) {
	cfg := &withCollections{}
	err := initializeStructDefaults(cfg)
	assert.NilError(t, err)
	// Map must be non-nil and empty
	if cfg.M == nil || len(cfg.M) != 0 {
		t.Fatalf("expected initialized empty map, got %#v", cfg.M)
	}
	// Slice must be non-nil and empty
	if cfg.S == nil || len(cfg.S) != 0 {
		t.Fatalf("expected initialized empty slice, got %#v", cfg.S)
	}
}

// Safety check: recursion into nested structs works and doesn't panic
func TestInitializeStructDefaults_RecursesIntoStructs(t *testing.T) {
	type inner struct {
		M map[string]int `yaml:"m"`
	}
	type outer struct {
		In inner `yaml:"in"`
	}
	cfg := &outer{}
	err := initializeStructDefaults(cfg)
	assert.NilError(t, err)
	if cfg.In.M == nil || len(cfg.In.M) != 0 {
		t.Fatalf("expected initialized map in nested struct, got %#v", cfg.In.M)
	}
}

// Ensure no-ops for basic scalar kinds
func TestInitializeStructDefaults_NoOpsForScalars(t *testing.T) {
	type scalars struct {
		B bool   `yaml:"b"`
		I int    `yaml:"i"`
		S string `yaml:"s"`
	}
	cfg := &scalars{}
	err := initializeStructDefaults(cfg)
	assert.NilError(t, err)
	if cfg.B || cfg.I != 0 || cfg.S != "" {
		t.Fatalf("expected zero values preserved, got: %#v", cfg)
	}
}

// Guard: ensure we continue to only process structs/pointers to structs
func TestProcessStructDefaults_NonStructIsNoop(t *testing.T) {
	v := reflect.ValueOf(42)
	err := processStructDefaults(v)
	assert.NilError(t, err)
}

func TestDefaultsBasics(t *testing.T) {
	testYaml := `
global:
    defaults:
        version: "valid"
tasks:
    deploy-gxcache:
        version: ""
    deploy-ucc:
        version: ""
`
	c := createConfig(t, testYaml)
	c, err := applyConfiguredDefaults(c)
	assert.NilError(t, err)

	assert.DeepEqual(t, c.Tasks.DeployGxcache.Version, "valid")
	assert.DeepEqual(t, c.Tasks.DeployUcc.Version, "valid")
}

func TestDefaultsDefaultTag(t *testing.T) {
	testYaml := `
global:
    defaults:
      version: "1.9.1"
tasks:
    deploy-ucc:
      # no need to specify microk8s section. If the section is present, it will still be overridden.
    deploy-gxcache:
      version: "1.9.0"
`
	c := createConfig(t, testYaml)
	c, err := applyConfiguredDefaults(c)
	assert.NilError(t, err)
	assert.DeepEqual(t, c.Tasks.DeployGxcache.Version, "1.9.0")
	assert.DeepEqual(t, c.Tasks.DeployUcc.Version, "1.9.1")
}

func TestDefaultsNested(t *testing.T) {
	testYaml := `
global:
    defaults:
      eks: 
        base_domain: "valid"
tasks:
    deploy_k8s:
      eks:
        base_domain: ""
`
	c := createConfig(t, testYaml)
	c, err := applyConfiguredDefaults(c)
	assert.NilError(t, err)

	assert.DeepEqual(t, c.Tasks.DeployK8s.EKS.BaseDomain, "valid")
}

func TestDefaultsZero(t *testing.T) {
	testYaml := `
global:
    defaults:
        version: "invalid"
tasks:
    deploy-gxcache:
        version: "valid"
    deploy-ucc:
        version: "valid"
`
	c := createConfig(t, testYaml)
	c, err := applyConfiguredDefaults(c)
	assert.NilError(t, err)

	assert.DeepEqual(t, c.Tasks.DeployGxcache.Version, "valid")
	assert.DeepEqual(t, c.Tasks.DeployUcc.Version, "valid")
}

func TestDefaultsStringSlice(t *testing.T) {
	testYaml := `
global:
    defaults:
        eks:
            availability_zones: ["a", "b"]
tasks:
    deploy-k8s: {}
    destroy-k8s: {}
`
	c := createConfig(t, testYaml)
	c, err := applyConfiguredDefaults(c)
	assert.NilError(t, err)

	t.Logf("%+v", c.Tasks.DeployK8s.EKS.AvailabilityZones)
	assert.DeepEqual(t, c.Tasks.DeployK8s.EKS.AvailabilityZones, []string{"a", "b"})
	assert.DeepEqual(t, c.Tasks.DestroyK8s.EKS.AvailabilityZones, []string{"a", "b"})
}
