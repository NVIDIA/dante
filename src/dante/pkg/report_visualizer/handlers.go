// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/stats"
	"github.com/nvidia/dante/src/dante/tasks"
)

type taskRetrier struct {
	callback func([]string)
	allowed  []string
}

type RetryTasksRequest struct {
	Tasks []string `json:"tasks"`
}

func (s *taskRetrier) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	if s.callback == nil || len(s.allowed) == 0 {
		http.Error(w, "task reruns disabled", http.StatusServiceUnavailable)
		return
	}
	request := RetryTasksRequest{}
	d := json.NewDecoder(http.MaxBytesReader(w, req.Body, 64<<10))
	d.DisallowUnknownFields()
	if err := d.Decode(&request); err != nil {
		http.Error(w, "invalid task request", http.StatusBadRequest)
		return
	}
	var trailing any
	if err := d.Decode(&trailing); err != io.EOF {
		http.Error(w, "invalid trailing request data", http.StatusBadRequest)
		return
	}
	if len(request.Tasks) == 0 || len(request.Tasks) > len(s.allowed) {
		http.Error(w, "invalid task selection", http.StatusBadRequest)
		return
	}
	allowed := map[string]bool{}
	for _, name := range s.allowed {
		allowed[name] = true
	}
	seen := map[string]bool{}
	for _, name := range request.Tasks {
		if !allowed[name] || seen[name] {
			http.Error(w, "task is not allowed", http.StatusBadRequest)
			return
		}
		seen[name] = true
	}

	s.callback(request.Tasks)

	Ok(w, req)
}

type taskReporter struct {
	reportContent   string
	workspaceDir    string
	currentReportID func() string
}

func (t *taskReporter) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if reportID := workspaceReportID(req); reportID != "" {
		if reportID == t.getCurrentReportID() {
			report := t.reportContent
			if report == "" {
				report = log.GetReport()
			}
			if report != "" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				if _, err := w.Write([]byte(report)); err != nil {
					log.Warn(fmt.Sprintf("failed to write current workspace report log to user: %s", err))
				}
				return
			}
		}
		content, err := readWorkspaceReportFile(t.workspaceDir, reportID, "log.json")
		if err != nil {
			if errors.Is(err, os.ErrNotExist) && workspaceReportExists(t.workspaceDir, reportID) {
				content = []byte("{}")
			} else {
				log.Warn(fmt.Sprintf("failed to read workspace report log: %s", err))
				w.WriteHeader(http.StatusNotFound)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, err = w.Write(content)
		if err != nil {
			log.Warn(fmt.Sprintf("failed to write workspace report log to user: %s", err))
		}
		return
	}

	w.WriteHeader(http.StatusOK)
	report := t.reportContent
	if report == "" {
		report = log.GetReport()
	}

	_, err := io.Copy(w, bytes.NewBuffer([]byte(report)))
	if err != nil {
		log.Warn(fmt.Sprintf("failed to write report-file to user: %s", err))
		return
	}
}

type statsReporter struct {
	statsContent    string
	workspaceDir    string
	currentReportID func() string
}

func (t *statsReporter) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if reportID := workspaceReportID(req); reportID != "" {
		if reportID == t.getCurrentReportID() {
			sc := t.statsContent
			if sc == "" {
				var exportErr error
				sc, exportErr = stats.Export(context.Background())
				if exportErr != nil {
					log.Warn(fmt.Sprintf("failed to export live stats for current workspace report; returning archived stats: %s", exportErr))
				}
			}
			if sc != "" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				if _, err := w.Write([]byte(sc)); err != nil {
					log.Warn(fmt.Sprintf("failed to write current workspace report stats to user: %s", err))
				}
				return
			}
		}
		content, err := readWorkspaceReportFile(t.workspaceDir, reportID, "stats.json")
		if err != nil {
			content = []byte("[]")
			if !errors.Is(err, os.ErrNotExist) || !workspaceReportExists(t.workspaceDir, reportID) {
				log.Warn(fmt.Sprintf("failed to read workspace report stats: %s", err))
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, err = w.Write(content)
		if err != nil {
			log.Warn(fmt.Sprintf("failed to write workspace report stats to user: %s", err))
		}
		return
	}

	sc := t.statsContent
	if sc == "" {
		var err error
		sc, err = stats.Export(context.Background())
		if err != nil {
			// The visualizer polls stats.json continuously while workflows are
			// starting, shutting down, or running tasks that may not publish
			// metrics yet. Missing live stats should render as an empty stats
			// view, not as a persistent top-level error banner.
			log.Warn(fmt.Sprintf("failed to export live stats for visualizer; returning empty stats: %s", err))
			sc = "[]"
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, err := io.Copy(w, bytes.NewBuffer([]byte(sc)))
	if err != nil {
		log.Warn(fmt.Sprintf("failed to write sc-file to user: %s", err))
		return
	}
}

func (t *taskReporter) getCurrentReportID() string {
	if t.currentReportID == nil {
		return ""
	}
	return t.currentReportID()
}

func (t *statsReporter) getCurrentReportID() string {
	if t.currentReportID == nil {
		return ""
	}
	return t.currentReportID()
}

type workspaceReportsHandler struct {
	workspaceDir    string
	currentReportID func() string
}

type WorkspaceReport struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	HasLog      bool   `json:"hasLog"`
	HasStats    bool   `json:"hasStats"`
	HasAnalysis bool   `json:"hasAnalysis"`
	Latest      bool   `json:"latest"`
	Current     bool   `json:"current"`
}

func (h *workspaceReportsHandler) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	currentReportID := ""
	if h.currentReportID != nil {
		currentReportID = h.currentReportID()
	}
	reports, err := listWorkspaceReports(h.workspaceDir, currentReportID)
	if err != nil {
		log.Warn(fmt.Sprintf("failed to list workspace reports: %s", err))
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(reports); err != nil {
		log.Warn(fmt.Sprintf("failed to write workspace reports to user: %s", err))
	}
}

type workspaceReportArtifactHandler struct {
	workspaceDir string
}

func (h *workspaceReportArtifactHandler) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	reportID := workspaceReportID(req)
	artifactPath := strings.TrimSpace(req.URL.Query().Get("path"))
	content, contentType, err := readWorkspaceReportAnalysisArtifact(h.workspaceDir, reportID, artifactPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		log.Warn(fmt.Sprintf("failed to read workspace report artifact: %s", err))
		w.WriteHeader(http.StatusNotAcceptable)
		return
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if strings.EqualFold(filepath.Ext(artifactPath), ".html") {
		w.Header().Set(
			"Content-Security-Policy",
			"default-src 'none'; img-src data: blob:; style-src 'unsafe-inline'; font-src data:; connect-src 'none'; form-action 'none'; frame-ancestors 'self'; base-uri 'none'",
		)
	}
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(content); err != nil {
		log.Warn(fmt.Sprintf("failed to write workspace report artifact to user: %s", err))
	}
}

type ClientConfig struct {
	Theme string `json:"theme"`
}

type configReporter struct {
	config ClientConfig
}

func (t *configReporter) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(t.config); err != nil {
		log.Warn(fmt.Sprintf("failed to write visualizer config to user: %s", err))
	}
}

func normalizeTheme(theme string) string {
	switch theme {
	case "dark":
		return "dark"
	default:
		return "light"
	}
}

func workspaceReportID(req *http.Request) string {
	q := req.URL.Query()
	if value := strings.TrimSpace(q.Get("workspace_report")); value != "" {
		return value
	}
	return strings.TrimSpace(q.Get("report"))
}

func listWorkspaceReports(workspaceDir, currentReportID string) ([]WorkspaceReport, error) {
	workspaceDir = strings.TrimSpace(workspaceDir)
	if workspaceDir == "" {
		return []WorkspaceReport{}, nil
	}

	reportsDir := filepath.Join(workspaceDir, "reports")
	entries, err := os.ReadDir(reportsDir)
	if errors.Is(err, os.ErrNotExist) {
		return []WorkspaceReport{}, nil
	}
	if err != nil {
		return nil, err
	}

	reports := []WorkspaceReport{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		id := entry.Name()
		if !isSafeReportID(id) {
			continue
		}
		engineDir := filepath.Join(reportsDir, id, "engine")
		analysisDir := filepath.Join(reportsDir, id, "analysis")

		hasLog := fileExists(filepath.Join(engineDir, "log.json"))
		hasStats := fileExists(filepath.Join(engineDir, "stats.json"))
		hasAnalysis := fileExists(filepath.Join(analysisDir, "manifest.json"))

		reports = append(reports, WorkspaceReport{
			ID:          id,
			Label:       id,
			HasLog:      hasLog,
			HasStats:    hasStats,
			HasAnalysis: hasAnalysis,
			Current:     id == currentReportID,
		})
	}

	sort.SliceStable(reports, func(i, j int) bool {
		left, leftOK := workspaceReportTimestamp(reports[i].ID)
		right, rightOK := workspaceReportTimestamp(reports[j].ID)
		if leftOK && rightOK && !left.Equal(right) {
			return left.After(right)
		}
		if leftOK != rightOK {
			return leftOK
		}
		return reports[i].ID > reports[j].ID
	})
	if len(reports) > 0 {
		reports[0].Latest = true
	}
	return reports, nil
}

func workspaceReportTimestamp(reportID string) (time.Time, bool) {
	const timestampLength = len("2006-01-02_15-04-05")
	if len(reportID) < timestampLength {
		return time.Time{}, false
	}
	timestamp, err := time.ParseInLocation(tasks.ReportDirTimeFormat, reportID[:timestampLength], time.Local)
	if err != nil {
		return time.Time{}, false
	}
	return timestamp, true
}

func readWorkspaceReportFile(workspaceDir, reportID, filename string) ([]byte, error) {
	workspaceDir = strings.TrimSpace(workspaceDir)
	if workspaceDir == "" {
		return nil, fmt.Errorf("workspace directory is not configured")
	}
	if !isSafeReportID(reportID) {
		return nil, fmt.Errorf("invalid workspace report id %q", reportID)
	}
	if filename != "log.json" && filename != "stats.json" {
		return nil, fmt.Errorf("unsupported report file %q", filename)
	}

	return os.ReadFile(filepath.Join(workspaceDir, "reports", reportID, "engine", filename))
}

func readWorkspaceReportAnalysisArtifact(workspaceDir, reportID, artifactPath string) ([]byte, string, error) {
	workspaceDir = strings.TrimSpace(workspaceDir)
	if workspaceDir == "" {
		return nil, "", fmt.Errorf("workspace directory is not configured")
	}
	if !isSafeReportID(reportID) {
		return nil, "", fmt.Errorf("invalid workspace report id %q", reportID)
	}

	normalizedPath, err := normalizeAnalysisArtifactPath(artifactPath)
	if err != nil {
		return nil, "", err
	}
	contentType, err := analysisArtifactContentType(normalizedPath)
	if err != nil {
		return nil, "", err
	}

	reportRoot := filepath.Join(workspaceDir, "reports", reportID)
	analysisRoot := filepath.Join(reportRoot, "analysis")
	artifactFile := filepath.Join(reportRoot, filepath.FromSlash(normalizedPath))
	resolvedAnalysisRoot, err := filepath.EvalSymlinks(analysisRoot)
	if err != nil {
		return nil, "", err
	}
	resolvedArtifactFile, err := filepath.EvalSymlinks(artifactFile)
	if err != nil {
		return nil, "", err
	}
	relativePath, err := filepath.Rel(resolvedAnalysisRoot, resolvedArtifactFile)
	if err != nil {
		return nil, "", err
	}
	relativePath = filepath.ToSlash(relativePath)
	if relativePath == ".." || strings.HasPrefix(relativePath, "../") || filepath.IsAbs(relativePath) {
		return nil, "", fmt.Errorf("analysis artifact resolves outside analysis directory: %q", artifactPath)
	}

	content, err := os.ReadFile(resolvedArtifactFile)
	if err != nil {
		return nil, "", err
	}
	return content, contentType, nil
}

func normalizeAnalysisArtifactPath(artifactPath string) (string, error) {
	artifactPath = strings.TrimSpace(artifactPath)
	if artifactPath == "" {
		return "", fmt.Errorf("artifact path is required")
	}
	if filepath.IsAbs(artifactPath) || strings.Contains(artifactPath, `\`) {
		return "", fmt.Errorf("invalid analysis artifact path %q", artifactPath)
	}

	cleaned := filepath.ToSlash(filepath.Clean(filepath.FromSlash(artifactPath)))
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("invalid analysis artifact path %q", artifactPath)
	}
	if cleaned != artifactPath {
		return "", fmt.Errorf("invalid analysis artifact path %q", artifactPath)
	}
	if !strings.HasPrefix(cleaned, "analysis/") {
		return "", fmt.Errorf("analysis artifact path must be under analysis/: %q", artifactPath)
	}
	return cleaned, nil
}

func analysisArtifactContentType(artifactPath string) (string, error) {
	switch strings.ToLower(filepath.Ext(artifactPath)) {
	case ".html":
		return "text/html; charset=utf-8", nil
	case ".json":
		return "application/json", nil
	case ".md", ".txt":
		return "text/plain; charset=utf-8", nil
	default:
		return "", fmt.Errorf("unsupported analysis artifact extension %q", filepath.Ext(artifactPath))
	}
}

func isSafeReportID(reportID string) bool {
	reportID = strings.TrimSpace(reportID)
	if reportID == "" {
		return false
	}
	if reportID == "." || reportID == ".." || reportID == ".dante-private" {
		return false
	}
	if filepath.Clean(reportID) != reportID {
		return false
	}
	return reportID == filepath.Base(reportID) && !strings.Contains(reportID, "/") && !strings.Contains(reportID, `\`)
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func workspaceReportExists(workspaceDir, reportID string) bool {
	info, err := os.Stat(filepath.Join(workspaceDir, "reports", reportID))
	return err == nil && info.IsDir()
}

func currentWorkspaceReportID(workspaceDir, currentReportDir string) string {
	workspaceDir = strings.TrimSpace(workspaceDir)
	currentReportDir = strings.TrimSpace(currentReportDir)
	if workspaceDir == "" || currentReportDir == "" {
		return ""
	}

	reportsDir := filepath.Join(filepath.Clean(workspaceDir), "reports")
	relativeReportDir, err := filepath.Rel(reportsDir, filepath.Clean(currentReportDir))
	if err != nil {
		return ""
	}

	relativeReportDir = filepath.ToSlash(relativeReportDir)
	if relativeReportDir == "." || relativeReportDir == ".." || strings.HasPrefix(relativeReportDir, "../") {
		return ""
	}
	parts := strings.Split(relativeReportDir, "/")
	if len(parts) == 0 {
		return ""
	}
	if !isSafeReportID(parts[0]) {
		return ""
	}
	return parts[0]
}
