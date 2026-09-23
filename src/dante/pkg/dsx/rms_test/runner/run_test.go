// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package runner

import (
	"testing"
	"time"

	pb "github.com/nvidia/dante/src/dante/pkg/dsx/rms_test/runnerpb"
)

func TestTestTimeoutUsesProcedureLimits(t *testing.T) {
	fallback := 5 * time.Minute

	tests := []struct {
		name string
		test step
		want time.Duration
	}{
		{name: "fallback", test: step{}, want: fallback},
		{name: "timeout", test: step{TimeoutSeconds: 180}, want: 180 * time.Second},
		{name: "poll timeout", test: step{PollTimeoutSeconds: 600}, want: 600 * time.Second},
		{name: "poll timeout precedence", test: step{TimeoutSeconds: 180, PollTimeoutSeconds: 600}, want: 600 * time.Second},
		{
			name: "firmware object phase limits",
			test: step{
				Action:                           "firmware_object_lifecycle",
				ObjectAvailabilityTimeoutSeconds: 120,
				FirmwareJobTimeoutSeconds:        180,
				SwitchImageJobTimeoutSeconds:     300,
			},
			want: 23 * time.Minute,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := testTimeout(test.test, fallback); got != test.want {
				t.Fatalf("timeout is %s, expected %s", got, test.want)
			}
		})
	}
}

func TestRequireExactNodeIDsRejectsIncompleteResults(t *testing.T) {
	nodes := []*pb.NodeInfo{{NodeId: "switch-01"}, {NodeId: "switch-02"}}
	if err := requireExactNodeIDs(nodes, []string{"switch-01"}, "BatchRead"); err == nil {
		t.Fatal("expected incomplete batch results to fail")
	}

	if err := requireExactNodeIDs(nodes, []string{"switch-01", "switch-02"}, "BatchRead"); err != nil {
		t.Fatal(err)
	}
}
