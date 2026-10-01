// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package archive_nemoclaw_run

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"html"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Analysis is an archive-time snapshot, never a prediction of final workflow status.
// Evidence is retained per archive occurrence because remote provider files are reused.
type analysisSnapshot struct {
	ID          string           `json:"id"`
	RunID       string           `json:"run_id"`
	CreatedAt   string           `json:"created_at"`
	Manifest    map[string]any   `json:"manifest"`
	Timeline    []timelineEvent  `json:"timeline"`
	BundleCheck map[string]any   `json:"bundle_check"`
	Evidence    map[string]any   `json:"evidence"`
	Cells       []map[string]any `json:"cells"`
	Findings    []string         `json:"findings"`
}

// RegenerateAnalysis recomputes derived findings from retained raw evidence.
// No host access or model inference is involved; raw measurements remain unchanged.
func RegenerateAnalysis(bundleDir string) error {
	manifest, err := readLocalJSONMap(filepath.Join(bundleDir, "manifest.json"))
	if err != nil {
		return err
	}
	paths, err := filepath.Glob(filepath.Join(bundleDir, "analysis", "passes", "*.json"))
	if err != nil {
		return err
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var pass analysisSnapshot
		if err := json.Unmarshal(data, &pass); err != nil {
			return err
		}
		if pass.RunID != stringMapValue(manifest, "run_id") {
			continue
		}
		for i, cell := range pass.Cells {
			raw := mapValue(cell, "raw_export")
			source := stringMapValue(cell, "raw_source")
			if len(raw) == 0 || source == "" {
				continue
			}
			updated := analyzeRawCell(map[string]any{"matrix": cell["matrix"]}, mapValue(cell, "run"), raw, source, nil)
			if stringMapValue(pass.BundleCheck, "status") != "ok" {
				if updated["validity"] == "valid" {
					updated["validity"] = "limited"
				}
				updated["findings"] = append(updated["findings"].([]string), "Archive check did not pass; completeness and safety require review.")
			}
			pass.Cells[i] = updated
		}
		if err := writeJSON(path, pass); err != nil {
			return err
		}
	}
	return writeDeterministicAnalysis(bundleDir)
}

func writeDeterministicAnalysis(bundleDir string) error {
	manifest, err := readLocalJSONMap(filepath.Join(bundleDir, "manifest.json"))
	if err != nil {
		return err
	}
	snapshot := analysisSnapshot{RunID: stringMapValue(manifest, "run_id"), CreatedAt: stringMapValue(manifest, "created_at"), Manifest: manifest, Evidence: map[string]any{}, Cells: []map[string]any{}, Findings: []string{}}
	read := func(relative string, value any) bool {
		data, err := os.ReadFile(filepath.Join(bundleDir, relative))
		if err == nil {
			err = json.Unmarshal(data, value)
		}
		if err != nil {
			snapshot.Findings = append(snapshot.Findings, relative+": missing or unreadable evidence")
			return false
		}
		return true
	}
	read("timeline.json", &snapshot.Timeline)
	read("bundle-check.json", &snapshot.BundleCheck)
	// Copy only structured evidence. Optional absence is explicit and never becomes a pass.
	for _, relative := range []string{"agent-eval/metrics.json", "validation/validate-nemoclaw-metrics.json", "nemo-deep-code/metrics.json", "runtime/container-summary.json"} {
		var value any
		if localFileExists(filepath.Join(bundleDir, relative)) {
			read(relative, &value)
		}
		snapshot.Evidence[relative] = value
	}
	if stringMapValue(snapshot.BundleCheck, "status") != "ok" {
		snapshot.Findings = append(snapshot.Findings, "Archive completeness or safety check did not pass; inspect bundle-check.json.")
	}
	metrics := map[string]any{}
	if localFileExists(filepath.Join(bundleDir, "benchmark/aiperf-summary.json")) {
		read("benchmark/aiperf-summary.json", &metrics)
		snapshot.Evidence["benchmark/matrix"] = metrics["matrix"]
		snapshot.Evidence["benchmark/targets"] = metrics["targets"]
		snapshot.Evidence["benchmark/warnings"] = metrics["warnings"]
		snapshot.Evidence["benchmark/context"] = map[string]any{"gpu": metrics["gpu"], "container_image": metrics["container_image"], "runner": metrics["runner"], "benchmark_status": metrics["benchmark_status"], "errors": metrics["errors"]}
		for _, item := range anySlice(metrics["runs"]) {
			run, ok := item.(map[string]any)
			if !ok {
				continue
			}
			snapshot.Cells = append(snapshot.Cells, analyzeCell(bundleDir, metrics, run))
		}
		// Preserve every configured missing model/concurrency/token cell, not merely missing target names.
		matrix := mapValue(metrics, "matrix")
		for _, item := range anySlice(metrics["targets"]) {
			target, ok := item.(map[string]any)
			if !ok {
				continue
			}
			for _, model := range stringSliceFromAny(target["models"]) {
				for _, concurrency := range anySlice(matrix["concurrency"]) {
					for _, input := range anySlice(matrix["input_tokens"]) {
						for _, output := range anySlice(matrix["output_tokens"]) {
							expected := map[string]any{"provider": target["provider"], "target": target["name"], "model": model, "concurrency": concurrency, "input_tokens_mean": input, "output_tokens_mean": output, "streaming": target["streaming"]}
							if expected["streaming"] == nil {
								expected["streaming"] = matrix["streaming"]
							}
							found := false
							for _, cell := range snapshot.Cells {
								if aiperfRunKey(mapValue(cell, "run")) == aiperfRunKey(expected) {
									found = true
									break
								}
							}
							if !found {
								expected["status"] = "not run"
								snapshot.Cells = append(snapshot.Cells, map[string]any{"run": expected, "validity": "not run", "findings": []string{"Configured cell has no recorded result."}})
							}
						}
					}
				}
			}
		}
	} else {
		snapshot.Findings = append(snapshot.Findings, "No AIPerf summary is present; no benchmark outcome is inferred.")
	}
	if stringMapValue(snapshot.BundleCheck, "status") != "ok" {
		for _, cell := range snapshot.Cells {
			if cell["validity"] == "valid" {
				cell["validity"] = "limited"
			}
			cell["findings"] = append(cell["findings"].([]string), "Archive check did not pass; completeness and safety require review.")
		}
	}
	// Stable identity separates provider passes and retries while rerendering is idempotent.
	identity, _ := json.Marshal([]any{snapshot.RunID, snapshot.CreatedAt, manifest["backend"]})
	snapshot.ID = fmt.Sprintf("%x", sha256.Sum256(identity))[:24]
	analysisDir := filepath.Join(bundleDir, "analysis")
	if err := writeJSON(filepath.Join(analysisDir, "passes", snapshot.ID+".json"), snapshot); err != nil {
		return err
	}
	paths, err := filepath.Glob(filepath.Join(analysisDir, "passes", "*.json"))
	if err != nil {
		return err
	}
	passes := []analysisSnapshot{}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var pass analysisSnapshot
		if err := json.Unmarshal(data, &pass); err != nil {
			return fmt.Errorf("read retained analysis pass: %w", err)
		}
		if pass.RunID == snapshot.RunID {
			passes = append(passes, pass)
		}
	}
	sort.Slice(passes, func(i, j int) bool {
		if passes[i].CreatedAt == passes[j].CreatedAt {
			return passes[i].ID < passes[j].ID
		}
		return passes[i].CreatedAt < passes[j].CreatedAt
	})
	report := map[string]any{"schema_version": "1.0", "source": TaskName, "run_id": snapshot.RunID, "created_at": snapshot.CreatedAt, "scope": "archive snapshot; final workflow and later cleanup outcomes are in engine/report.json", "passes": passes, "comparison": "Recorded measurements are shown per pass. Provider rankings are not inferred: model equivalence, prompt content, warmup and runtime settings must also match. Smoke samples and flagged cells cannot establish a performance winner."}
	report["comparison_checks"] = analysisComparisonChecks(passes)
	if err := writeJSON(filepath.Join(analysisDir, "perf-summary.json"), report); err != nil {
		return err
	}
	if err := writeTextFile(filepath.Join(analysisDir, "perf-summary.html"), renderDeterministicAnalysis(report, passes)); err != nil {
		return err
	}
	return writeJSON(filepath.Join(analysisDir, "manifest.json"), map[string]any{"title": "NemoClaw Run Analysis", "type": "perf-summary", "html": "perf-summary.html", "json": "perf-summary.json", "source": TaskName, "created_at": snapshot.CreatedAt})
}

// These are compatibility checks of recorded settings, not statistical rankings.
// Use the latest retained pass per provider and keep earlier attempts in the report.
func analysisComparisonChecks(passes []analysisSnapshot) []map[string]any {
	latest := map[string]analysisSnapshot{}
	for _, pass := range passes {
		provider := stringMapValue(pass.Manifest, "backend")
		if provider != "" && len(pass.Cells) > 0 {
			latest[provider] = pass
		}
	}
	providers := make([]string, 0, len(latest))
	for provider := range latest {
		providers = append(providers, provider)
	}
	sort.Strings(providers)
	checks := []map[string]any{}
	for i, left := range providers {
		for _, right := range providers[i+1:] {
			a, b := latest[left], latest[right]
			findings := []string{}
			for _, field := range []string{"concurrency", "input_tokens", "output_tokens", "request_count", "streaming", "endpoint_type", "tokenizers"} {
				am, _ := a.Evidence["benchmark/matrix"].(map[string]any)
				bm, _ := b.Evidence["benchmark/matrix"].(map[string]any)
				av, _ := json.Marshal(am[field])
				bv, _ := json.Marshal(bm[field])
				if am[field] == nil || bm[field] == nil || string(av) != string(bv) {
					findings = append(findings, "Different or missing benchmark setting: "+field)
				}
			}
			if stringMapValue(a.Manifest, "model") == "" || stringMapValue(a.Manifest, "model") != stringMapValue(b.Manifest, "model") {
				findings = append(findings, "Model identity differs or is unknown; model aliases are not assumed equivalent.")
			}
			for _, pass := range []analysisSnapshot{a, b} {
				for _, cell := range pass.Cells {
					if cell["validity"] != "valid" {
						findings = append(findings, stringMapValue(pass.Manifest, "backend")+" contains missing, invalid or limited cells.")
						break
					}
				}
			}
			status := "recorded settings match; prompt, warmup and runtime equivalence unverified"
			if len(findings) > 0 {
				status = "not comparable"
			}
			checks = append(checks, map[string]any{"providers": []string{left, right}, "status": status, "findings": findings})
		}
	}
	return checks
}

// Resolve only the run's explicitly named raw export, inside the archive root.
// A directory scan could accidentally attribute a previous provider's agent export.
func archivedProfilePath(metrics, run map[string]any) (string, bool) {
	root := filepath.Clean(stringMapValue(metrics, "artifact_dir"))
	source := stringMapValue(run, "profile_export")
	if root == "." || source == "" {
		return "", false
	}
	relative, err := filepath.Rel(root, source)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
		return "", false
	}
	if filepath.Base(relative) != "profile_export_aiperf.json" {
		return "", false
	}
	return filepath.Join("benchmark", "aiperf-artifacts", relative), true
}

func analysisNumber(value any) (float64, bool) {
	data, err := json.Marshal(value)
	if err != nil || value == nil {
		return 0, false
	}
	var number float64
	if json.Unmarshal(data, &number) != nil || math.IsNaN(number) || math.IsInf(number, 0) {
		return 0, false
	}
	return number, true
}

// AIPerf versions use both token_count and sequence_length metric names.
func rawMetric(raw map[string]any, key string) map[string]any {
	if value := mapValue(raw, key); len(value) > 0 {
		return value
	}
	switch key {
	case "input_token_count":
		return mapValue(raw, "input_sequence_length")
	case "output_token_count":
		return mapValue(raw, "output_sequence_length")
	}
	return nil
}

func rawNumber(raw map[string]any, key, stat string) (float64, bool) {
	return analysisNumber(rawMetric(raw, key)[stat])
}

// AIPerf 0.13 moved model names and load settings into models.items and phases.
// Reject ambiguous multi-phase exports instead of guessing which phase ran.
func rawProfileConfig(raw map[string]any) ([]string, map[string]any) {
	config := mapValue(raw, "input_config")
	if _, modern := config["models"]; !modern {
		return stringSliceFromAny(mapValue(config, "endpoint")["model_names"]), mapValue(config, "loadgen")
	}
	models := []string{}
	for _, item := range anySlice(mapValue(config, "models")["items"]) {
		model, _ := item.(map[string]any)
		models = append(models, stringMapValue(model, "name"))
	}
	profiles := []map[string]any{}
	for _, item := range anySlice(config["phases"]) {
		phase, _ := item.(map[string]any)
		if stringMapValue(phase, "kind") == "profiling" {
			profiles = append(profiles, phase)
		}
	}
	if len(profiles) != 1 {
		return models, nil
	}
	return models, map[string]any{"concurrency": profiles[0]["concurrency"], "request_count": profiles[0]["requests"]}
}

func analyzeCell(bundleDir string, metrics, run map[string]any) map[string]any {
	relative, ok := archivedProfilePath(metrics, run)
	raw := map[string]any{}
	var rawError error
	if !ok {
		rawError = fmt.Errorf("Raw AIPerf export has no safe archive-relative path.")
	} else {
		var err error
		raw, err = readLocalJSONMap(filepath.Join(bundleDir, relative))
		if err != nil {
			rawError = fmt.Errorf("Raw AIPerf JSON export is missing or unreadable.")
		}
	}
	return analyzeRawCell(metrics, run, raw, relative, rawError)
}

func analyzeRawCell(metrics, run, raw map[string]any, relative string, rawError error) map[string]any {
	findings := []string{}
	validity := "valid"
	flag := func(reason string, invalid bool) {
		findings = append(findings, reason)
		if invalid {
			validity = "invalid"
		} else if validity == "valid" {
			validity = "limited"
		}
	}
	cell := map[string]any{"run": run, "matrix": metrics["matrix"]}
	status := stringMapValue(run, "status")
	exitCode, hasExit := analysisNumber(run["exit_code"])
	if status != "success" || !hasExit || exitCode != 0 {
		flag("Missing successful status/exit evidence or benchmark process failed.", true)
	}
	if count, ok := analysisNumber(run["failed_requests"]); ok && count > 0 {
		flag("Benchmark recorded failed requests.", true)
	}
	if rawError != nil {
		flag(rawError.Error(), true)
	}
	if relative != "" {
		cell["raw_source"] = filepath.ToSlash(relative)
	}
	// Retain raw metrics and input settings with this pass before the next provider overwrites them.
	cell["raw_export"] = raw
	models, loadgen := rawProfileConfig(raw)
	if len(models) != 1 || models[0] != stringMapValue(run, "model") {
		flag("Raw export model does not match the recorded cell.", true)
	}
	rawConcurrency, hasConcurrency := analysisNumber(loadgen["concurrency"])
	concurrency, hasRecordedConcurrency := analysisNumber(run["concurrency"])
	if !hasConcurrency || !hasRecordedConcurrency || rawConcurrency != concurrency {
		flag("Raw export concurrency does not match the recorded cell.", true)
	}
	if _, ok := raw["error_summary"]; !ok {
		flag("Raw request error summary is missing.", false)
	}
	if len(anySlice(raw["error_summary"])) > 0 || len(anySlice(run["aiperf_error_summary"])) > 0 {
		flag("AIPerf reports request errors; inspect the retained error_summary.", true)
	}
	for _, key := range []string{"error_request_count", "error_count", "failed_requests"} {
		if count, ok := rawNumber(raw, key, "avg"); ok && count > 0 {
			flag("Raw AIPerf error count is nonzero: "+key, true)
		}
	}
	if cancelled, _ := raw["was_cancelled"].(bool); cancelled {
		flag("AIPerf was cancelled.", true)
	}
	for _, metric := range []struct{ key, stat, unit string }{{"request_latency", "p50", "ms"}, {"request_latency", "p90", "ms"}, {"request_throughput", "avg", "requests/sec"}, {"output_token_throughput", "avg", "tokens/sec"}, {"input_token_count", "avg", "tokens"}, {"output_token_count", "avg", "tokens"}} {
		if n, ok := rawNumber(raw, metric.key, metric.stat); !ok || n < 0 {
			flag("Raw metric missing or invalid: "+metric.key+"."+metric.stat, true)
		}
		if stringMapValue(rawMetric(raw, metric.key), "unit") != metric.unit {
			flag("Raw metric has missing or unsupported units: "+metric.key, true)
		}
	}
	count, countOK := rawNumber(raw, "request_latency", "count")
	cell["sample_count"] = nil
	if countOK {
		cell["sample_count"] = count
	}
	if !countOK || count < 1 {
		flag("No successful request sample count is recorded.", true)
	} else if count < 10 {
		flag("Fewer than 10 successful requests: smoke evidence only, not a reliable percentile comparison.", false)
	}
	expected, expectedOK := analysisNumber(loadgen["request_count"])
	if !expectedOK {
		expected, expectedOK = analysisNumber(mapValue(metrics, "matrix")["request_count"])
	}
	if countOK && expectedOK && count < expected {
		flag("Fewer successful samples than requested.", true)
	}
	streaming, streamKnown := run["streaming"].(bool)
	if !streamKnown {
		flag("Streaming mode is unknown.", false)
	}
	if streaming {
		for _, key := range []string{"time_to_first_token", "inter_token_latency"} {
			if _, ok := rawNumber(raw, key, "p50"); !ok {
				flag("Streaming timing is missing: "+key, false)
			}
		}
	}
	for _, key := range []string{"osl_mismatch_count", "usage_discrepancy_count", "usage_completion_tokens_diff_pct", "osl_mismatch_diff_pct"} {
		if n, ok := rawNumber(raw, key, "avg"); ok && math.Abs(n) > 0 {
			flag("Token accounting or requested-output mismatch: "+key, false)
		}
	}
	if observed, ok := rawNumber(raw, "output_token_count", "avg"); ok {
		if requested, ok := analysisNumber(run["output_tokens_mean"]); ok && observed != requested {
			flag("Observed output length differs from requested output length.", false)
		}
		if server, ok := rawNumber(raw, "usage_completion_tokens", "avg"); ok && server != observed {
			flag("Server completion usage differs from tokenizer output count.", false)
		}
	}
	cell["validity"] = validity
	cell["findings"] = findings
	return cell
}

func renderDeterministicAnalysis(report map[string]any, passes []analysisSnapshot) string {
	var b strings.Builder
	// Keep the existing compact benchmark table and escaping behavior in the Visualizer.
	documents := []string{}
	for _, pass := range passes {
		rows := []map[string]any{}
		for _, cell := range pass.Cells {
			run := mapValue(cell, "run")
			row := aiperfSummaryRows(nemoClawAnalysisLabel(pass.Manifest)+" / "+stringMapValue(pass.Manifest, "backend"), map[string]any{"runs": []any{run}})
			if len(row) == 0 {
				continue
			}
			row[0]["status"] = cell["validity"]
			raw := mapValue(cell, "raw_export")
			for _, metric := range []struct{ column, key, stat, unit string }{{"request_latency_p50_ms", "request_latency", "p50", "ms"}, {"request_latency_p90_ms", "request_latency", "p90", "ms"}, {"requests_per_second", "request_throughput", "avg", "requests/sec"}, {"output_tokens_per_sec", "output_token_throughput", "avg", "tokens/sec"}, {"tokens_per_sec_user", "e2e_output_token_throughput", "avg", "tokens/sec/user"}, {"ttft_p50_ms", "time_to_first_token", "p50", "ms"}, {"ttft_p90_ms", "time_to_first_token", "p90", "ms"}} {
				delete(row[0], metric.column)
				if value, ok := rawNumber(raw, metric.key, metric.stat); ok && stringMapValue(rawMetric(raw, metric.key), "unit") == metric.unit {
					row[0][metric.column] = value
				}
			}
			if run["failed_requests"] == nil {
				delete(row[0], "failed_requests")
			}
			// A non-streaming response has no measured TTFT, even if a wrapper supplies one.
			if stream, _ := run["streaming"].(bool); !stream {
				delete(row[0], "ttft_p50_ms")
				delete(row[0], "ttft_p90_ms")
			}
			rows = append(rows, row[0])
		}
		if len(rows) > 0 {
			documents = append(documents, renderAIPerfAnalysisHTML("NemoClaw Run Analysis", pass.RunID, pass.CreatedAt, map[string]any{"matrix": pass.Evidence["benchmark/matrix"]}, rows))
		}
	}
	b.WriteString("<html><head><meta charset=\"utf-8\"><style>body{font-family:Arial,sans-serif;color:#1f2937}section{padding:24px;border:1px solid #d8dee6;border-radius:8px;margin:16px 0}table{border-collapse:collapse;width:100%}td,th{padding:8px;border-bottom:1px solid #d8dee6;text-align:left}th{background:#eef1f5}pre{white-space:pre-wrap;overflow-wrap:anywhere}</style></head><body><section><h2>Evidence and validity</h2><p>")
	b.WriteString(html.EscapeString(stringMapValue(report, "scope")))
	b.WriteString("</p><p>" + html.EscapeString(stringMapValue(report, "comparison")) + "</p></section>")
	analysisJSONSection(&b, "Cross-provider compatibility checks", report["comparison_checks"])
	for _, pass := range passes {
		b.WriteString("<section><h2>" + html.EscapeString(stringMapValue(pass.Manifest, "backend")) + " — " + html.EscapeString(pass.CreatedAt) + "</h2><p>Pass " + html.EscapeString(pass.ID) + "; archive check: " + html.EscapeString(stringMapValue(pass.BundleCheck, "status")) + "</p>")
		for _, finding := range pass.Findings {
			b.WriteString("<p>" + html.EscapeString(finding) + "</p>")
		}
		b.WriteString("<h3>Benchmark validity</h3><table><tr><th>Target / model</th><th>Validity</th><th>Findings</th></tr>")
		for _, cell := range pass.Cells {
			run := mapValue(cell, "run")
			findings, _ := json.Marshal(cell["findings"])
			b.WriteString("<tr><td>" + html.EscapeString(stringMapValue(run, "target")+" / "+stringMapValue(run, "model")) + "</td><td>" + html.EscapeString(stringMapValue(cell, "validity")) + "</td><td>" + html.EscapeString(string(findings)) + "</td></tr>")
		}
		b.WriteString("</table><h3>Task history at archive time</h3><table><tr><th>Task</th><th>Occurrence / attempt</th><th>Status</th><th>Duration (ms)</th><th>Recorded error</th></tr>")
		for index, event := range pass.Timeline {
			if event.Status == "started" {
				terminal := false
				for _, later := range pass.Timeline[index+1:] {
					if later.Phase == event.Phase && later.Occurrence == event.Occurrence && later.Attempt == event.Attempt {
						terminal = true
						break
					}
				}
				if terminal {
					continue
				}
				event.Status = "running"
			}
			duration := "n/a"
			if event.Attempt > 0 && (event.Status == "completed" || event.Status == "failed") {
				duration = fmt.Sprint(event.DurationMS)
			}
			b.WriteString(fmt.Sprintf("<tr><td>%s</td><td>%d / %d</td><td>%s</td><td>%s</td><td>%s</td></tr>", html.EscapeString(event.Phase), event.Occurrence, event.Attempt, html.EscapeString(event.Status), duration, html.EscapeString(event.Error)))
		}
		b.WriteString("</table><h3>Agent evaluation</h3><p>Recorded required-fact and forbidden-claim checks; this is a configured rubric, not an unrestricted quality assessment.</p>")
		evaluation, _ := pass.Evidence["agent-eval/metrics.json"].(map[string]any)
		b.WriteString("<table><tr><th>Scenario</th><th>Success</th><th>Quality score</th><th>Duration (s)</th><th>Missing facts</th><th>Forbidden claims</th><th>Error</th></tr>")
		for _, item := range anySlice(evaluation["scenarios"]) {
			scenario, _ := item.(map[string]any)
			b.WriteString("<tr>")
			for _, key := range []string{"name", "success", "quality_score", "wall_clock_seconds", "missing_required_facts", "hallucination_flags", "error"} {
				value := "n/a"
				if scenario[key] != nil {
					data, _ := json.Marshal(scenario[key])
					value = string(data)
				}
				b.WriteString("<td>" + html.EscapeString(value) + "</td>")
			}
			b.WriteString("</tr>")
		}
		b.WriteString("</table>")
		analysisJSONSection(&b, "Benchmark context", pass.Evidence["benchmark/context"])
		analysisJSONSection(&b, "Agent scenarios, scores, missing facts and errors", pass.Evidence["agent-eval/metrics.json"])
		analysisJSONSection(&b, "Validation", pass.Evidence["validation/validate-nemoclaw-metrics.json"])
		analysisJSONSection(&b, "Nemo Deep Code", pass.Evidence["nemo-deep-code/metrics.json"])
		analysisJSONSection(&b, "Runtime containers", pass.Evidence["runtime/container-summary.json"])
		analysisJSONSection(&b, "Model and image provenance", map[string]any{"inference": pass.Manifest["inference_provenance"], "images": pass.Manifest["image_artifacts"], "model": pass.Manifest["model"]})
		analysisJSONSection(&b, "Cleanup recorded before this archive (later cleanup is not yet observed)", pass.Manifest["destroy_results"])
		analysisJSONSection(&b, "Archive checks", pass.BundleCheck)
		b.WriteString("</section>")
	}
	b.WriteString("</body></html>")
	documents = append(documents, b.String())
	return combineAnalysisHTML(documents)
}

func analysisJSONSection(b *strings.Builder, title string, value any) {
	b.WriteString("<details><summary>" + html.EscapeString(title) + "</summary><pre>")
	if value == nil {
		b.WriteString("Not recorded")
	} else {
		data, _ := json.MarshalIndent(value, "", "  ")
		b.WriteString(html.EscapeString(string(data)))
	}
	b.WriteString("</pre></details>")
}
