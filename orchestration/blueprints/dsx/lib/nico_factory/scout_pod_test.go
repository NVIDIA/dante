// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import "testing"

func TestScoutPodSelectionWithRetainedMigrationJobs(t *testing.T) {
	pod := func(phase, ip string, terminating bool) map[string]any {
		metadata := map[string]any{}
		if terminating {
			metadata["deletionTimestamp"] = "2026-10-28T17:57:26Z"
		}
		return map[string]any{"metadata": metadata, "status": map[string]any{"phase": phase, "podIP": ip}}
	}
	current := pod("Running", "192.0.2.10", false)
	retained := []any{pod("Failed", "192.0.2.11", false), pod("Succeeded", "192.0.2.12", false), pod("Running", "192.0.2.13", true)}
	for _, tc := range []struct {
		name  string
		items []any
		want  string
	}{
		{"terminal jobs and retiring pod", append(append([]any{}, retained...), current), "192.0.2.10"},
		{"terminal jobs alone", retained, ""},
		{"two active pods", []any{current, pod("Running", "192.0.2.14", false)}, ""},
		{"pending pod without address", []any{pod("Pending", "", false)}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := scoutPodIP(map[string]any{"items": tc.items})
			if got != tc.want || (err != nil) != (tc.want == "") {
				t.Fatalf("address=%q error=%v; wanted address %q", got, err, tc.want)
			}
		})
	}
}
