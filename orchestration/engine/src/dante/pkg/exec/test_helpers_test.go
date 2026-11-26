// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exec

import "testing"

func withExecMode(t *testing.T, mode, recordFile string) {
	t.Helper()
	prevMode := DefaultExecMode
	prevFile := DefaultRecordFile
	DefaultExecMode = normalizeExecMode(mode)
	DefaultRecordFile = recordFile
	t.Cleanup(func() {
		DefaultExecMode = prevMode
		DefaultRecordFile = prevFile
	})
}
