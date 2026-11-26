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

func TestProcessStructDefaults_NonStructIsNoop(t *testing.T) {
	v := reflect.ValueOf(42)
	err := processStructDefaults(v)
	assert.NilError(t, err)
}
