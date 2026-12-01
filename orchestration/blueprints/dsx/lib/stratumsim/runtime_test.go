// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package stratumsim

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestInfraSimRuntimeUsesNativeCommandAndEnvironment(t *testing.T) {
	req := normalize(Request{RuntimeBinary: "/infrasim", InitialUEFIPasswordSecret: "uefi", BootReceiptAuthSecret: "receipts"})
	manifest := deployment(req, "dataset", "selection")
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{`"command":["/infrasim"]`, `INFRASIM_REDFISH_SERIAL_FORMAT`, `INFRASIM_BOOT_RECEIPT_TOKEN_FILE`, `INFRASIM_BOOT_RECEIPT_SOURCE_ID`, `INFRASIM_INITIAL_UEFI_PASSWORD`} {
		if !strings.Contains(string(raw), name) {
			t.Fatalf("missing runtime contract %s", name)
		}
	}
	if strings.Contains(string(raw), `"STRATUMSIM_`) {
		t.Fatal("legacy environment leaked into InfraSim runtime")
	}
	client, cluster, _, request := testClient(t)
	request.RuntimeBinary = "/bin/sh"
	if _, err := client.Deploy(context.Background(), request); err == nil || cluster.reads != 0 || len(cluster.applied) != 0 {
		t.Fatal("invalid executable reached cluster", err)
	}
}
