// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import "testing"

func TestInfraSimReceiptProducerRequiresMatchingEnvironment(t *testing.T) {
	_, r, _, k := receiptFixture(t)
	container := obj(array(obj(k.pod["spec"])["containers"])[0])
	container["command"] = []any{"/infrasim"}
	if err := verifyBootReceiptProducer(k.pod, r.HardwareBootReceiptSecret); err == nil {
		t.Fatal("InfraSim accepted legacy receipt environment")
	}
	env := array(container["env"])
	obj(env[0])["name"] = "INFRASIM_BOOT_RECEIPT_TOKEN_FILE"
	if err := verifyBootReceiptProducer(k.pod, r.HardwareBootReceiptSecret); err == nil {
		t.Fatal("mixed receipt environment accepted")
	}
	obj(env[1])["name"] = "INFRASIM_BOOT_RECEIPT_SOURCE_ID"
	if err := verifyBootReceiptProducer(k.pod, r.HardwareBootReceiptSecret); err != nil {
		t.Fatal(err)
	}
}
