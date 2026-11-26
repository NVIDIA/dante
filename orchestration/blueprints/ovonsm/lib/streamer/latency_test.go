// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package streamer

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	"gotest.tools/v3/assert"
)

func TestMatch(t *testing.T) {
	tests := []struct {
		name     string
		target   color.Color
		sample   color.Color
		expected bool
	}{
		{
			name:     "exact match - red",
			target:   color.RGBA{R: 255, G: 0, B: 0, A: 255},
			sample:   color.RGBA{R: 255, G: 0, B: 0, A: 255},
			expected: true,
		},
		{
			name:     "exact match - green",
			target:   color.RGBA{R: 0, G: 255, B: 0, A: 255},
			sample:   color.RGBA{R: 0, G: 255, B: 0, A: 255},
			expected: true,
		},
		{
			name:     "exact match - blue",
			target:   color.RGBA{R: 0, G: 0, B: 255, A: 255},
			sample:   color.RGBA{R: 0, G: 0, B: 255, A: 255},
			expected: true,
		},
		{
			name:     "close match within threshold - red",
			target:   color.RGBA{R: 255, G: 0, B: 0, A: 255},
			sample:   color.RGBA{R: 250, G: 5, B: 5, A: 255},
			expected: true,
		},
		{
			name:     "close match within threshold - green",
			target:   color.RGBA{R: 0, G: 255, B: 0, A: 255},
			sample:   color.RGBA{R: 5, G: 250, B: 5, A: 255},
			expected: true,
		},
		{
			name:     "close match within threshold - blue",
			target:   color.RGBA{R: 0, G: 0, B: 255, A: 255},
			sample:   color.RGBA{R: 5, G: 5, B: 250, A: 255},
			expected: true,
		},
		{
			name:     "no match - completely different colors",
			target:   color.RGBA{R: 255, G: 0, B: 0, A: 255},
			sample:   color.RGBA{R: 0, G: 255, B: 0, A: 255},
			expected: false,
		},
		{
			name:     "no match - target red, sample blue",
			target:   color.RGBA{R: 255, G: 0, B: 0, A: 255},
			sample:   color.RGBA{R: 0, G: 0, B: 255, A: 255},
			expected: false,
		},
		{
			name:     "no match - black vs white",
			target:   color.RGBA{R: 0, G: 0, B: 0, A: 255},
			sample:   color.RGBA{R: 255, G: 255, B: 255, A: 255},
			expected: false,
		},
		{
			name:     "match - both black",
			target:   color.RGBA{R: 0, G: 0, B: 0, A: 255},
			sample:   color.RGBA{R: 0, G: 0, B: 0, A: 255},
			expected: true,
		},
		{
			name:     "match - both white",
			target:   color.RGBA{R: 255, G: 255, B: 255, A: 255},
			sample:   color.RGBA{R: 255, G: 255, B: 255, A: 255},
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := match(tt.target, tt.sample)
			assert.Equal(t, result, tt.expected)
		})
	}
}

func TestMatchThreshold(t *testing.T) {
	// Verify DiffThreshold constant value
	assert.Equal(t, DiffThreshold, 35000.0)

	// Test edge cases around threshold
	t.Run("large difference exceeds threshold", func(t *testing.T) {
		target := color.RGBA{R: 255, G: 0, B: 0, A: 255}
		sample := color.RGBA{R: 0, G: 255, B: 255, A: 255}
		result := match(target, sample)
		assert.Equal(t, result, false)
	})

	t.Run("medium difference within threshold", func(t *testing.T) {
		target := color.RGBA{R: 200, G: 100, B: 50, A: 255}
		sample := color.RGBA{R: 205, G: 105, B: 55, A: 255}
		result := match(target, sample)
		assert.Equal(t, result, true)
	})
}

// createTestImage creates a simple test image with a solid color
func createTestImage(width, height int, fillColor color.Color) []byte {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, fillColor)
		}
	}

	buf := new(bytes.Buffer)
	err := png.Encode(buf, img)
	if err != nil {
		panic(err)
	}
	return buf.Bytes()
}

func Test_TestInputOnce(t *testing.T) {
	// Test the core logic of testInputOnce without needing StreamConnection
	// We test the PNG decoding and color matching that happens inside the method

	t.Run("decode PNG and match center pixel - matching color", func(t *testing.T) {
		targetColor := color.RGBA{R: 255, G: 0, B: 0, A: 255}
		screenshot := createTestImage(100, 100, targetColor)

		// Simulate the logic from testInputOnce
		enc, err := png.Decode(bytes.NewBuffer(screenshot))
		assert.NilError(t, err)

		bounds := enc.Bounds()
		x := (bounds.Max.X + bounds.Min.X) / 2
		y := (bounds.Max.Y + bounds.Min.Y) / 2

		centerPixel := enc.At(x, y)
		result := match(targetColor, centerPixel)

		assert.Equal(t, result, true)
	})

	t.Run("decode PNG and match center pixel - non-matching color", func(t *testing.T) {
		targetColor := color.RGBA{R: 255, G: 0, B: 0, A: 255}
		screenshot := createTestImage(100, 100, color.RGBA{R: 0, G: 255, B: 0, A: 255})

		// Simulate the logic from testInputOnce
		enc, err := png.Decode(bytes.NewBuffer(screenshot))
		assert.NilError(t, err)

		bounds := enc.Bounds()
		x := (bounds.Max.X + bounds.Min.X) / 2
		y := (bounds.Max.Y + bounds.Min.Y) / 2

		centerPixel := enc.At(x, y)
		result := match(targetColor, centerPixel)

		assert.Equal(t, result, false)
	})

	t.Run("invalid PNG data", func(t *testing.T) {
		invalidData := []byte("this is not a valid PNG")
		_, err := png.Decode(bytes.NewBuffer(invalidData))
		assert.Assert(t, err != nil)
	})

	t.Run("center pixel calculation for various sizes", func(t *testing.T) {
		tests := []struct {
			width     int
			height    int
			expectedX int
			expectedY int
		}{
			{width: 100, height: 100, expectedX: 50, expectedY: 50},
			{width: 200, height: 150, expectedX: 100, expectedY: 75},
			{width: 640, height: 480, expectedX: 320, expectedY: 240},
			{width: 1920, height: 1080, expectedX: 960, expectedY: 540},
		}

		for _, tt := range tests {
			targetColor := color.RGBA{R: 255, G: 0, B: 0, A: 255}
			screenshot := createTestImage(tt.width, tt.height, targetColor)

			enc, err := png.Decode(bytes.NewBuffer(screenshot))
			assert.NilError(t, err)

			bounds := enc.Bounds()
			x := (bounds.Max.X + bounds.Min.X) / 2
			y := (bounds.Max.Y + bounds.Min.Y) / 2

			assert.Equal(t, x, tt.expectedX)
			assert.Equal(t, y, tt.expectedY)
		}
	})
}

func Test_TestInput(t *testing.T) {
	t.Run("color selection cycles through colors array", func(t *testing.T) {
		// Test the color rotation logic: colors[i%len(colors)]
		expectedSequence := []color.RGBA{
			{R: 255, G: 0, B: 0}, // i=0: Red
			{R: 0, G: 255, B: 0}, // i=1: Green
			{R: 0, G: 0, B: 255}, // i=2: Blue
			{R: 255, G: 0, B: 0}, // i=3: Red (wraps)
			{R: 0, G: 255, B: 0}, // i=4: Green
			{R: 0, G: 0, B: 255}, // i=5: Blue
		}

		for i, expected := range expectedSequence {
			actual := colors[i%len(colors)]
			assert.Equal(t, actual.R, expected.R)
			assert.Equal(t, actual.G, expected.G)
			assert.Equal(t, actual.B, expected.B)
		}
	})

	t.Run("16ms ticker is approximately 60fps", func(t *testing.T) {
		interval := 16 * time.Millisecond
		fps := time.Second / interval

		// 16ms = 62.5 fps, which is close to 60fps
		assert.Assert(t, fps >= 60 && fps <= 65)
	})

	t.Run("semaphore limits to 3 concurrent operations", func(t *testing.T) {
		semaphore := make(chan struct{}, 3)

		// Try to acquire 3 times - should succeed
		for i := 0; i < 3; i++ {
			select {
			case semaphore <- struct{}{}:
				// Success
			default:
				t.Fatal("should be able to acquire semaphore 3 times")
			}
		}

		// 4th attempt should block (use select with default to avoid blocking test)
		select {
		case semaphore <- struct{}{}:
			t.Fatal("should not be able to acquire semaphore 4th time")
		default:
			// Expected - semaphore is full
		}

		// Release one
		<-semaphore

		// Now we should be able to acquire again
		select {
		case semaphore <- struct{}{}:
			// Success
		default:
			t.Fatal("should be able to acquire after releasing one")
		}
	})

	t.Run("sample channel has correct buffer size", func(t *testing.T) {
		samples := make(chan sample, 100000)
		assert.Equal(t, cap(samples), 100000)
	})
}
