// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nvcf

import (
	"errors"
)

var (
	ErrClusterExists   = errors.New("Cluster with this name already exists")
	ErrClusterNotFound = errors.New("Cluster with this name not found")
)
