// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package imdiff

import (
	"fmt"
	"image"
	"math"
	"math/big"
)

// ImageReviewHint returns a human-readable block to append to a comparison
// failure error. It tells the operator which files to look at and, if the
// images are visually acceptable, what value to set configField to in dante.yaml.
//
// The suggested threshold is the observed score rounded down to two decimal
// places (e.g. score=0.9167 → "0.91"). This gives the operator a concrete
// starting point; they should add their own safety margin before committing.
func ImageReviewHint(capturePath, goldenPath, configField string, score float64) string {
	suggested := math.Floor(score*100) / 100
	return fmt.Sprintf(
		"  Captured frame : %s\n  Golden image   : %s\n  If these look correct, set %s: %.2f in dante.yaml",
		capturePath, goldenPath, configField, suggested,
	)
}

type ImageDiffRequest struct {
	A image.Image
	B image.Image
}

type ImageDiffResponse struct {
	MatchPct *big.Float
}

// DiffImages returns the sum of squared similarities (higher = more similar).
// Computation is done in float64 (sufficient precision for uint16 channel values)
// and wrapped in big.Float to keep the public API stable.
func DiffImages(req ImageDiffRequest) (out ImageDiffResponse, err error) {
	if req.A == nil || req.B == nil {
		return out, fmt.Errorf("imdiff: DiffImages: both request images must be non-nil")
	}

	recA := req.A.Bounds()
	recB := req.B.Bounds()
	if recA.Min != recB.Min {
		return out, fmt.Errorf("imdiff: image shapes don't match - resize images")
	}
	if recA.Max != recB.Max {
		return out, fmt.Errorf("imdiff: image shapes don't match - resize images")
	}

	h := recA.Max.Y - recA.Min.Y
	w := recA.Max.X - recA.Min.X
	if h == 0 || w == 0 {
		return out, fmt.Errorf("imdiff: DiffImages: image has zero dimension (w=%d h=%d)", w, h)
	}

	var total float64

	// Fast path: both images are *image.RGBA (common for png.Decode + browser captures).
	// Direct Pix access avoids interface dispatch; uint8 values divide by 255 instead
	// of the uint16-scaled 0xffff (equivalent: .RGBA() returns r*0x101, and 0x101/0xffff = 1/255).
	if rgbaA, ok := req.A.(*image.RGBA); ok {
		if rgbaB, ok := req.B.(*image.RGBA); ok {
			x0A := recA.Min.X - rgbaA.Rect.Min.X
			y0A := recA.Min.Y - rgbaA.Rect.Min.Y
			x0B := recA.Min.X - rgbaB.Rect.Min.X
			y0B := recA.Min.Y - rgbaB.Rect.Min.Y
			for m := range h {
				rowA := rgbaA.Pix[(y0A+m)*rgbaA.Stride+x0A*4:]
				rowB := rgbaB.Pix[(y0B+m)*rgbaB.Stride+x0B*4:]
				for n := range w {
					pa := rowA[n*4:]
					pb := rowB[n*4:]
					for c := range 4 {
						d := math.Abs(float64(pa[c])-float64(pb[c])) / 255.0
						s := 1.0 - d
						total += s * s
					}
				}
			}
			return ImageDiffResponse{MatchPct: big.NewFloat(total / float64(h*w*4))}, nil
		}
	}

	// Generic fallback: row-major (Y outer, X inner) for cache-friendly access.
	for j := recA.Min.Y; j < recA.Max.Y; j++ {
		for i := recA.Min.X; i < recA.Max.X; i++ {
			ar, ag, ab, aa := req.A.At(i, j).RGBA()
			br, bg, bb, ba := req.B.At(i, j).RGBA()

			for _, p := range [4][2]uint32{{ar, br}, {ag, bg}, {ab, bb}, {aa, ba}} {
				d := math.Abs(float64(p[0])-float64(p[1])) / 0xffff
				s := 1.0 - d
				total += s * s
			}
		}
	}

	return ImageDiffResponse{
		MatchPct: big.NewFloat(total / float64(h*w*4)),
	}, nil
}
