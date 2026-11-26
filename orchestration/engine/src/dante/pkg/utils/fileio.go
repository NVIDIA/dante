// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package utils

import "os"

// WriteFileWorldReadable writes data to a file with world-readable permissions (0666).
// This is useful for report output files that need to be accessible by other users/processes.
func WriteFileWorldReadable(name string, data []byte) error {
	return os.WriteFile(name, data, 0666)
}

// MkdirAllWorldReadable creates a directory (and any necessary parents) with world-readable permissions (0777).
// This is useful for report output directories that need to be accessible by other users/processes.
func MkdirAllWorldReadable(path string) error {
	return os.MkdirAll(path, 0777)
}
