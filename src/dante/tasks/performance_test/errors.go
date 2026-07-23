// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package performance_test

import "errors"

// Sentinel errors for task result classification.
// These are used by core.classifyTaskError to map failures to low-cardinality
// metric labels without relying on error message string matching.
//
// See OMPE-93633 for the SLO result classification design.
var (
	// ErrConnectionFailed indicates the stream connection could not be established
	// (WebRTC negotiation failure, browser startup failure, stream disconnected).
	ErrConnectionFailed = errors.New("connection failed")

	// ErrFirstFrameFailed indicates the first frame could not be captured
	// after the stream connection was established.
	ErrFirstFrameFailed = errors.New("first frame capture failed")

	// ErrMacroFailed indicates the command macro execution failed
	// (Kit hung, timed out, or returned ERROR status).
	ErrMacroFailed = errors.New("command macro failed")

	// ErrConfigInvalid indicates a configuration error prevented the task
	// from starting (no browsers configured, missing required settings).
	ErrConfigInvalid = errors.New("invalid task configuration")
)
