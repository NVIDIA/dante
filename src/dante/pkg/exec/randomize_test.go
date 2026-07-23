// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exec

import (
	"reflect"
	"testing"
)

type randomizeChild struct {
	Count int
}

type randomizeTarget struct {
	Name   string
	Active bool
	Nums   []int
	Meta   map[string]int
	Child  *randomizeChild
}

func TestRandomizeStruct(t *testing.T) {
	in := randomizeTarget{}
	if err := RandomizeStruct(&in); err != nil {
		t.Fatalf("RandomizeStruct returned error: %v", err)
	}

	if in.Name == "" {
		t.Fatalf("expected randomized Name")
	}
	if len(in.Nums) == 0 {
		t.Fatalf("expected randomized Nums")
	}
	if len(in.Meta) == 0 {
		t.Fatalf("expected randomized Meta")
	}
	if in.Child == nil {
		t.Fatalf("expected randomized Child")
	}
}

func TestRandomizeStructRejectsNonPointer(t *testing.T) {
	in := randomizeTarget{}
	if err := RandomizeStruct(in); err == nil {
		t.Fatalf("expected error for non-pointer target")
	}
}

func TestRandomizeStructIsDeterministicForType(t *testing.T) {
	t.Setenv(randomizeSeedEnv, "4242")

	first := randomizeTarget{}
	if err := RandomizeStruct(&first); err != nil {
		t.Fatalf("RandomizeStruct returned error: %v", err)
	}

	second := randomizeTarget{}
	if err := RandomizeStruct(&second); err != nil {
		t.Fatalf("RandomizeStruct returned error: %v", err)
	}

	if !reflect.DeepEqual(first, second) {
		t.Fatalf("expected deterministic randomization for same type and seed")
	}
}

func TestRandomizeStructChangesWithSeed(t *testing.T) {
	t.Setenv(randomizeSeedEnv, "111")
	first := randomizeTarget{}
	if err := RandomizeStruct(&first); err != nil {
		t.Fatalf("RandomizeStruct returned error: %v", err)
	}

	t.Setenv(randomizeSeedEnv, "222")
	second := randomizeTarget{}
	if err := RandomizeStruct(&second); err != nil {
		t.Fatalf("RandomizeStruct returned error: %v", err)
	}

	if reflect.DeepEqual(first, second) {
		t.Fatalf("expected different outputs for different seeds")
	}
}
