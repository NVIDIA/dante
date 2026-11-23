// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package local_identity

import (
	"context"
	"errors"
	"testing"
)

// A new PKI mount has no issuer yet: OpenBao answers cert/ca with 400 "no
// default issuer currently configured", which means the CA is absent (the
// first run then generates or imports it). Other 400s stay errors.
func TestAPIReadsAPKIMountWithoutAnIssuerAsNotFound(t *testing.T) {
	remote := &fakeRemote{captureErr: errors.New("exit 2"), captures: map[string]string{baoScript: "Error reading pki_int/site/cert/ca: Error making API request.\n\nCode: 400. Errors:\n\n* no default issuer currently configured\n"}}
	bao := newOpenBao(remote, "/var/lib/dante/local-identity", "192.0.2.10")
	if _, err := bao.Read(context.Background(), "pki_int/site/cert/ca"); !errors.Is(err, errNotFound) {
		t.Fatalf("no issuer: err = %v", err)
	}
	remote.captures[baoScript] = "Error reading pki_int/site/roles/x: Error making API request.\n\nCode: 400. Errors:\n\n* invalid request\n"
	if _, err := bao.Read(context.Background(), "pki_int/site/roles/x"); err == nil || errors.Is(err, errNotFound) {
		t.Fatalf("other 400: err = %v", err)
	}
}
