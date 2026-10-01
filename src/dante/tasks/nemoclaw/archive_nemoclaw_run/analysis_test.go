// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package archive_nemoclaw_run

import (
	"encoding/json"
	"gotest.tools/v3/assert"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func analysisFixture(t *testing.T, dir, provider, created string) (map[string]any, map[string]any, map[string]any) {
	t.Helper()
	manifest := map[string]any{"run_id": "test-run", "created_at": created, "backend": provider, "hostname": "spark2", "model": "test-model"}
	run := map[string]any{"target": "agent", "provider": provider, "model": "test-model", "concurrency": 1, "input_tokens_mean": 32, "output_tokens_mean": 128, "streaming": false, "status": "success", "exit_code": 0, "failed_requests": 0, "profile_export": "/remote/artifacts/agent/profile_export_aiperf.json"}
	metrics := map[string]any{"artifact_dir": "/remote/artifacts", "matrix": map[string]any{"request_count": 20, "concurrency": []any{1}, "input_tokens": []any{32}, "output_tokens": []any{128}, "streaming": false}, "runs": []any{run}, "targets": []any{map[string]any{"name": "agent", "provider": provider, "models": []any{"test-model"}, "streaming": false}}}
	raw := map[string]any{"error_summary": []any{}, "request_latency": map[string]any{"p50": 100, "p90": 120, "count": 20, "unit": "ms"}, "request_throughput": map[string]any{"avg": 10, "unit": "requests/sec"}, "output_token_throughput": map[string]any{"avg": 1280, "unit": "tokens/sec"}, "input_token_count": map[string]any{"avg": 32, "unit": "tokens"}, "output_token_count": map[string]any{"avg": 128, "unit": "tokens"}, "input_config": map[string]any{"endpoint": map[string]any{"model_names": []any{"test-model"}}, "loadgen": map[string]any{"request_count": 20, "concurrency": 1}}}
	assert.NilError(t, writeJSON(filepath.Join(dir, "manifest.json"), manifest))
	assert.NilError(t, writeJSON(filepath.Join(dir, "timeline.json"), []timelineEvent{{Phase: "deploy-nemoclaw", Status: "completed", Attempt: 1, Occurrence: 1, DurationMS: 50}, {Phase: TaskName, Status: "running", Attempt: 1}, {Phase: "destroy-nemoclaw", Status: "configured"}}))
	assert.NilError(t, writeJSON(filepath.Join(dir, "bundle-check.json"), map[string]any{"status": "ok"}))
	assert.NilError(t, writeJSON(filepath.Join(dir, "benchmark/aiperf-summary.json"), metrics))
	assert.NilError(t, writeJSON(filepath.Join(dir, "benchmark/aiperf-artifacts/agent/profile_export_aiperf.json"), raw))
	return metrics, run, raw
}

func TestDeterministicAnalysisRetainsProviderEvidenceAndRetries(t *testing.T) {
	dir := t.TempDir()
	analysisFixture(t, dir, "ollama", "2026-09-30T01:00:00Z")
	assert.NilError(t, writeJSON(filepath.Join(dir, "agent-eval/metrics.json"), map[string]any{"scenarios": []any{map[string]any{"name": "fact check", "success": false, "quality_score": 2, "missing_required_facts": []any{"capacity"}, "error": "<script>alert(1)</script>"}}}))
	assert.NilError(t, writeDeterministicAnalysis(dir))
	beforeJSON, err := os.ReadFile(filepath.Join(dir, "analysis/perf-summary.json"))
	assert.NilError(t, err)
	beforeHTML, err := os.ReadFile(filepath.Join(dir, "analysis/perf-summary.html"))
	assert.NilError(t, err)
	assert.NilError(t, writeDeterministicAnalysis(dir))
	afterJSON, err := os.ReadFile(filepath.Join(dir, "analysis/perf-summary.json"))
	assert.NilError(t, err)
	afterHTML, err := os.ReadFile(filepath.Join(dir, "analysis/perf-summary.html"))
	assert.NilError(t, err)
	assert.Equal(t, string(beforeJSON), string(afterJSON))
	assert.Equal(t, string(beforeHTML), string(afterHTML))
	assert.Assert(t, !strings.Contains(string(afterHTML), "<script>"))
	assert.Assert(t, strings.Contains(string(afterHTML), "capacity"))
	for i, provider := range []string{"vllm", "nim", "nim"} {
		analysisFixture(t, dir, provider, []string{"2026-09-30T02:00:00Z", "2026-09-30T03:00:00Z", "2026-09-30T04:00:00Z"}[i])
		assert.NilError(t, writeDeterministicAnalysis(dir))
	}
	report, err := readLocalJSONMap(filepath.Join(dir, "analysis/perf-summary.json"))
	assert.NilError(t, err)
	passes := anySlice(report["passes"])
	assert.Equal(t, len(passes), 4)
	first := passes[0].(map[string]any)
	assert.Equal(t, stringMapValue(mapValue(first, "manifest"), "backend"), "ollama")
	cell := anySlice(first["cells"])[0].(map[string]any)
	assert.Equal(t, stringMapValue(cell, "validity"), "valid")
	assert.Equal(t, floatMapValue(mapValue(mapValue(cell, "raw_export"), "request_latency"), "p50"), float64(100))
}

func TestAnalysisValidityRequiresRawEvidence(t *testing.T) {
	cases := []struct {
		name, want, reason string
		mutate             func(map[string]any, map[string]any)
	}{
		{"success", "valid", "", func(run, raw map[string]any) {}},
		{"missing exit", "invalid", "Missing successful", func(run, raw map[string]any) { delete(run, "exit_code") }},
		{"missing raw metric", "invalid", "Raw metric missing", func(run, raw map[string]any) { delete(raw, "request_latency") }},
		{"request error", "invalid", "request errors", func(run, raw map[string]any) { raw["error_summary"] = []any{map[string]any{"message": "HTTP 500"}} }},
		{"units", "invalid", "unsupported units", func(run, raw map[string]any) { mapValue(raw, "request_latency")["unit"] = "sec" }},
		{"wrong model", "invalid", "model does not match", func(run, raw map[string]any) { run["model"] = "other-model" }},
		{"token mismatch", "limited", "Server completion usage", func(run, raw map[string]any) { raw["usage_completion_tokens"] = map[string]any{"avg": 16} }},
		{"one sample", "invalid", "Fewer than 10", func(run, raw map[string]any) { mapValue(raw, "request_latency")["count"] = 1 }},
		{"cancelled", "invalid", "cancelled", func(run, raw map[string]any) { raw["was_cancelled"] = true }},
		{"streaming timing", "limited", "Streaming timing", func(run, raw map[string]any) { run["streaming"] = true }},
		{"unsafe path", "invalid", "safe archive-relative", func(run, raw map[string]any) { run["profile_export"] = "/elsewhere/profile_export_aiperf.json" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			metrics, run, raw := analysisFixture(t, dir, "nim", "fixed")
			tc.mutate(run, raw)
			assert.NilError(t, writeJSON(filepath.Join(dir, "benchmark/aiperf-artifacts/agent/profile_export_aiperf.json"), raw))
			cell := analyzeCell(dir, metrics, run)
			assert.Equal(t, stringMapValue(cell, "validity"), tc.want)
			data, _ := json.Marshal(cell["findings"])
			assert.Assert(t, strings.Contains(string(data), tc.reason))
		})
	}
}

func TestAnalysisMissingConfiguredCellsAndDestroyOnly(t *testing.T) {
	dir := t.TempDir()
	metrics, _, _ := analysisFixture(t, dir, "nim", "fixed")
	mapValue(metrics, "matrix")["concurrency"] = []any{1, 2}
	assert.NilError(t, writeJSON(filepath.Join(dir, "benchmark/aiperf-summary.json"), metrics))
	assert.NilError(t, writeDeterministicAnalysis(dir))
	report, err := readLocalJSONMap(filepath.Join(dir, "analysis/perf-summary.json"))
	assert.NilError(t, err)
	cells := anySlice(anySlice(report["passes"])[0].(map[string]any)["cells"])
	assert.Equal(t, len(cells), 2)
	assert.Equal(t, stringMapValue(cells[1].(map[string]any), "validity"), "not run")
	assert.NilError(t, os.Remove(filepath.Join(dir, "benchmark/aiperf-summary.json")))
	assert.NilError(t, writeDeterministicAnalysis(dir))
	data, err := os.ReadFile(filepath.Join(dir, "analysis/perf-summary.html"))
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(data), "No AIPerf summary"))
	assert.Assert(t, strings.Contains(string(data), "later cleanup outcomes"))
}

func TestSummaryDoesNotInventSuccessOrHideAnotherProvider(t *testing.T) {
	rows := aiperfSummaryRows("test", map[string]any{"runs": []any{map[string]any{"target": "agent", "provider": "ollama"}}, "targets": []any{map[string]any{"name": "agent", "provider": "nim"}}})
	assert.Equal(t, len(rows), 2)
	assert.Equal(t, stringMapValue(rows[0], "status"), "unknown")
	assert.Equal(t, stringMapValue(rows[1], "status"), "not run")
}

// Optional read-only replay; never changes the supplied evidence or contacts its host.
func TestAnalysisArchivedEvidenceReplay(t *testing.T) {
	root := os.Getenv("DANTE_ANALYSIS_TEST_BUNDLES")
	if root == "" {
		t.Skip("set DANTE_ANALYSIS_TEST_BUNDLES for archived evidence replay")
	}
	dir := t.TempDir()
	for _, provider := range []string{"ollama", "vllm", "nim"} {
		source := filepath.Join(root, provider)
		assert.NilError(t, filepath.WalkDir(source, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			relative, err := filepath.Rel(source, path)
			if err != nil {
				return err
			}
			if relative == "analysis" {
				return filepath.SkipDir
			}
			if entry.IsDir() {
				return os.MkdirAll(filepath.Join(dir, relative), 0o700)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(dir, relative), data, 0o600)
		}))
		assert.NilError(t, writeDeterministicAnalysis(dir))
	}
	report, err := readLocalJSONMap(filepath.Join(dir, "analysis/perf-summary.json"))
	assert.NilError(t, err)
	passes := anySlice(report["passes"])
	assert.Equal(t, len(passes), 3)
	for _, p := range passes {
		pass := p.(map[string]any)
		for _, c := range anySlice(pass["cells"]) {
			cell := c.(map[string]any)
			provider := stringMapValue(mapValue(pass, "manifest"), "backend")
			target := stringMapValue(mapValue(cell, "run"), "target")
			expected := "limited"
			if provider == "vllm" && target == "openclaw-agent" {
				expected = "invalid"
			}
			assert.Equal(t, stringMapValue(cell, "validity"), expected)
			t.Log(provider, target, cell["validity"], cell["findings"])
		}
	}
}

func TestAnalysisPreservesRedactionAndIncompleteEvidence(t *testing.T) {
	dir := t.TempDir()
	analysisFixture(t, dir, "nim", "fixed")
	assert.NilError(t, writeJSON(filepath.Join(dir, "agent-eval/metrics.json"), map[string]any{"error": "configured-private-value"}))
	assert.NilError(t, redactBundle(dir, []string{"configured-private-value"}))
	assert.NilError(t, writeJSON(filepath.Join(dir, "bundle-check.json"), map[string]any{"status": "incomplete"}))
	assert.NilError(t, writeDeterministicAnalysis(dir))
	data, err := os.ReadFile(filepath.Join(dir, "analysis/perf-summary.json"))
	assert.NilError(t, err)
	assert.Assert(t, !strings.Contains(string(data), "configured-private-value"))
	report, err := readLocalJSONMap(filepath.Join(dir, "analysis/perf-summary.json"))
	assert.NilError(t, err)
	cell := anySlice(anySlice(report["passes"])[0].(map[string]any)["cells"])[0].(map[string]any)
	assert.Equal(t, stringMapValue(cell, "validity"), "limited")
	assert.NilError(t, os.WriteFile(filepath.Join(dir, "benchmark/aiperf-summary.json"), []byte("{broken"), 0o600))
	assert.NilError(t, writeDeterministicAnalysis(dir))
	data, err = os.ReadFile(filepath.Join(dir, "analysis/perf-summary.json"))
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(data), "missing or unreadable evidence"))
}

func TestComparisonDoesNotTreatUnequalSettingsAsComparable(t *testing.T) {
	matrix := map[string]any{"concurrency": []any{1}, "input_tokens": []any{32}, "output_tokens": []any{128}, "request_count": 20, "streaming": false, "endpoint_type": "chat", "tokenizers": map[string]any{"model": "tokenizer"}}
	a := analysisSnapshot{Manifest: map[string]any{"backend": "ollama", "model": "model"}, Evidence: map[string]any{"benchmark/matrix": matrix}, Cells: []map[string]any{{"validity": "valid"}}}
	b := analysisSnapshot{Manifest: map[string]any{"backend": "nim", "model": "different-model"}, Evidence: map[string]any{"benchmark/matrix": matrix}, Cells: []map[string]any{{"validity": "valid"}}}
	checks := analysisComparisonChecks([]analysisSnapshot{a, b})
	assert.Equal(t, len(checks), 1)
	assert.Equal(t, stringMapValue(checks[0], "status"), "not comparable")
	b.Manifest["model"] = "model"
	checks = analysisComparisonChecks([]analysisSnapshot{a, b})
	assert.Assert(t, strings.Contains(stringMapValue(checks[0], "status"), "equivalence unverified"))
}

func TestAnalysisAIPerf013Config(t *testing.T) {
	for _, ambiguous := range []bool{false, true} {
		dir := t.TempDir()
		metrics, run, raw := analysisFixture(t, dir, "ollama", "fixed")
		phases := []any{map[string]any{"name": "warmup", "kind": "warmup", "concurrency": 9}, map[string]any{"name": "profiling", "kind": "profiling", "type": "concurrency", "requests": 20, "concurrency": 1}}
		if ambiguous {
			phases = append(phases, phases[1])
		}
		raw["input_config"] = map[string]any{"models": map[string]any{"items": []any{map[string]any{"name": "test-model"}}}, "phases": phases}
		assert.NilError(t, writeJSON(filepath.Join(dir, "benchmark/aiperf-artifacts/agent/profile_export_aiperf.json"), raw))
		cell := analyzeCell(dir, metrics, run)
		want := "valid"
		if ambiguous {
			want = "invalid"
		}
		assert.Equal(t, stringMapValue(cell, "validity"), want)
	}
}

func TestRegenerateAnalysisUsesRetainedEvidence(t *testing.T) {
	dir := t.TempDir()
	analysisFixture(t, dir, "ollama", "first")
	assert.NilError(t, writeDeterministicAnalysis(dir))
	paths, err := filepath.Glob(filepath.Join(dir, "analysis/passes/*.json"))
	assert.NilError(t, err)
	pass, err := readLocalJSONMap(paths[0])
	assert.NilError(t, err)
	cell := anySlice(pass["cells"])[0].(map[string]any)
	cell["validity"] = "invalid"
	cell["findings"] = []string{"old parser mismatch"}
	rawBefore, _ := json.Marshal(cell["raw_export"])
	assert.NilError(t, writeJSON(paths[0], pass))
	analysisFixture(t, dir, "nim", "second")
	assert.NilError(t, RegenerateAnalysis(dir))
	pass, err = readLocalJSONMap(paths[0])
	assert.NilError(t, err)
	cell = anySlice(pass["cells"])[0].(map[string]any)
	assert.Equal(t, stringMapValue(cell, "validity"), "valid")
	rawAfter, _ := json.Marshal(cell["raw_export"])
	assert.Equal(t, string(rawBefore), string(rawAfter))
	before, err := os.ReadFile(filepath.Join(dir, "analysis/perf-summary.json"))
	assert.NilError(t, err)
	assert.NilError(t, RegenerateAnalysis(dir))
	after, err := os.ReadFile(filepath.Join(dir, "analysis/perf-summary.json"))
	assert.NilError(t, err)
	assert.Equal(t, string(before), string(after))
}
