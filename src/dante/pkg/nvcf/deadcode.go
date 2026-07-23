// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nvcf

func init() {
	c := Client{}
	// exceptions
	// These are not usable via the API without a specific key
	// So let's leave them until the API supports regular ol' keys
	_ = c.CreateCluster
	_ = c.RotateClusterServiceKey
}
