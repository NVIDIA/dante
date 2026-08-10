// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package proxy

import (
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/net/idna"
)

func TestIDNARejectsPunycodeThatDecodesToASCIIOnlyLabel(t *testing.T) {
	unicodeName, err := idna.Lookup.ToUnicode("xn--example-.com")

	require.Error(t, err)
	require.Equal(t, "example.com", unicodeName)
}
