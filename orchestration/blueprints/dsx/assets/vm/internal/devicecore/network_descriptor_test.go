// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package devicecore

import (
	"os"
	"testing"
)

func TestDeviceNetworkRejectsRegularFile(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "not-a-tap")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := checkNetworkDescriptor(int(file.Fd())); err == nil {
		t.Fatal("regular file was accepted as a native TAP")
	}
}
