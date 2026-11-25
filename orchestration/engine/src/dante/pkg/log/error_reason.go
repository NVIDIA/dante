// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package log

import (
	"regexp"
	"sort"
	"strings"
)

const (
	errorReasonPrefix    = "Error Reason: "
	maxErrorReasonRunes  = 500
	minFailureMatchScore = 1
)

type failureReasonPattern struct {
	re    *regexp.Regexp
	score int
}

var (
	ansiEscapePattern       = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	actionContextSuffix     = regexp.MustCompile(`\s+attempt=\d+\s+task=\S+\s*$`)
	sensitiveFragment       = regexp.MustCompile(`(?i)(api[_-]?key|token|password|secret)(\s*(?:=|:)\s*)\S+`)
	explicitReasonPattern   = regexp.MustCompile(`(?i)\berror reason:\s*(.+)$`)
	failureReasonCandidates = []failureReasonPattern{
		{re: regexp.MustCompile(`(?i)\b(fatal|panic|traceback|exception|segmentation fault)\b`), score: 900},
		// Require diagnostic separators around timeout phrases so successful
		// progress such as "Downloaded wait-timeout v0.2.1" is not mistaken
		// for a timeout failure.
		{re: regexp.MustCompile(`(?i)(^|[[:space:]:])(timed out|timeout|deadline exceeded|exceeded timeout)([[:space:]:.!]|$)`), score: 850},
		// Validation scripts often phrase the terminal failure as "did not
		// answer/reach/report/return" instead of using the literal word
		// "failed". Score those lines above generic noisy errors so the
		// operator sees the failed validation gate, not an unrelated log tail.
		{re: regexp.MustCompile(`(?i)(did not answer|did not respond|did not reach|did not report|did not return)`), score: 840},
		{re: regexp.MustCompile(`(?i)(permission denied|access denied|operation not permitted|unauthorized|forbidden)`), score: 820},
		{re: regexp.MustCompile(`(?i)\b(is missing|are missing|required|requires|must enable|must have)\b`), score: 800},
		{re: regexp.MustCompile(`(?i)(is invalid|invalid value|error when (?:applying|patching))`), score: 780},
		{re: regexp.MustCompile(`(?i)(no such file|command not found|not found|cannot find|could not locate)`), score: 760},
		{re: regexp.MustCompile(`(?i)(connection refused|connection reset|network is unreachable|no route to host|i/o timeout|unavailable)`), score: 740},
		{re: regexp.MustCompile(`(?i)(failed|failure|unable to|cannot|could not|invalid|exited with|exit status|process exited|error)`), score: 700},
	}
)

// ErrorReason emits one concise, operator-facing failure hint at ERROR level.
// Task implementations often stream or attach very large stdout/stderr blobs,
// while core only receives a wrapped Go error. This helper bridges those two
// views: command wrappers can pass their raw combined output, and core can call
// it without output to fall back to the current task action log. The heuristic
// is intentionally best-effort and never changes task success/failure behavior.
func ErrorReason(err error, outputs ...[]byte) {
	if err == nil {
		return
	}

	reason := InferErrorReason(err, outputs...)
	if strings.TrimSpace(reason) == "" {
		reason = err.Error()
	}
	if !markErrorReasonLogged() {
		return
	}
	Error(errorReasonPrefix + reason)
}

// InferErrorReason returns the most useful single-line reason it can find from
// explicit command output or, when no output is supplied, from the current
// task's recorded action log. It is exported for command packages that need the
// same inference without forcing them to understand log.json internals.
func InferErrorReason(err error, outputs ...[]byte) string {
	lines := make([]string, 0)
	for _, output := range outputs {
		lines = append(lines, splitDiagnosticLines(string(output))...)
	}
	if len(lines) == 0 {
		lines = currentTaskDiagnosticLines()
	}

	if reason := bestFailureReason(lines); reason != "" {
		return reason
	}
	if err != nil {
		return sanitizeErrorReasonLine(err.Error())
	}
	return ""
}

func currentTaskDiagnosticLines() []string {
	actionMu.RLock()
	defer actionMu.RUnlock()

	task := taskMap[currentTask]
	entries := make([]ActionLog, 0)
	for _, actionEntries := range task.ActionLog {
		entries = append(entries, actionEntries...)
	}
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].Timestamp < entries[j].Timestamp
	})
	lines := make([]string, 0)
	for _, entry := range entries {
		lines = append(lines, splitDiagnosticLines(entry.Message)...)
	}
	return lines
}

func splitDiagnosticLines(text string) []string {
	text = strings.ReplaceAll(text, "\r", "\n")
	rawLines := strings.Split(text, "\n")
	lines := make([]string, 0, len(rawLines))
	for _, rawLine := range rawLines {
		line := normalizeDiagnosticLine(rawLine)
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func normalizeDiagnosticLine(line string) string {
	line = strings.TrimSpace(ansiEscapePattern.ReplaceAllString(line, ""))
	if line == "" {
		return ""
	}
	line = strings.TrimSpace(strings.TrimPrefix(line, "|"))
	if idx := strings.Index(line, "content="); idx >= 0 {
		line = strings.TrimSpace(line[idx+len("content="):])
	}
	line = actionContextSuffix.ReplaceAllString(line, "")
	return strings.TrimSpace(line)
}

func bestFailureReason(lines []string) string {
	bestScore := 0
	bestLine := ""
	for _, line := range lines {
		if shouldIgnoreFailureReasonLine(line) {
			continue
		}
		if match := explicitReasonPattern.FindStringSubmatch(line); len(match) == 2 {
			return sanitizeErrorReasonLine(match[1])
		}
		score := failureReasonScore(line)
		if score >= minFailureMatchScore && score >= bestScore {
			// Prefer the later line on ties because tools usually print the
			// actionable terminal cause after earlier context and progress logs.
			bestScore = score
			bestLine = line
		}
	}
	return sanitizeErrorReasonLine(bestLine)
}

func failureReasonScore(line string) int {
	for _, candidate := range failureReasonCandidates {
		if candidate.re.MatchString(line) {
			return candidate.score
		}
	}
	return 0
}

func shouldIgnoreFailureReasonLine(line string) bool {
	lower := strings.ToLower(strings.TrimSpace(line))
	if lower == "" {
		return true
	}
	if strings.HasPrefix(lower, "< ") || strings.HasPrefix(lower, "> ") || strings.HasPrefix(lower, "* ") {
		return true
	}
	ignoredFragments := []string{
		"dante_diagnostic_file",
		"end_dante_diagnostic_file",
		"failure diagnostics",
		"failure-artifacts",
		"artifacts directory:",
		"install log:",
		"validation timeout:",
		"gateway log tail:",
		"docker container snapshot:",
		"openShell sandbox list:",
		"openshell sandbox list:",
		"live sandbox diagnostics:",
		"kubectl.kubernetes.io/last-applied-configuration annotation",
		"npm warn ",
		"warning!",
	}
	for _, fragment := range ignoredFragments {
		if strings.Contains(lower, strings.ToLower(fragment)) {
			return true
		}
	}
	return false
}

func sanitizeErrorReasonLine(line string) string {
	line = strings.TrimSpace(ansiEscapePattern.ReplaceAllString(line, ""))
	line = actionContextSuffix.ReplaceAllString(line, "")
	line = sensitiveFragment.ReplaceAllString(line, "$1$2<redacted>")
	if line == "" {
		return ""
	}
	runes := []rune(line)
	if len(runes) > maxErrorReasonRunes {
		line = string(runes[:maxErrorReasonRunes]) + "..."
	}
	return line
}

func markErrorReasonLogged() bool {
	actionMu.Lock()
	defer actionMu.Unlock()

	task := currentTask
	attempt := currentAttempt
	if strings.TrimSpace(task) == "" {
		return true
	}
	key := streamCaptureKey(task, attempt)
	if errorReasonLogged[key] {
		return false
	}
	errorReasonLogged[key] = true
	return true
}
