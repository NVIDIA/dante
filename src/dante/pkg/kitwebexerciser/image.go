// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kitwebexerciser

import (
	"fmt"
	"image/png"
	"os"

	"github.com/nvidia/dante/src/dante/pkg/imdiff"
)

// ImageComparison contains the result of comparing two images.
type ImageComparison struct {
	Match            bool    `json:"match" helptext:"Whether images match within threshold"`
	Difference       float64 `json:"difference" helptext:"Percentage of pixels that differ"`
	DiffPixels       int     `json:"diffPixels" helptext:"Number of pixels that differ"`
	TotalPixels      int     `json:"totalPixels" helptext:"Total number of pixels compared"`
	Threshold        float64 `json:"threshold" helptext:"Maximum allowed difference threshold"`
	ExceedsThreshold bool    `json:"exceedsThreshold" helptext:"Whether difference exceeds threshold"`
	Message          string  `json:"message" helptext:"Human-readable comparison result"`
}

// compareImages compares two PNG images and generates a diff image if they differ.
// Returns comparison results including whether the difference exceeds the threshold.
func compareImages(baselinePath, currentPath, diffPath string, maxThreshold float64) (ImageComparison, error) {
	// Read baseline image
	baselineFile, err := os.Open(baselinePath)
	if err != nil {
		return ImageComparison{}, fmt.Errorf("failed to open baseline image: %w", err)
	}
	defer baselineFile.Close()

	baselineImg, err := png.Decode(baselineFile)
	if err != nil {
		return ImageComparison{}, fmt.Errorf("failed to decode baseline image: %w", err)
	}

	// Read current image
	currentFile, err := os.Open(currentPath)
	if err != nil {
		return ImageComparison{}, fmt.Errorf("failed to open current image: %w", err)
	}
	defer currentFile.Close()

	currentImg, err := png.Decode(currentFile)
	if err != nil {
		return ImageComparison{}, fmt.Errorf("failed to decode current image: %w", err)
	}

	// Use imdiff package to compare images
	diffResult, err := imdiff.DiffImages(imdiff.ImageDiffRequest{
		A: baselineImg,
		B: currentImg,
	})
	if err != nil {
		return ImageComparison{}, fmt.Errorf("image comparison failed: %w", err)
	}

	// Convert match percentage to difference percentage
	// imdiff returns 1.0 for perfect match, 0.0 for no match
	matchPct, _ := diffResult.MatchPct.Float64()
	differencePercentage := (1.0 - matchPct) * 100.0

	// Check if difference exceeds threshold
	exceedsThreshold := differencePercentage > maxThreshold

	// Calculate total pixels for reporting
	baselineBounds := baselineImg.Bounds()
	totalPixels := baselineBounds.Dx() * baselineBounds.Dy()

	var message string
	if differencePercentage < 0.01 {
		message = "Images match perfectly (< 0.01% difference)"
	} else if exceedsThreshold {
		message = fmt.Sprintf("Images differ (%.2f%% difference) - exceeds %.1f%% threshold",
			differencePercentage, maxThreshold)
	} else {
		message = fmt.Sprintf("Images differ (%.2f%% difference) - within %.1f%% threshold",
			differencePercentage, maxThreshold)
	}

	return ImageComparison{
		Match:            !exceedsThreshold,
		Difference:       differencePercentage,
		DiffPixels:       0, // Not calculated by imdiff
		TotalPixels:      totalPixels,
		Threshold:        maxThreshold,
		ExceedsThreshold: exceedsThreshold,
		Message:          message,
	}, nil
}
