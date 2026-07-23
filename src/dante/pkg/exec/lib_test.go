// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exec

import (
	"bytes"
	"testing"

	"github.com/google/uuid"
	"gotest.tools/v3/assert"
)

func TestStandardExec(t *testing.T) {
	cmd := Command("cat")
	cmd.execMode = "standard"

	in := uuid.NewString()
	cmd.Stdin = bytes.NewBuffer([]byte(in))
	out := bytes.NewBuffer(make([]byte, 0))
	cmd.Stdout = out

	err := cmd.Run()
	assert.NilError(t, err)

	assert.Equal(t, out.String(), in)
}
