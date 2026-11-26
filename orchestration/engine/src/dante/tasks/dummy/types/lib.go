// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dummy

type Result struct {
}

type Config struct {
	OutputFile string `yaml:"output_file" report:"true" helptext:"Output file path relative to reports/<timestamp>/"`
}
