// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package errors provides custom error types and error handling utilities for Dante.
package errors

import (
	"errors"
)

func New(s string) error {
	return errors.New(s)
}

var (
	ErrInvalidConfig = errors.New("invalid config options passed")
)
