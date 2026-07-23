// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package streamer

import (
	"bytes"
	"context"
	"fmt"
	"image/color"
	"image/png"
	"math"
	"sync"
	"time"

	"github.com/creasty/defaults"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/stats"
)

type MeasureInputLatencyRequest struct {
	Samples int           `default:"100"`
	TestDur time.Duration `default:"1s"`
}

type MeasureInputLatencyResponse struct {
	AverageLatency time.Duration
}

var (
	colors []color.RGBA = []color.RGBA{
		{
			R: 255,
			G: 0,
			B: 0,
		},
		{
			R: 0,
			G: 255,
			B: 0,
		},
		{
			R: 0,
			G: 0,
			B: 255,
		},
	}
)

const (
	SquareScene = `#usda 1.0
(
    customLayerData = {
        dictionary cameraSettings = {
            dictionary Front = {
                double3 position = (0, 0, 50000)
                double radius = 500
            }
            dictionary Perspective = {
                double3 position = (-3, 1.5, 100)
                double3 target = (0, 0, 0)
            }
            dictionary Right = {
                double3 position = (-50000, 0, 0)
                double radius = 500
            }
            dictionary Top = {
                double3 position = (0, 50000, 0)
                double radius = 500
            }
            string boundCamera = "/OmniverseKit_Persp"
        }
        dictionary omni_layer = {
            string authoring_layer = "./cube.usda"
            dictionary locked = {
            }
            dictionary muteness = {
            }
        }
        dictionary renderSettings = {
        }
    }
    defaultPrim = "World"
    endTimeCode = 100
    metersPerUnit = 0.01
    startTimeCode = 0
    timeCodesPerSecond = 60
    upAxis = "Y"
)
def Xform "World"
{
    def Cube "Cube" (
        prepend apiSchemas = ["MaterialBindingAPI"]
    )
    {
        float3[] extent = [(-50, -50, -50), (50, 50, 50)]
        double size = 100
        double3 xformOp:rotateXYZ = (0, 0, 0)
        double3 xformOp:scale = (1, 1, 1)
        double3 xformOp:translate = (0, 0, 0)
        uniform token[] xformOpOrder = ["xformOp:translate", "xformOp:rotateXYZ", "xformOp:scale"]
    }
    def DomeLight "DomeLight" (
        prepend apiSchemas = ["ShapingAPI"]
    )
    {
        float inputs:intensity = 1000
        float inputs:shaping:cone:angle = 180
        float inputs:shaping:cone:softness
        float inputs:shaping:focus
        color3f inputs:shaping:focusTint
        asset inputs:shaping:ies:file
        token inputs:texture:format = "latlong"
        double3 xformOp:rotateXYZ = (270, 0, 0)
        double3 xformOp:scale = (1, 1, 1)
        double3 xformOp:translate = (0, 0, 0)
        uniform token[] xformOpOrder = ["xformOp:translate", "xformOp:rotateXYZ", "xformOp:scale"]
    }
}`
)

type Color struct {
	R uint32
	G uint32
	B uint32
}

func (c *StreamConnection) MeasureInputLatency(ctx context.Context, req MeasureInputLatencyRequest) (resp MeasureInputLatencyResponse, err error) {
	err = defaults.Set(&req)
	if err != nil {
		return resp, fmt.Errorf("could not set defaults: %w", err)
	}
	// link to the web client code src/web-client/web/src/main.tsx
	// Current scene load times are in us

	log.Notice("Loading scene literal into debug kit app")
	cmd := fmt.Sprintf(`(_) => { 
	window.loadUSDAScene(%s%s%s)
}`, "`", SquareScene, "`") // This grave injection is because we want a grave literal in our javascript string but they cannot be escaped in golang.

	_, err = c.page.Evaluate(cmd)
	if err != nil {
		return resp, fmt.Errorf("failed to load USDA literal: %w", err)
	}

	log.Info(fmt.Sprintf("Running %d tests for %s", req.Samples, req.TestDur))
	failed := 0
	samples := []time.Duration{}
	for i := 0; i < req.Samples; i++ {
		ctx, cls := context.WithTimeout(ctx, req.TestDur)
		defer cls()

		latency, err := c.testInput(ctx, i)
		if err != nil {
			failed += 1
			continue
		}
		samples = append(samples, latency)
	}

	if failed > 0 {
		return resp, fmt.Errorf("input tests failed: %d", failed)
	}

	recordSamples(ctx, samples)

	var totalLatency time.Duration = 0.0
	for _, s := range samples {
		totalLatency += s
	}

	return MeasureInputLatencyResponse{
		AverageLatency: totalLatency / time.Duration(req.Samples),
	}, nil
}

type sample struct {
	taken      time.Time
	screenshot []byte
}

func (c *StreamConnection) testInput(ctx context.Context, i int) (time.Duration, error) {
	color := colors[i%len(colors)]
	c.page.Evaluate(
		fmt.Sprintf(`
	 		(_) => {
				window.sendMessageToKitAppWithID("random_color", {r: %d.0, g: %d.0, b: %d.0}, %d)
	 		}
	 		`, color.R, color.G, color.B, c.clientID),
	)

	start := time.Now()

	samples := make(chan sample, 100000)
	ticker := time.NewTicker(16 * time.Millisecond)
	wg := new(sync.WaitGroup)
	for t := 0; true; t++ {
		select {
		case <-ctx.Done():
			log.Debug("Waiting for screenshots to come in...", "index", i)
			goto Eval
		case <-ticker.C:
			wg.Add(1)
			// Take a screenshot every 16ms
			go func() {
				defer wg.Done()
				screenshot, err := c.page.Screenshot()
				if err != nil {
					log.Warn(fmt.Sprintf("could not take screenshot: %s", err), "index", i)
					return
				}
				s := time.Now()
				samples <- sample{
					taken:      s,
					screenshot: screenshot,
				}
			}()
		}
	}
Eval:
	wg.Wait()
	close(samples)
	first := time.Now()
	for s := range samples {
		ok, err := c.testInputOnce(ctx, start, color, s.screenshot)
		if err != nil {
			return 0, err
		}
		if ok {
			if s.taken.Before(first) {
				first = s.taken
			}
		}
	}
	return first.Sub(start), nil
}

func (c *StreamConnection) testInputOnce(ctx context.Context, start time.Time, color color.Color, screenshot []byte) (bool, error) {
	span := stats.StartTrace("evaluate_current_scene",
		stats.WithDescription("Time to evaluate a single scene check"),
		stats.WithTraceUnit("ms"))
	defer stats.StopTrace(span)

	enc, err := png.Decode(bytes.NewBuffer(screenshot))
	if err != nil {
		return false, fmt.Errorf("could not decode screenshot: %w", err)
	}

	bounds := enc.Bounds()
	x := (bounds.Max.X + bounds.Min.X) / 2
	y := (bounds.Max.Y + bounds.Min.Y) / 2

	target := enc.At(x, y)
	if match(color, target) {
		return true, nil
	}
	return false, nil
}

const (
	// Due to how kit works, we won't get a perfect match ever
	// The shape is the perfect color, but light doesn't always show reality in the prim.
	// 35000.0 is experimentally chosen
	// r, g, b are on a very strange scale - the go color package says:
	//
	// RGBA returns the alpha-premultiplied red, green, blue and alpha values
	// for the color. Each value ranges within [0, 0xffff], but is represented
	// by a uint32 so that multiplying by a blend factor up to 0xffff will not
	// overflow.
	//
	// An alpha-premultiplied color component c has been scaled by alpha (a),
	// so has valid values 0 <= c <= a.
	//
	// All this to say - 35000 is a scary constant, but it works well for our use case.
	DiffThreshold float64 = 35000.0
)

func match(target color.Color, sample color.Color) bool {
	r, g, b, _ := sample.RGBA()
	tr, tg, tb, _ := target.RGBA()
	diff := math.Abs(float64(r)-float64(tr)) + math.Abs(float64(g)-float64(tg)) + math.Abs(float64(b)-float64(tb))
	return diff < DiffThreshold
}

func recordSamples(ctx context.Context, samples []time.Duration) {
	h := stats.NewHistogram("stream_input_response_latency", stats.WithUnits("s"), stats.WithDescription("The round trip time between the browser and the WebRTC peer"), stats.WithBuckets([]float64{
		0.01,
		0.02,
		0.04,
		0.08,
		0.16,
		0.32,
		0.64,
		1.0,
		2.0,
		4.0,
	}))
	for _, s := range samples {
		h.Record(ctx, s.Seconds())
	}
}
