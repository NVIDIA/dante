// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package imdiff

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"

	"gotest.tools/v3/assert"
)

func newImage() *image.RGBA {
	ImSize := 2
	i := image.NewRGBA(image.Rectangle{
		Min: image.Point{
			X: 0,
			Y: 0,
		},
		Max: image.Point{
			X: ImSize,
			Y: ImSize,
		},
	})
	return i
}

func TestImDiffBasics(t *testing.T) {
	black := color.RGBA{
		R: 0xff,
		B: 0xff,
		G: 0xff,
		A: 0xff,
	}
	StrideBound := 1

	t.Run("No Match", func(t *testing.T) {
		a := newImage()
		b := newImage()

		a.Set(0, 0, black)
		a.Set(1, 1, black)

		b.Set(1, 0, black)
		b.Set(0, 1, black)

		out, err := DiffImages(ImageDiffRequest{
			A: a,
			B: b,
		})
		assert.NilError(t, err)

		f, _ := out.MatchPct.Float64()
		assert.Equal(t, f, 0.0)
	})

	t.Run("Full Match", func(t *testing.T) {
		a := newImage()
		b := newImage()

		a.Set(0, 0, black)
		a.Set(StrideBound, StrideBound, black)
		b.Set(0, 0, black)
		b.Set(StrideBound, StrideBound, black)

		out, err := DiffImages(ImageDiffRequest{
			A: a,
			B: b,
		})
		assert.NilError(t, err)

		f, _ := out.MatchPct.Float64()
		assert.Assert(t, f == 1.0)
	})

	t.Run("Half Match - Overlap", func(t *testing.T) {
		a := newImage()
		b := newImage()

		a.Set(0, 0, black)
		a.Set(StrideBound, StrideBound, black)

		out, err := DiffImages(ImageDiffRequest{
			A: a,
			B: b,
		})
		assert.NilError(t, err)

		f, _ := out.MatchPct.Float64()
		assert.Assert(t, f == 0.5)
	})

	t.Run("Half Match - Colors", func(t *testing.T) {
		a := newImage()
		b := newImage()

		// No idea what this looks like IRL
		brownish := color.RGBA{
			R: 0xff / 2,
			G: 0xff / 2,
			B: 0xff / 2,
			A: 0xff / 2,
		}

		a.Set(0, 0, brownish)
		a.Set(StrideBound, 0, brownish)
		a.Set(0, StrideBound, brownish)
		a.Set(StrideBound, StrideBound, brownish)

		out, err := DiffImages(ImageDiffRequest{
			A: a,
			B: b,
		})
		assert.NilError(t, err)

		f, _ := out.MatchPct.Float64()
		assert.Assert(t, f < 0.51)
	})
}

func TestImDiffRealExample(t *testing.T) {
	araw, err := os.ReadFile("./test_assets/chromium_capture.png")
	assert.NilError(t, err)
	braw, err := os.ReadFile("./test_assets/firefox_capture.png")
	assert.NilError(t, err)

	a, err := png.Decode(bytes.NewBuffer(araw))
	assert.NilError(t, err)
	b, err := png.Decode(bytes.NewBuffer(braw))
	assert.NilError(t, err)

	out, err := DiffImages(ImageDiffRequest{
		A: a,
		B: b,
	})
	assert.NilError(t, err)
	f, _ := out.MatchPct.Float64()
	t.Log("Real score: ", f)
	assert.Assert(t, f > 0.8)
}

func TestImRepro(t *testing.T) {
	araw, err := os.ReadFile("./test_assets/marbles.png")
	assert.NilError(t, err)
	braw, err := os.ReadFile("./test_assets/broken.png")
	assert.NilError(t, err)

	a, err := png.Decode(bytes.NewBuffer(araw))
	assert.NilError(t, err)
	b, err := png.Decode(bytes.NewBuffer(braw))
	assert.NilError(t, err)

	out, err := DiffImages(ImageDiffRequest{
		A: a,
		B: b,
	})
	assert.NilError(t, err)
	f, _ := out.MatchPct.Float64()
	t.Log("Repro score: ", f)
	assert.Assert(t, f < 0.75)
}

func loadPNGBench(b *testing.B, path string) image.Image {
	b.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	img, err := png.Decode(bytes.NewBuffer(raw))
	if err != nil {
		b.Fatal(err)
	}
	return img
}

func BenchmarkDiffImages(b *testing.B) {
	a := loadPNGBench(b, "./test_assets/chromium_capture.png")
	c := loadPNGBench(b, "./test_assets/firefox_capture.png")
	b.ResetTimer()
	for range b.N {
		if _, err := DiffImages(ImageDiffRequest{A: a, B: c}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkFreqDiffImages(b *testing.B) {
	a := loadPNGBench(b, "./test_assets/chromium_capture.png")
	c := loadPNGBench(b, "./test_assets/firefox_capture.png")
	b.ResetTimer()
	for range b.N {
		if _, err := FreqDiffImages(FreqDiffRequest{A: a, B: c}); err != nil {
			b.Fatal(err)
		}
	}
}

// --- FreqDiffImages tests (DFT frequency-signature algorithm from ovc-validation) ---

func loadPNG(t *testing.T, path string) image.Image {
	t.Helper()
	raw, err := os.ReadFile(path)
	assert.NilError(t, err)
	img, err := png.Decode(bytes.NewBuffer(raw))
	assert.NilError(t, err)
	return img
}

// TestFreqDiffCrossBrowser verifies that the DFT algorithm recognises two
// captures of the same scene from different browsers as matching.
// Python calibration (threshold=4): is_similar=True, score=1.0000
func TestFreqDiffCrossBrowser(t *testing.T) {
	a := loadPNG(t, "./test_assets/chromium_capture.png")
	b := loadPNG(t, "./test_assets/firefox_capture.png")

	out, err := FreqDiffImages(FreqDiffRequest{A: a, B: b})
	assert.NilError(t, err)
	t.Logf("cross-browser freq score: %.4f (is_similar=%v)", out.SimilarityScore, out.IsSimilar)
	assert.Assert(t, out.SimilarityScore == 1.0,
		"expected all blocks to match for same scene across browsers")
	assert.Assert(t, out.IsSimilar)
}

// TestFreqDiffDifferentScene verifies that the DFT algorithm clearly
// distinguishes two captures from unrelated scenes.
// Python calibration (threshold=4): is_similar=False, score=0.1667 (2/12 blocks)
func TestFreqDiffDifferentScene(t *testing.T) {
	// marbles.png == ovc-validation/snapshots/chromium_capture.png (identical file)
	// broken.png  == ovc-validation/snapshots/golden.png           (identical file)
	a := loadPNG(t, "./test_assets/marbles.png")
	b := loadPNG(t, "./test_assets/broken.png")

	out, err := FreqDiffImages(FreqDiffRequest{A: a, B: b})
	assert.NilError(t, err)
	t.Logf("different-scene freq score: %.4f (is_similar=%v)", out.SimilarityScore, out.IsSimilar)
	assert.Assert(t, out.SimilarityScore < 0.5,
		"expected low similarity for images from different scenes")
	assert.Assert(t, !out.IsSimilar)
}

// TestFreqDiffSelfComparison verifies that an image compared to itself scores 1.0.
func TestFreqDiffSelfComparison(t *testing.T) {
	a := loadPNG(t, "./test_assets/chromium_capture.png")

	out, err := FreqDiffImages(FreqDiffRequest{A: a, B: a})
	assert.NilError(t, err)
	assert.Assert(t, out.SimilarityScore == 1.0)
	assert.Assert(t, out.IsSimilar)
}

// TestFreqDiffCustomThreshold checks that a higher DiffThreshold is more permissive.
func TestFreqDiffCustomThreshold(t *testing.T) {
	a := loadPNG(t, "./test_assets/marbles.png")
	b := loadPNG(t, "./test_assets/broken.png")

	// Default threshold=4 gives ~0.1667.
	out4, err := FreqDiffImages(FreqDiffRequest{A: a, B: b, DiffThreshold: 4})
	assert.NilError(t, err)

	// A very permissive threshold should score higher.
	out20, err := FreqDiffImages(FreqDiffRequest{A: a, B: b, DiffThreshold: 20})
	assert.NilError(t, err)

	t.Logf("threshold=4  score=%.4f", out4.SimilarityScore)
	t.Logf("threshold=20 score=%.4f", out20.SimilarityScore)
	assert.Assert(t, out20.SimilarityScore >= out4.SimilarityScore,
		"higher threshold must be at least as permissive as lower threshold")
}

// TestBothAlgorithmsCompare runs both the pixel-based DiffImages and the
// DFT-based FreqDiffImages on the same pairs and logs their scores side by side
// to illustrate the improved discriminability of the DFT approach.
//
//	Pair                       | Pixel score | DFT score
//	chromium vs firefox        |   ~0.827    |   1.000   ← DFT correctly accepts
//	marbles   vs broken        |   ~0.731    |   ~0.167  ← DFT clearly rejects
//
// The pixel algorithm's narrow gap (0.827 vs 0.731) makes threshold selection
// fragile; the DFT algorithm's wide gap (1.0 vs 0.167) is far easier to tune.
func TestBothAlgorithmsCompare(t *testing.T) {
	type pair struct {
		label string
		pathA string
		pathB string
	}
	pairs := []pair{
		{
			label: "chromium vs firefox (same scene, cross-browser)",
			pathA: "./test_assets/chromium_capture.png",
			pathB: "./test_assets/firefox_capture.png",
		},
		{
			// marbles.png and broken.png are identical to
			// ovc-validation/snapshots/chromium_capture.png and golden.png
			// respectively (verified by MD5).
			label: "marbles vs broken (different scenes; same files as ovc-validation chromium_capture+golden)",
			pathA: "./test_assets/marbles.png",
			pathB: "./test_assets/broken.png",
		},
	}

	for _, p := range pairs {
		t.Run(p.label, func(t *testing.T) {
			a := loadPNG(t, p.pathA)
			b := loadPNG(t, p.pathB)

			pixel, err := DiffImages(ImageDiffRequest{A: a, B: b})
			assert.NilError(t, err)
			pixelScore, _ := pixel.MatchPct.Float64()

			freq, err := FreqDiffImages(FreqDiffRequest{A: a, B: b})
			assert.NilError(t, err)

			t.Logf("pixel MatchPct=%.4f  |  freq SimilarityScore=%.4f (is_similar=%v)",
				pixelScore, freq.SimilarityScore, freq.IsSimilar)
		})
	}
}
