// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Ported from ovc-validation/validation/images.py (originally from Mjolnir/nvstreamer).

package imdiff

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sort"
)

const (
	// BlockSize is the tile width/height in pixels.
	BlockSize = 320
	// SigFreq is the number of low-frequency DFT components sampled per axis.
	SigFreq = 20
	// FreqDiffDefaultThreshold is the maximum number of signature bits that may
	// differ between two tiles for them to be counted as matching.
	FreqDiffDefaultThreshold = 4

	sigLen = SigFreq + SigFreq - 1 // 39 elements: dft[:SigFreq,0] ++ dft[0,1:SigFreq]
)

// FreqDiffRequest is the input for FreqDiffImages.
type FreqDiffRequest struct {
	A image.Image
	B image.Image
	// DiffThreshold is the per-tile bit-difference budget. 0 uses FreqDiffDefaultThreshold.
	DiffThreshold int
}

// FreqDiffResponse is the output of FreqDiffImages.
type FreqDiffResponse struct {
	IsSimilar       bool    // true when every tile matches
	SimilarityScore float64 // fraction of matching tiles (0.0–1.0)
}

// tileScratch holds pre-allocated working memory for one tileSignature call.
// Declaring it as a value type with fixed-size arrays keeps all buffers on the
// stack (or in the caller's heap slot) rather than allocating per tile.
type tileScratch struct {
	rowSums [BlockSize]float64
	colSums [BlockSize]float64
	amps    [sigLen]float64
	sorted  [sigLen]float64
	sig     [sigLen]bool
}

// FreqDiffImages compares two images using the Fourier-transform frequency-
// signature algorithm from ovc-validation. Images must have identical bounds.
//
// Each image is divided into BlockSize×BlockSize tiles. Per tile, a sigLen-bit
// binary signature is built from the amplitudes of the first SigFreq low-
// frequency components along each axis of the 2D DFT (computed without a full
// FFT library — see tileSignature). Two tiles match when they share at most
// DiffThreshold differing bits.
//
// SimilarityScore is the fraction of matching tiles; IsSimilar is true only
// when every tile matches.
func FreqDiffImages(req FreqDiffRequest) (FreqDiffResponse, error) {
	if req.A == nil || req.B == nil {
		return FreqDiffResponse{}, fmt.Errorf("imdiff: FreqDiffImages: both request images must be non-nil")
	}

	threshold := req.DiffThreshold
	if threshold == 0 {
		threshold = FreqDiffDefaultThreshold
	}

	boundsA := req.A.Bounds()
	boundsB := req.B.Bounds()
	if boundsA != boundsB {
		return FreqDiffResponse{}, fmt.Errorf("imdiff: image bounds don't match: %v vs %v", boundsA, boundsB)
	}

	w := boundsA.Max.X - boundsA.Min.X
	h := boundsA.Max.Y - boundsA.Min.Y

	gA := toGrayscale(req.A, boundsA)
	gB := toGrayscale(req.B, boundsB)

	ys := tileCoords(h)
	xs := tileCoords(w)

	var scrA, scrB tileScratch
	total, matching := 0, 0
	for _, y := range ys {
		for _, x := range xs {
			sigA := tileSignature(gA, w, y, x, &scrA)
			sigB := tileSignature(gB, w, y, x, &scrB)
			diff := 0
			for i := range sigA {
				if sigA[i] != sigB[i] {
					diff++
				}
			}
			total++
			if diff <= threshold {
				matching++
			}
		}
	}

	if total == 0 {
		return FreqDiffResponse{}, nil
	}

	score := float64(matching) / float64(total)
	return FreqDiffResponse{
		IsSimilar:       matching == total,
		SimilarityScore: score,
	}, nil
}

// toGrayscale returns a flat [row*width + col] float64 array of 8-bit luminance
// values (0–255), applying ITU-R BT.601 weights matching PIL Image.convert("L").
//
// For *image.RGBA (the common output of png.Decode and browser frame captures)
// the conversion is inlined using direct Pix slice access to avoid interface
// dispatch, boxing, and the color.GrayModel call overhead.
func toGrayscale(img image.Image, bounds image.Rectangle) []float64 {
	h := bounds.Max.Y - bounds.Min.Y
	w := bounds.Max.X - bounds.Min.X
	g := make([]float64, h*w)

	if rgba, ok := img.(*image.RGBA); ok {
		x0 := bounds.Min.X - rgba.Rect.Min.X
		y0 := bounds.Min.Y - rgba.Rect.Min.Y
		for m := range h {
			row := rgba.Pix[(y0+m)*rgba.Stride+x0*4:]
			base := m * w
			for n := range w {
				p := row[n*4:]
				// Matches color.GrayModel: r |= r<<8 scaling then BT.601 weights.
				// Pre-multiplied RGBA: for fully-opaque pixels Pix values equal
				// original channel values; the formula is exact.
				// Weights are BT.601 luminance coefficients scaled by 2^24:
				//   5035915 ≈ 0.299 * 2^24,  9886790 ≈ 0.587 * 2^24,  1919047 ≈ 0.114 * 2^24
				y := (5035915*uint32(p[0]) + 9886790*uint32(p[1]) + 1919047*uint32(p[2]) + 32768) >> 16
				g[base+n] = float64(uint8(y >> 8))
			}
		}
		return g
	}

	// Generic fallback for NRGBA, Gray16, YCbCr, etc.
	for m := range h {
		base := m * w
		for n := range w {
			c := color.GrayModel.Convert(img.At(bounds.Min.X+n, bounds.Min.Y+m)).(color.Gray)
			g[base+n] = float64(c.Y)
		}
	}
	return g
}

// tileCoords returns BlockSize-aligned starting coordinates covering [0, size).
// The last coordinate is clamped to size-BlockSize when the final tile would
// otherwise exceed the image boundary, matching the numpy arange+clamp logic:
//
//	blocks = np.arange(0, size, BlockSize)
//	if size - blocks[-1] < BlockSize: blocks[-1] = size - BlockSize
func tileCoords(size int) []int {
	if size <= 0 {
		return nil
	}
	var coords []int
	for i := 0; i < size; i += BlockSize {
		coords = append(coords, i)
	}
	last := len(coords) - 1
	if clamp := size - BlockSize; clamp > 0 && coords[last] != clamp && size-coords[last] < BlockSize {
		coords[last] = clamp
	}
	return coords
}

// tileSignature builds the sigLen-element binary frequency signature for the
// BlockSize×BlockSize tile at (startY, startX) in the flat grayscale array
// (stride = imgWidth). scratch is caller-owned working memory; its contents
// after return are undefined.
//
// The Python reference uses np.fft.fft2 on the full tile but only reads two
// slices of the result:
//
//	dft[:SigFreq, 0]   — column-0 of the 2D DFT, rows 0..SigFreq-1
//	dft[0, 1:SigFreq]  — row-0 of the 2D DFT, columns 1..SigFreq-1
//
// By the separability of the 2D DFT these reduce to 1D DFTs of simpler
// quantities:
//
//	dft[k, 0] = 1D-DFT(rowSums)[k],  rowSums[m] = Σ_n tile[m,n]
//	dft[0, l] = 1D-DFT(colSums)[l],  colSums[n] = Σ_m tile[m,n]
//
// We therefore only need 39 targeted DFT evaluations instead of a full 2D FFT.
// Each DFT is evaluated using a rotating phasor: precompute the unit rotation
// w = exp(−2πi·k/N) once per frequency, then advance by multiplication rather
// than calling cos/sin at every index. This reduces trig calls from O(k·N) to
// O(k), with only complex multiplications in the inner loop.
func tileSignature(gray []float64, imgW, startY, startX int, scratch *tileScratch) []bool {
	imgH := len(gray) / imgW
	bH := min(BlockSize, imgH-startY)
	bW := min(BlockSize, imgW-startX)

	// Accumulate per-row and per-column sums in one pass over the tile.
	rowSums := scratch.rowSums[:bH]
	colSums := scratch.colSums[:bW]
	for i := range rowSums {
		rowSums[i] = 0
	}
	for i := range colSums {
		colSums[i] = 0
	}
	for m := range bH {
		rowBase := (startY+m)*imgW + startX
		row := gray[rowBase : rowBase+bW]
		var rs float64
		for n, v := range row {
			rs += v
			colSums[n] += v
		}
		rowSums[m] = rs
	}

	amps := scratch.amps[:]

	// dft[:SigFreq, 0]: 1D DFT of rowSums at k = 0..SigFreq-1.
	// Use rotating phasor: w = exp(−2πi·k/bH), advance p *= w each step.
	fN := float64(bH)
	for k := range SigFreq {
		wr := math.Cos(-2 * math.Pi * float64(k) / fN)
		wi := math.Sin(-2 * math.Pi * float64(k) / fN)
		pr, pi := 1.0, 0.0 // phasor starts at w^0 = 1
		var re, im float64
		for _, v := range rowSums {
			re += v * pr
			im += v * pi
			pr, pi = pr*wr-pi*wi, pr*wi+pi*wr
		}
		amps[k] = re*re + im*im // squared amplitude; order-preserving for median comparison
	}

	// dft[0, 1:SigFreq]: 1D DFT of colSums at l = 1..SigFreq-1.
	fW := float64(bW)
	for l := 1; l <= SigFreq-1; l++ {
		wr := math.Cos(-2 * math.Pi * float64(l) / fW)
		wi := math.Sin(-2 * math.Pi * float64(l) / fW)
		pr, pi := 1.0, 0.0
		var re, im float64
		for _, v := range colSums {
			re += v * pr
			im += v * pi
			pr, pi = pr*wr-pi*wi, pr*wi+pi*wr
		}
		amps[SigFreq-1+l] = re*re + im*im
	}

	sorted := scratch.sorted[:]
	copy(sorted, amps)
	sort.Float64s(sorted)
	median := sorted[sigLen/2] // sigLen=39 is odd

	sig := scratch.sig[:]
	for i, a := range amps {
		sig[i] = a > median
	}
	return sig
}
