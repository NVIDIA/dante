// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_application

import (
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/config"

	"gotest.tools/v3/assert"
)

func TestBrowsersList(t *testing.T) {
	t.Run("default values", func(t *testing.T) {
		c, err := config.LoadWorkflowConfigFromLiteral("")
		assert.NilError(t, err)
		assert.DeepEqual(t, c.Tasks.ValidateApplication.KAS.FrameCapture.CaptureBrowsers, []string{"chromium", "firefox"})
	})
}

func TestCaptureFrameBoolBehavior(t *testing.T) {
	t.Run("default values", func(t *testing.T) {
		c, err := config.LoadWorkflowConfigFromLiteral("")
		assert.NilError(t, err)
		assert.DeepEqual(t, c.Tasks.ValidateApplication.KAS.FrameCapture.CaptureFrame, false)
	})
	t.Run("disable frame capture", func(t *testing.T) {
		lit := `
tasks:
  validate-application:
    kas:
      frame_capture:
        capture_frame: true
`
		c, err := config.LoadWorkflowConfigFromLiteral(lit)
		assert.NilError(t, err)
		assert.DeepEqual(t, c.Tasks.ValidateApplication.KAS.FrameCapture.CaptureFrame, true)
	})
}
