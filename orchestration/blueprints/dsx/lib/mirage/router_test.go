// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package mirage

import (
	"context"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/mirage/types"
)

func TestRouterDryRunValidatesBeforeSSH(t *testing.T) {
	r := types.Router{Name: "mirage-tor", ImageFingerprint: strings.Repeat("a", 64), RouterID: "10.120.0.2", ASN: 65000, Workers: []string{"worker-1"}}
	client := RouterClient{DryRun: true}
	for _, run := range []func(context.Context, string, types.Router) error{client.Prepare, client.WaitReady, client.Destroy} {
		if err := run(context.Background(), "workshop", r); err != nil {
			t.Fatal(err)
		}
		duplicate := r
		duplicate.Workers = []string{"worker-1", "worker-1"}
		if err := run(context.Background(), "workshop", duplicate); err == nil {
			t.Fatal("accepted duplicate worker attachment")
		}
	}
}
