// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package streamer

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/stats"
)

type shellPayload struct {
	Response shellResponse `json:"response"`
}

type shellResponse struct {
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	ReturnCode int    `json:"returncode"`
	Message    string `json:"message"`
	Error      string `json:"error"`
}

type commandMacroPayload struct {
	Response commandMacroResponse `json:"response"`
}
type commandMacroResponse struct {
	MacroResult   string                 `json:"macro_result"`
	BenchmarkData string                 `json:"benchmark_data"`
	Metadata      map[string]interface{} `json:"metadata"`
	SampleName    string                 `json:"sample_name"`
	Metrics       map[string]interface{} `json:"metrics"`
	TotalSamples  int                    `json:"total_samples"`
	Error         string                 `json:"error"`
	// Event histogram fields
	EventName   string    `json:"event_name"`
	EventValues []float64 `json:"event_values"`
	EventCount  int       `json:"event_count"`
	DurationMs  float64   `json:"duration_ms"`
}

type ExecuteAndLogCommandRequest struct {
	ShellCmd string
}

type ExecuteAndLogCommandResponse struct {
}

type ExecuteMacroRequest struct {
	MacroName string
	MacroJSON string // JSON content of the macro to execute (takes precedence over MacroName)
	MacroPath string // Path to the macro JSON file (for logging purposes)
	WaitTime  time.Duration
}

type ExecuteMacroResponse struct {
	// MacroResult is the raw result from the macro execution
	MacroResult string

	// ProcessedSamples contains the number of benchmark samples processed
	ProcessedSamples int
}

func (c *StreamConnection) ExecuteMacro(ctx context.Context, req ExecuteMacroRequest) (resp ExecuteMacroResponse, err error) {
	// Determine if we're using JSON content or a macro name
	var cmd string
	if req.MacroJSON != "" {
		// Use JSON content
		if req.MacroPath != "" {
			log.Notice(fmt.Sprintf("Executing macro from JSON file '%s' with client ID: %d", req.MacroPath, c.clientID))
		} else {
			log.Notice(fmt.Sprintf("Executing macro from JSON content with client ID: %d", c.clientID))
		}

		// Escape the JSON for JavaScript
		escapedJSON := strings.ReplaceAll(req.MacroJSON, `\`, `\\`)
		escapedJSON = strings.ReplaceAll(escapedJSON, `"`, `\"`)
		escapedJSON = strings.ReplaceAll(escapedJSON, "\n", `\n`)
		escapedJSON = strings.ReplaceAll(escapedJSON, "\r", `\r`)
		escapedJSON = strings.ReplaceAll(escapedJSON, "\t", `\t`)

		cmd = fmt.Sprintf(`(_) => {
			window.sendMessageToKitAppWithID("start_macro", {macro_json: "%s"}, %d)
		}`, escapedJSON, c.clientID)
	} else if req.MacroName != "" {
		// Use macro name
		log.Notice(fmt.Sprintf("Executing macro in the kit app: '%s' with client ID: %d", req.MacroName, c.clientID))
		// Escape the macro name for safe JavaScript string literal
		escapedMacroName := strings.ReplaceAll(req.MacroName, `\`, `\\`)
		escapedMacroName = strings.ReplaceAll(escapedMacroName, `"`, `\"`)
		escapedMacroName = strings.ReplaceAll(escapedMacroName, "\n", `\n`)
		escapedMacroName = strings.ReplaceAll(escapedMacroName, "\r", `\r`)
		cmd = fmt.Sprintf(`(_) => {
			window.sendMessageToKitAppWithID("start_macro", {macro_name: "%s"}, %d)
		}`, escapedMacroName, c.clientID)
	} else {
		return resp, fmt.Errorf("either macro_name or macro_json must be provided")
	}

	_, err = c.page.Evaluate(cmd)
	if err != nil {
		return resp, fmt.Errorf("failed to execute macro: %w", err)
	}

	// Process multiple command macro responses until completion
	processedSamples := 0
	lastResult := ""

	log.Notice(fmt.Sprintf("[COMMAND_MACRO] Starting to wait for macro responses for: %s", req.MacroName))

	for {
		log.Notice("[COMMAND_MACRO] Waiting for next macro response...")
		err = c.WaitForCommandMacro(ctx, req.WaitTime)
		if err != nil {
			log.Error(fmt.Sprintf("[COMMAND_MACRO] Failed to wait for response: %s", err))
			return resp, fmt.Errorf("failed to get command macro response: %w", err)
		}

		log.Notice("[COMMAND_MACRO] Got response from channel")
		var out commandMacroResponse
		var ok bool
		select {
		case out, ok = <-c.commandMacroResponses:
			if !ok {
				log.Error("[COMMAND_MACRO] Channel closed unexpectedly")
				return resp, fmt.Errorf("command macro response channel closed")
			}
		case <-time.After(req.WaitTime):
			log.Error(fmt.Sprintf("[COMMAND_MACRO] Timeout waiting for channel read after %s", req.WaitTime))
			return resp, fmt.Errorf("timeout waiting to read from command macro response channel after %s", req.WaitTime)
		}
		if out.Error != "" {
			log.Warn(fmt.Sprintf("[COMMAND_MACRO] ERROR: %s", out.Error), "macro", req.MacroName)
		}
		if out.MacroResult == "" {
			log.Error("[COMMAND_MACRO] Macro result is empty")
			return resp, fmt.Errorf("macro result is empty")
		}

		log.Notice(fmt.Sprintf("[COMMAND_MACRO] Macro response received: %s", out.MacroResult))
		if out.SampleName != "" {
			log.Notice(fmt.Sprintf("[COMMAND_MACRO] Sample name: %s", out.SampleName))
		}
		if out.Metrics != nil {
			log.Notice(fmt.Sprintf("[COMMAND_MACRO] Metrics data available: %d keys", len(out.Metrics)))
		}
		lastResult = out.MacroResult

		// Process different types of macro results
		switch out.MacroResult {
		case "METADATA":
			if out.Metadata != nil {
				err := c.processMetadata(ctx, out.Metadata)
				if err != nil {
					log.Warn(fmt.Sprintf("Failed to process metadata: %s", err))
				} else {
					log.Notice("Successfully processed metadata")
				}
			}
		case "SAMPLE_DATA":
			if out.SampleName != "" && out.Metrics != nil {
				err := c.processSampleData(ctx, out.SampleName, out.Metrics)
				if err != nil {
					log.Warn(fmt.Sprintf("Failed to process sample data for %s: %s", out.SampleName, err))
				} else {
					log.Notice(fmt.Sprintf("Successfully processed sample: %s", out.SampleName))
					processedSamples++
				}
			}
		case "EVENT_HISTOGRAM_DATA":
			if out.SampleName != "" && out.EventName != "" && len(out.EventValues) > 0 {
				err := c.processEventHistogramData(ctx, out.SampleName, out.EventName, out.EventValues, out.DurationMs)
				if err != nil {
					log.Warn(fmt.Sprintf("Failed to process %s histogram data for %s: %s", out.EventName, out.SampleName, err))
				} else {
					log.Notice(fmt.Sprintf("Successfully processed %s histogram for %s: %d points", out.EventName, out.SampleName, len(out.EventValues)))
					processedSamples++
				}
			}
		case "SAMPLES_COMPLETE":
			log.Notice(fmt.Sprintf("All benchmark samples completed. Total samples: %d", out.TotalSamples))
			resp.MacroResult = lastResult
			resp.ProcessedSamples = processedSamples
			return resp, nil
		case "JSON_DATA":
			// Legacy support for old format
			if out.BenchmarkData != "" {
				err := c.processBenchmarkData(ctx, out.BenchmarkData)
				if err != nil {
					log.Warn(fmt.Sprintf("Failed to process benchmark data: %s", err))
				} else {
					log.Notice("Successfully processed legacy benchmark data into metrics")
				}
			}
			resp.MacroResult = lastResult
			resp.ProcessedSamples = processedSamples
			return resp, nil
		case "NO_DATA", "NO_SAMPLES":
			log.Warn(fmt.Sprintf("No benchmark data available: %s", out.MacroResult))
			resp.MacroResult = lastResult
			resp.ProcessedSamples = processedSamples
			return resp, nil
		case "ERROR":
			log.Error(fmt.Sprintf("[COMMAND_MACRO] Error occurred: %s", out.Error))
			resp.MacroResult = lastResult
			resp.ProcessedSamples = processedSamples
			return resp, fmt.Errorf("command macro failed with error: %s", out.Error)
		default:
			log.Warn(fmt.Sprintf("Unknown macro result type: %s", out.MacroResult))
			// Continue processing in case there are more messages
		}
	}
}

func (c *StreamConnection) ExecuteAndLogCommand(ctx context.Context, req ExecuteAndLogCommandRequest) (resp ExecuteAndLogCommandResponse, err error) {
	if req.ShellCmd == "" {
		return resp, fmt.Errorf("shell cmd input required")
	}

	// link to the web client code src/web-client/web/src/main.tsx
	log.Notice(fmt.Sprintf("Executing command in the kit app: '%s'", req.ShellCmd))
	cmd := fmt.Sprintf(`(_) => {
		window.sendMessageToKitAppWithID("shell_execute", {shell_cmd: "%s"}, %d)
}`, req.ShellCmd, c.clientID)

	_, err = c.page.Evaluate(cmd)
	if err != nil {
		return resp, fmt.Errorf("failed to execute remote shell command: %w", err)
	}
	err = c.waitForShellResponse(ctx, time.Minute)
	if err != nil {
		return resp, fmt.Errorf("failed to execute get shell command response: %w", err)
	}

	out := <-c.shellResponses
	if out.Stdout != "" {
		log.Notice(fmt.Sprintf("STDOUT: %s", out.Stdout), "cmd", req.ShellCmd)
	}
	if out.Stderr != "" {
		log.Notice(fmt.Sprintf("STDERR: %s", out.Stderr), "cmd", req.ShellCmd)
	}
	if out.Message != "" {
		log.Notice(fmt.Sprintf("MESSAGE: %s", out.Message), "cmd", req.ShellCmd)
	}
	if out.ReturnCode != 0 {
		log.Warn(fmt.Sprintf("RETURN CODE: %d", out.ReturnCode), "cmd", req.ShellCmd)
	}
	if out.Error != "" {
		log.Warn(fmt.Sprintf("ERROR: %s", out.Error), "cmd", req.ShellCmd)
	}

	return resp, nil
}

func parseShellResponse(b string) shellResponse {
	o := CustomEvent[shellPayload]{}
	// Allow errors
	err := json.Unmarshal([]byte(b), &o)
	if err != nil {
		log.Error(fmt.Sprintf("Failed to parse JSON response from shell command in kit app: %s - %s", b, err))
	}
	return o.Payload.Response
}

func parseCommandMacroResponse(b string) commandMacroResponse {
	log.Info(fmt.Sprintf("[COMMAND_MACRO] Parsing command macro response: %s", b))

	// First try parsing as direct commandMacroPayload (new format)
	payload := commandMacroPayload{}
	err := json.Unmarshal([]byte(b), &payload)
	if err == nil && payload.Response.MacroResult != "" {
		log.Info(fmt.Sprintf("[COMMAND_MACRO] Successfully parsed direct payload format. MacroResult: %s", payload.Response.MacroResult))
		return payload.Response
	}

	// Fallback to CustomEvent format (legacy)
	customEvent := CustomEvent[commandMacroPayload]{}
	err = json.Unmarshal([]byte(b), &customEvent)
	if err != nil {
		log.Error(fmt.Sprintf("[COMMAND_MACRO] Failed to parse JSON response from command macro in kit app: %s - %s", b, err))
		return commandMacroResponse{}
	} else {
		log.Info(fmt.Sprintf("[COMMAND_MACRO] Successfully parsed CustomEvent format. MacroResult: %s", customEvent.Payload.Response.MacroResult))
		return customEvent.Payload.Response
	}
}

// processMetadata processes metadata from command macro response and stores it in stats
func (c *StreamConnection) processMetadata(ctx context.Context, metadata map[string]interface{}) error {
	log.Notice("Processing metadata from command macro")

	// Process execution_env metadata
	if executionEnv, ok := metadata["execution_env"].(map[string]interface{}); ok {
		c.processExecutionEnv(ctx, executionEnv)
	}

	// Process stage_info metadata (if needed)
	if stageInfo, ok := metadata["stage_info"].(map[string]interface{}); ok {
		c.processStageInfo(ctx, stageInfo)
	}

	log.Notice("Metadata processing complete")
	return nil
}

// processExecutionEnv processes execution environment metadata
func (c *StreamConnection) processExecutionEnv(ctx context.Context, executionEnv map[string]interface{}) {
	// Store important execution environment fields as gauges
	fields := []string{
		"cpu_core_count",
		"host_memory_size",
		"thread_count",
		"viewport_res_x",
		"viewport_res_y",
		"sub_frame",
	}

	for _, field := range fields {
		if value, ok := executionEnv[field]; ok {
			if numVal, ok := c.extractNumericValue(value); ok {
				metricName := fmt.Sprintf("metadata_execution_env_%s", field)
				gauge := stats.NewGauge(metricName,
					stats.WithDescription(fmt.Sprintf("Execution environment: %s", field)))
				gauge.Record(ctx, numVal, stats.Attribute{Key: "task", Value: "performance-test"})
			}
		}
	}

	// Store string fields as global attributes
	stringFields := map[string]string{
		"app_name":           "metadata.app_name",
		"app_version":        "metadata.app_version",
		"cpu_model":          "metadata.cpu_model",
		"gpu_driver_version": "metadata.gpu_driver_version",
		"gpu_model":          "metadata.gpu_model",
		"hostname":           "metadata.hostname",
		"kit_version":        "metadata.kit_version",
		"stage_path":         "metadata.stage_path",
	}

	for field, attrKey := range stringFields {
		if value, ok := executionEnv[field]; ok {
			if strVal, ok := value.(string); ok {
				stats.SetGlobalAttribute(attrKey, strVal)
				log.Notice(fmt.Sprintf("Set global attribute %s = %s", attrKey, strVal))
			}
		}
	}

	// Process platform_info if present
	if platformInfo, ok := executionEnv["platform_info"].(map[string]interface{}); ok {
		platformFields := map[string]string{
			"platform":         "metadata.platform",
			"platform_system":  "metadata.platform_system",
			"platform_release": "metadata.platform_release",
			"config":           "metadata.config",
		}

		for field, attrKey := range platformFields {
			if value, ok := platformInfo[field]; ok {
				if strVal, ok := value.(string); ok {
					stats.SetGlobalAttribute(attrKey, strVal)
				}
			}
		}
	}
}

// processStageInfo processes stage information metadata
func (c *StreamConnection) processStageInfo(ctx context.Context, stageInfo map[string]interface{}) {
	// Process RTX stats if present
	if rtxStat, ok := stageInfo["rtx_stat"].(map[string]interface{}); ok {
		for key, value := range rtxStat {
			if numVal, ok := c.extractNumericValue(value); ok {
				// Clean the key for metric name
				cleanKey := strings.ReplaceAll(strings.ToLower(key), " ", "_")
				cleanKey = strings.ReplaceAll(cleanKey, "#_", "")
				cleanKey = strings.ReplaceAll(cleanKey, "-", "_")
				cleanKey = strings.ReplaceAll(cleanKey, ":", "_")

				metricName := fmt.Sprintf("metadata_rtx_stat_%s", cleanKey)
				gauge := stats.NewGauge(metricName,
					stats.WithDescription(fmt.Sprintf("RTX stat: %s", key)))
				gauge.Record(ctx, numVal, stats.Attribute{Key: "task", Value: "performance-test"})
			}
		}
	}

	// Process USD stats if present
	if usdStat, ok := stageInfo["usd_stat"].(map[string]interface{}); ok {
		// Process top-level USD stats
		topLevelFields := []string{"assetCount", "instancedModelCount", "modelCount", "prototypeCount", "totalInstanceCount", "totalPrimCount", "usedLayerCount"}
		for _, field := range topLevelFields {
			if value, ok := usdStat[field]; ok {
				if numVal, ok := c.extractNumericValue(value); ok {
					cleanKey := strings.ReplaceAll(strings.ToLower(field), " ", "_")
					metricName := fmt.Sprintf("metadata_usd_stat_%s", cleanKey)
					gauge := stats.NewGauge(metricName,
						stats.WithDescription(fmt.Sprintf("USD stat: %s", field)))
					gauge.Record(ctx, numVal, stats.Attribute{Key: "task", Value: "performance-test"})
				}
			}
		}

		// Process primary prim counts
		if primary, ok := usdStat["primary"].(map[string]interface{}); ok {
			if primCounts, ok := primary["primCounts"].(map[string]interface{}); ok {
				for key, value := range primCounts {
					if numVal, ok := c.extractNumericValue(value); ok {
						cleanKey := strings.ReplaceAll(strings.ToLower(key), " ", "_")
						metricName := fmt.Sprintf("metadata_usd_stat_primary_%s", cleanKey)
						gauge := stats.NewGauge(metricName,
							stats.WithDescription(fmt.Sprintf("USD primary prim counts: %s", key)))
						gauge.Record(ctx, numVal, stats.Attribute{Key: "task", Value: "performance-test"})
					}
				}
			}
		}
	}
}

// processSampleData processes individual sample data and converts it to OpenTelemetry metrics
func (c *StreamConnection) processSampleData(ctx context.Context, sampleName string, metrics map[string]interface{}) error {
	log.Notice(fmt.Sprintf("Processing sample data: %s", sampleName))

	// Clean sample name for use as metric prefix
	cleanedName := strings.ReplaceAll(strings.ToLower(sampleName), " ", "_")
	cleanedName = strings.ReplaceAll(cleanedName, "-", "_")

	// Process duration metric if available
	if duration, ok := metrics["duration"]; ok {
		if durationMap, ok := duration.(map[string]interface{}); ok {
			value, hasValue := durationMap["value"]
			unit, _ := durationMap["unit"].(string)

			if hasValue {
				if numVal, ok := c.extractNumericValue(value); ok {
					metricName := fmt.Sprintf("performance-test_%s_duration", cleanedName)
					gauge := stats.NewGauge(metricName,
						stats.WithDescription(fmt.Sprintf("Duration for %s", sampleName)),
						stats.WithUnits(unit))
					gauge.Record(ctx, numVal, stats.Attribute{Key: "task", Value: "performance-test"})
					log.Notice(fmt.Sprintf("Recorded duration metric: %s = %f %s", metricName, numVal, unit))
				}
			}
		}
	}

	return nil
}

// processEventHistogramData processes event histogram data and creates histogram metrics
func (c *StreamConnection) processEventHistogramData(ctx context.Context, sampleName string, eventName string, eventValues []float64, durationMs float64) error {
	log.Notice(fmt.Sprintf("Processing %s histogram data for sample: %s with %d points", eventName, sampleName, len(eventValues)))

	// Clean sample and event names for use as metric prefix
	cleanedSampleName := strings.ReplaceAll(strings.ToLower(sampleName), " ", "_")
	cleanedSampleName = strings.ReplaceAll(cleanedSampleName, "-", "_")
	cleanedEventName := strings.ReplaceAll(strings.ToLower(eventName), " ", "_")
	cleanedEventName = strings.ReplaceAll(cleanedEventName, "-", "_")

	// Determine appropriate unit based on event name
	var unit string
	log.Notice(fmt.Sprintf("[COMMAND_MACRO] eventName: %s", eventName))
	switch eventName {
	case "FPS":
		unit = "fps"
	case "Main Thread", "Render Thread", "GPU Frame":
		unit = "ms"
	case "Process CPU Utilization", "GPU Utilization":
		unit = "%"
	case "Process Physical Memory", "GPU Memory":
		unit = "MB"
	case "CPU Clock Average":
		unit = "MHz"
	default:
		unit = "test"
	}

	log.Notice(fmt.Sprintf("[COMMAND_MACRO] Setting unit for eventName '%s': %s", eventName, unit))

	// Create histogram metric for event values
	metricName := fmt.Sprintf("performance-test_%s_%s_histogram", cleanedSampleName, cleanedEventName)
	histogram := stats.NewHistogram(metricName,
		stats.WithDescription(fmt.Sprintf("%s histogram for %s", eventName, sampleName)),
		stats.WithUnits(unit))

	// Record all event values to the histogram
	for _, eventValue := range eventValues {
		histogram.Record(ctx, eventValue, stats.Attribute{Key: "task", Value: "performance-test"})
	}

	log.Notice(fmt.Sprintf("Recorded %d %s values to histogram %s", len(eventValues), eventName, metricName))

	// Create a gauge for the duration
	durationMetricName := fmt.Sprintf("performance-test_%s_%s_duration", cleanedSampleName, cleanedEventName)
	durationGauge := stats.NewGauge(durationMetricName,
		stats.WithDescription(fmt.Sprintf("Duration of %s sampling for %s", eventName, sampleName)),
		stats.WithUnits("ms"))
	durationGauge.Record(ctx, durationMs, stats.Attribute{Key: "task", Value: "performance-test"})

	log.Notice(fmt.Sprintf("Created additional %s duration metric: %.2fms", eventName, durationMs))

	return nil
}

// processBenchmarkData parses JSON benchmark data and converts it to OpenTelemetry metrics (legacy support)
func (c *StreamConnection) processBenchmarkData(ctx context.Context, jsonData string) error {
	// Parse the benchmark JSON data
	var benchmarkData map[string]interface{}
	if err := json.Unmarshal([]byte(jsonData), &benchmarkData); err != nil {
		return fmt.Errorf("failed to parse benchmark JSON: %w", err)
	}

	// Process benchmark metrics recursively
	return c.processBenchmarkMetrics(ctx, benchmarkData, "performance-test")
}

// processBenchmarkMetrics recursively processes benchmark data and creates metrics
func (c *StreamConnection) processBenchmarkMetrics(ctx context.Context, data interface{}, prefix string) error {
	switch v := data.(type) {
	case map[string]interface{}:
		for key, value := range v {
			metricName := fmt.Sprintf("%s_%s", prefix, key)
			if err := c.processBenchmarkMetrics(ctx, value, metricName); err != nil {
				return err
			}
		}
	case []interface{}:
		// Handle array of values - record each value in a histogram
		if len(v) > 0 {
			histogram := stats.NewHistogram(prefix,
				stats.WithDescription(fmt.Sprintf("Benchmark metric: %s", prefix)))
			for _, item := range v {
				if val, ok := c.extractNumericValue(item); ok {
					histogram.Record(ctx, val, stats.Attribute{Key: "task", Value: "performance-test"})
				}
			}
		}
	default:
		// Handle single numeric values
		if val, ok := c.extractNumericValue(v); ok {
			gauge := stats.NewGauge(prefix,
				stats.WithDescription(fmt.Sprintf("Benchmark metric: %s", prefix)))
			gauge.Record(ctx, val, stats.Attribute{Key: "task", Value: "performance-test"})
		}
	}
	return nil
}

// extractNumericValue extracts numeric value from interface{}
func (c *StreamConnection) extractNumericValue(v interface{}) (float64, bool) {
	switch val := v.(type) {
	case float64:
		return val, true
	case int:
		return float64(val), true
	case int64:
		return float64(val), true
	case string:
		// Try to parse string as number - some benchmark data might be stringified
		if num, err := json.Number(val).Float64(); err == nil {
			return num, true
		}
	}
	return 0, false
}
