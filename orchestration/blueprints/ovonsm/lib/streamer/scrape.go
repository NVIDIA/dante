// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package streamer

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"math"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/creasty/defaults"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/stats"
)

var (
	webrtcStatsHistograms     = make(map[string]stats.Histogram)
	webrtcStatsHistogramMutex sync.RWMutex
	metricNameSanitizer       = regexp.MustCompile(`[^a-z0-9_]+`)
)

func getOrCreateWebRTCStatHistogram(reportType, fieldName string) stats.Histogram {
	sanitizedType := sanitizeMetricName(reportType)
	sanitizedField := sanitizeMetricName(fieldName)
	metricName := fmt.Sprintf("stream_webrtc_%s_%s", sanitizedType, sanitizedField)

	webrtcStatsHistogramMutex.RLock()
	h, ok := webrtcStatsHistograms[metricName]
	webrtcStatsHistogramMutex.RUnlock()
	if ok {
		return h
	}

	webrtcStatsHistogramMutex.Lock()
	defer webrtcStatsHistogramMutex.Unlock()

	if h, ok := webrtcStatsHistograms[metricName]; ok {
		return h
	}

	h = stats.NewHistogram(
		metricName,
		stats.WithDescription(fmt.Sprintf("WebRTC stat %s.%s", reportType, fieldName)),
	)
	webrtcStatsHistograms[metricName] = h
	return h
}

func sanitizeMetricName(name string) string {
	s := strings.ToLower(name)
	s = strings.ReplaceAll(s, "-", "_")
	s = strings.ReplaceAll(s, ".", "_")
	s = metricNameSanitizer.ReplaceAllString(s, "_")
	s = strings.Trim(s, "_")
	if s == "" {
		return "unknown"
	}
	return s
}

func toFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint64:
		return float64(n), true
	default:
		return 0, false
	}
}

type ScrapeViewRequest struct {
	BakeDelay time.Duration `default:"100ms"`

	SkipDomSelect bool
	DomElement    string `default:"#remote-video"`

	// The USD Scene to load
	SceneURL string
	// If true, waits for the kit app to push scene stats down to the web-viewer.
	CollectSceneStats bool
	StatsWaitDur      time.Duration `default:"1200s"`

	RTCStatsDur      time.Duration `default:"30s"`
	RTCStatsTickRate time.Duration `default:"1s"`
}

func (c *StreamConnection) ScrapeWebView(ctx context.Context, req ScrapeViewRequest) (resp image.Image, err error) {
	err = defaults.Set(&req)
	if err != nil {
		return nil, fmt.Errorf("could not set defaults: %w", err)
	}

	if req.SceneURL != "" {
		err := c.loadScene(req.SceneURL, req.CollectSceneStats, req.StatsWaitDur)
		if err != nil {
			return nil, err
		}
	}

	time.Sleep(req.BakeDelay)

	err = c.collectRTCStats(ctx, req.RTCStatsDur, req.RTCStatsTickRate)
	if err != nil {
		return nil, fmt.Errorf("could not report on RTC stats: %w", err)
	}

	// Take a screenshot
	var screenshot []byte
	if !req.SkipDomSelect {
		screenshot, err = c.page.Locator(req.DomElement).Screenshot()
	} else {
		screenshot, err = c.page.Screenshot()
	}
	if err != nil {
		return nil, fmt.Errorf("could not take screenshot: %w", err)
	}

	enc, err := png.Decode(bytes.NewBuffer(screenshot))
	if err != nil {
		return nil, fmt.Errorf("could not decode screenshot: %w", err)
	}
	return enc, nil
}

func (c *StreamConnection) loadScene(sceneURL string, collectSceneStats bool, statsWaitDur time.Duration) error {
	// link to the web client code src/web-client/web/src/main.tsx
	// Current scene load times are in us
	sceneReady := stats.StartTrace("stream_scene_ready",
		stats.WithDescription("Time until the scene became ready after client request"),
		stats.WithTraceUnit("ms"))
	defer stats.StopTrace(sceneReady, stats.Attribute{Key: "waited_for_stats", Value: collectSceneStats})

	log.Notice("Loading scene into debug kit app", "scene url", sceneURL)
	c.page.Evaluate(
		fmt.Sprintf(`
	 		(_) => {
	 			window.sendMessageToKitAppWithID("open_usd_stage", {usd_url: "%s"}, %d)
	 		}
	 		`, sceneURL, c.clientID),
	)

	if collectSceneStats {
		log.Notice("waiting for scene load stats to be reported...", "timeout", statsWaitDur)
		err := c.waitForStats(sceneReady, statsWaitDur)
		if err != nil {
			return fmt.Errorf("activity report never arrived")
		}
	}
	return nil
}

func (c *StreamConnection) collectRTCStats(ctx context.Context, statsDur, tickRate time.Duration) error {
	log.Notice("Collecting browser RTC stats", "dur", statsDur, "tickRate", tickRate)
	ctx, cls := context.WithTimeout(ctx, statsDur)
	defer cls()
	t := time.NewTicker(tickRate)

	h := stats.NewHistogram("stream_round_trip_time", stats.WithUnits("s"), stats.WithDescription("The round trip time between the browser and the WebRTC peer"), stats.WithBuckets([]float64{
		0.01,
		0.02,
		0.04,
		0.08,
		0.16,
		0.32,
		0.64,
		1.0,
	}))
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}

		out, err := c.page.Evaluate(`
			async (_) => {
				const statsArray = [];
				const report = await window.AppStreamer._stream._ragnarokApp._streamClient.rc.pc.getStats();
				report.forEach(stat => { statsArray.push(stat); });
				return statsArray;
			}
		`)
		if err != nil {
			return fmt.Errorf("RTC stats failed: %w", err)
		}
		rtcStats, err := loadRTTStats(ctx, out)
		if err != nil {
			return fmt.Errorf("could not extract RRT stats: %w", err)
		}
		rawRtt, ok := rtcStats["currentRoundTripTime"]
		if !ok {
			log.Error("round trip time missing from rtc stats")
			continue
		}
		rtt, ok := rawRtt.(float64)
		if !ok {
			log.Error("round trip time wrong type", "val", rawRtt)
			continue
		}
		h.Record(ctx, rtt)

		report, ok := out.([]any)
		if !ok {
			return fmt.Errorf("RTC stats result has unexpected type: %T", out)
		}
		for _, statEntry := range report {
			entry, ok := statEntry.(map[string]any)
			if !ok {
				continue
			}

			reportType, ok := entry["type"].(string)
			if !ok || reportType == "" {
				reportType = "unknown"
			}

			for fieldName, rawValue := range entry {
				floatValue, ok := toFloat64(rawValue)
				if !ok || math.IsNaN(floatValue) || math.IsInf(floatValue, 0) {
					continue
				}
				getOrCreateWebRTCStatHistogram(reportType, fieldName).Record(ctx, floatValue)
			}
		}
	}
}
