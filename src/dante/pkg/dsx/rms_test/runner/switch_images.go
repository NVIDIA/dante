// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package runner

import (
	"encoding/json"
	"fmt"
)

func validateSwitchImageListing(raw, filename string, expectedPresent bool) error {
	var listing any
	if err := json.Unmarshal([]byte(raw), &listing); err != nil {
		return fmt.Errorf("parse image listing: %w", err)
	}

	if present := imageListingContains(listing, filename); present != expectedPresent {
		return fmt.Errorf("image %q present=%t, expected %t", filename, present, expectedPresent)
	}
	return nil
}

func imageListingContains(value any, filename string) bool {
	switch value := value.(type) {
	case string:
		return value == filename
	case []any:
		for _, item := range value {
			if imageListingContains(item, filename) {
				return true
			}
		}
	case map[string]any:
		for key, item := range value {
			if key == filename || imageListingContains(item, filename) {
				return true
			}
		}
	}
	return false
}

func validateSwitchImageJob(raw, expectedOutcome string) error {
	var result struct {
		Status        string `json:"status"`
		TargetBuildID string `json:"target_build_id"`
		InstallJobID  string `json:"install_job_id"`
		After         struct {
			CurrentBuildID string `json:"current_build_id"`
		} `json:"after"`
	}
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		return fmt.Errorf("parse switch image job result: %w", err)
	}

	switch result.Status {
	case "success":
		if result.InstallJobID == "" || result.TargetBuildID == "" || result.After.CurrentBuildID != result.TargetBuildID {
			return fmt.Errorf("successful image job omitted install evidence or target build readback")
		}
	case "already_up_to_date":
		if result.TargetBuildID == "" {
			return fmt.Errorf("already-up-to-date image job omitted target build ID")
		}
	default:
		return fmt.Errorf("image job outcome %q is not a successful install or idempotent completion", result.Status)
	}

	if result.Status != expectedOutcome && expectedOutcome != "success_or_already_up_to_date" {
		return fmt.Errorf("image job outcome %q, expected %q", result.Status, expectedOutcome)
	}
	return nil
}
