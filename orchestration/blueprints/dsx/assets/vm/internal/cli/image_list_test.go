// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/vm/internal/app"
	"github.com/nvidia/dante/src/vm/internal/buildinput"
	"github.com/nvidia/dante/src/vm/internal/domain"
)

func TestImageListJSONPreservesBuildIdentity(t *testing.T) {
	var stdout, stderr bytes.Buffer
	c := New(&stdout, &stderr)
	key := "sha256:" + strings.Repeat("a", 64)
	c.application.Images.List = func(context.Context, app.ListImagesRequest) (app.ListImagesResponse, error) {
		return app.ListImagesResponse{Images: []domain.Image{{Tag: "nico-local-dpf/host", Hash: key, Current: true, Arch: "aarch64", BuildInput: &buildinput.Metadata{Hash: key}}}}, nil
	}
	if code := c.imagesList(context.Background(), nil, false, true, "vm image list"); code != 0 {
		t.Fatalf("code %d: %s", code, &stderr)
	}
	var images []domain.Image
	if err := json.Unmarshal(stdout.Bytes(), &images); err != nil {
		t.Fatal(err)
	}
	if len(images) != 1 || images[0].BuildInput == nil || images[0].BuildInput.Hash != key || images[0].Tag != "nico-local-dpf/host" {
		t.Fatalf("lost build identity: %+v", images)
	}
	stdout.Reset()
	if code := c.imagesList(context.Background(), nil, true, true, "vm image list"); code == 0 || stdout.Len() != 0 {
		t.Fatal("combined --quiet and --json accepted")
	}
}
