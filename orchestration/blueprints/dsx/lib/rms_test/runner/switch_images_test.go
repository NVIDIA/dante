// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package runner

import "testing"

func TestValidateSwitchImageListingChecksExactFilename(t *testing.T) {
	listing := `{"files":{"nvos-9.8.8.bin":{"size":1024}},"current":"nvos-9.8.7"}`
	if err := validateSwitchImageListing(listing, "nvos-9.8.8.bin", true); err != nil {
		t.Fatal(err)
	}
	if err := validateSwitchImageListing(listing, "nvos-9.8.8.bin", false); err == nil {
		t.Fatal("expected present image to fail absence assertion")
	}
	if err := validateSwitchImageListing(listing, "nvos-9.8.8", false); err != nil {
		t.Fatal(err)
	}
	if err := validateSwitchImageListing(`{`, "nvos-9.8.8.bin", false); err == nil {
		t.Fatal("expected malformed RMS listing to fail")
	}
}

func TestValidateSwitchImageJobDistinguishesInstallFromIdempotence(t *testing.T) {
	installed := `{"status":"success","target_build_id":"nvos-9.8.8","install_job_id":"job-1","after":{"current_build_id":"nvos-9.8.8"}}`
	idempotent := `{"status":"already_up_to_date","target_build_id":"nvos-9.8.8"}`

	if err := validateSwitchImageJob(installed, "success"); err != nil {
		t.Fatal(err)
	}
	if err := validateSwitchImageJob(idempotent, "success_or_already_up_to_date"); err != nil {
		t.Fatal(err)
	}
	if err := validateSwitchImageJob(idempotent, "success"); err == nil {
		t.Fatal("expected idempotent job to fail full-install assertion")
	}
	if err := validateSwitchImageJob(`{"status":"success","target_build_id":"nvos-9.8.8"}`, "success"); err == nil {
		t.Fatal("expected successful job without install evidence to fail")
	}
}
