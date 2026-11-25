// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	danteLog "github.com/nvidia/dante/src/dante/pkg/log"
	"gotest.tools/v3/assert"
)

func TestRerunTaskCall(t *testing.T) {
	res := make(chan []string, 1)
	allowed := []string{uuid.NewString(), uuid.NewString()}
	s, err := NewServer(Config{
		AllowedRetryTasks: allowed,
		RunTasksCallback: func(ss []string) {
			res <- ss
		},
	})
	assert.NilError(t, err)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	assert.NilError(t, err)

	testHost := listener.Addr().String()
	go func() {
		defer listener.Close()
		s.server.Serve(listener)
	}()
	defer s.server.Close()

	req := RetryTasksRequest{
		Tasks: allowed,
	}
	body, err := json.Marshal(req)
	assert.NilError(t, err)

	t.Log("Posting task list...")
	resp, err := http.Post(fmt.Sprintf("http://%s/api/tasks/retry", testHost), "application/json", bytes.NewBuffer(body))
	assert.NilError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, resp.StatusCode, http.StatusOK)
	out := <-res
	assert.DeepEqual(t, out, req.Tasks)
}

func TestVisualizerConfigUsesConfiguredTheme(t *testing.T) {
	s, err := NewServer(Config{Theme: "dark"})
	assert.NilError(t, err)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	assert.NilError(t, err)

	testHost := listener.Addr().String()
	go func() {
		defer listener.Close()
		s.server.Serve(listener)
	}()
	defer s.server.Close()

	resp, err := http.Get(fmt.Sprintf("http://%s/visualizer-config.json", testHost))
	assert.NilError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, resp.StatusCode, http.StatusOK)

	config := ClientConfig{}
	err = json.NewDecoder(resp.Body).Decode(&config)
	assert.NilError(t, err)
	assert.Equal(t, config.Theme, "dark")
}

func TestVisualizerConfigDefaultsToLightTheme(t *testing.T) {
	s, err := NewServer(Config{Theme: "invalid"})
	assert.NilError(t, err)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	assert.NilError(t, err)

	testHost := listener.Addr().String()
	go func() {
		defer listener.Close()
		s.server.Serve(listener)
	}()
	defer s.server.Close()

	resp, err := http.Get(fmt.Sprintf("http://%s/visualizer-config.json", testHost))
	assert.NilError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, resp.StatusCode, http.StatusOK)

	config := ClientConfig{}
	err = json.NewDecoder(resp.Body).Decode(&config)
	assert.NilError(t, err)
	assert.Equal(t, config.Theme, "light")
}

func TestWorkspaceReportsEndpointListsNewestFirst(t *testing.T) {
	workspaceDir := t.TempDir()
	emptyReportID := "2026-05-22_03-14-41-empty"
	err := os.MkdirAll(filepath.Join(workspaceDir, "reports", emptyReportID), 0755)
	assert.NilError(t, err)
	writeWorkspaceReportFile(t, workspaceDir, "2026-05-21_22-27-45-old", "log.json", `{"old":{}}`)
	writeWorkspaceReportFile(t, workspaceDir, "2026-05-21_23-42-32-new", "log.json", `{"new":{}}`)
	writeWorkspaceReportFile(t, workspaceDir, "2026-05-21_23-42-32-new", "stats.json", `[]`)
	writeWorkspaceReportAnalysisFile(t, workspaceDir, "2026-05-21_23-42-32-new", "manifest.json", `{"title":"Analysis"}`)

	s, err := NewServer(Config{WorkspaceDir: workspaceDir})
	assert.NilError(t, err)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	assert.NilError(t, err)

	testHost := listener.Addr().String()
	go func() {
		defer listener.Close()
		s.server.Serve(listener)
	}()
	defer s.server.Close()

	resp, err := http.Get(fmt.Sprintf("http://%s/api/workspace-reports", testHost))
	assert.NilError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, resp.StatusCode, http.StatusOK)

	var reports []WorkspaceReport
	err = json.NewDecoder(resp.Body).Decode(&reports)
	assert.NilError(t, err)
	assert.Equal(t, len(reports), 3)
	assert.Equal(t, reports[0].ID, emptyReportID)
	assert.Equal(t, reports[0].Latest, true)
	assert.Equal(t, reports[0].Current, false)
	assert.Equal(t, reports[0].HasLog, false)
	assert.Equal(t, reports[0].HasStats, false)
	assert.Equal(t, reports[0].HasAnalysis, false)
	assert.Equal(t, reports[1].ID, "2026-05-21_23-42-32-new")
	assert.Equal(t, reports[1].Latest, false)
	assert.Equal(t, reports[1].HasLog, true)
	assert.Equal(t, reports[1].HasStats, true)
	assert.Equal(t, reports[1].HasAnalysis, true)
	assert.Equal(t, reports[2].ID, "2026-05-21_22-27-45-old")
	assert.Equal(t, reports[2].Latest, false)
	assert.Equal(t, reports[2].HasAnalysis, false)
}

func TestWorkspaceReportsEndpointMarksStaticReportAsLatest(t *testing.T) {
	workspaceDir := t.TempDir()
	selectedReportID := "2026-05-21_23-42-32-selected"
	newerReportID := "2026-05-22_03-14-41-visualizer"
	writeWorkspaceReportFile(t, workspaceDir, selectedReportID, "log.json", `{"selected":{}}`)
	writeWorkspaceReportFile(t, workspaceDir, selectedReportID, "stats.json", `[]`)
	writeWorkspaceReportAnalysisFile(t, workspaceDir, selectedReportID, "manifest.json", `{"title":"Analysis"}`)
	writeWorkspaceReportFile(t, workspaceDir, newerReportID, "log.json", `{"visualizer":{}}`)

	s, err := NewServer(Config{
		WorkspaceDir: workspaceDir,
		ReportFile: filepath.Join(
			workspaceDir,
			"reports",
			selectedReportID,
			"engine",
			"log.json",
		),
	})
	assert.NilError(t, err)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	assert.NilError(t, err)
	testHost := listener.Addr().String()
	go func() {
		defer listener.Close()
		s.server.Serve(listener)
	}()
	defer s.server.Close()

	resp, err := http.Get(fmt.Sprintf("http://%s/api/workspace-reports", testHost))
	assert.NilError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, resp.StatusCode, http.StatusOK)

	var reports []WorkspaceReport
	err = json.NewDecoder(resp.Body).Decode(&reports)
	assert.NilError(t, err)
	assert.Equal(t, len(reports), 2)
	assert.Equal(t, reports[0].ID, newerReportID)
	assert.Equal(t, reports[0].Latest, true)
	assert.Equal(t, reports[0].Current, false)
	assert.Equal(t, reports[1].ID, selectedReportID)
	assert.Equal(t, reports[1].Latest, false)
	assert.Equal(t, reports[1].Current, true)
}

func TestListWorkspaceReportsSortsCanonicalTimestampsAheadOfNames(t *testing.T) {
	workspaceDir := t.TempDir()
	writeWorkspaceReportFile(t, workspaceDir, "0000-arm64-regenerate-2026-07-30_15-54-35-old", "log.json", `{}`)
	writeWorkspaceReportFile(t, workspaceDir, "2026-07-30_15-54-34-canonical", "log.json", `{}`)
	writeWorkspaceReportFile(t, workspaceDir, "2026-07-30_15-54-35-canonical", "log.json", `{}`)

	reports, err := listWorkspaceReports(workspaceDir, "")
	assert.NilError(t, err)
	assert.Equal(t, len(reports), 3)
	assert.Equal(t, reports[0].ID, "2026-07-30_15-54-35-canonical")
	assert.Equal(t, reports[1].ID, "2026-07-30_15-54-34-canonical")
	assert.Equal(t, reports[2].ID, "0000-arm64-regenerate-2026-07-30_15-54-35-old")
	assert.Equal(t, reports[0].Latest, true)
}

func TestWorkspaceReportSelectionLoadsLogAndStats(t *testing.T) {
	workspaceDir := t.TempDir()
	reportID := "2026-05-21_23-42-32-selected"
	writeWorkspaceReportFile(t, workspaceDir, reportID, "log.json", `{"deploy-nim":{"started_at":"now"}}`)
	writeWorkspaceReportFile(t, workspaceDir, reportID, "stats.json", `[{"name":"metric"}]`)

	s, err := NewServer(Config{WorkspaceDir: workspaceDir})
	assert.NilError(t, err)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	assert.NilError(t, err)

	testHost := listener.Addr().String()
	go func() {
		defer listener.Close()
		s.server.Serve(listener)
	}()
	defer s.server.Close()

	logResp, err := http.Get(fmt.Sprintf("http://%s/task-report.json?workspace_report=%s", testHost, reportID))
	assert.NilError(t, err)
	defer logResp.Body.Close()
	assert.Equal(t, logResp.StatusCode, http.StatusOK)
	logBody, err := io.ReadAll(logResp.Body)
	assert.NilError(t, err)
	assert.Assert(t, bytes.Contains(logBody, []byte("deploy-nim")))

	statsResp, err := http.Get(fmt.Sprintf("http://%s/stats.json?workspace_report=%s", testHost, reportID))
	assert.NilError(t, err)
	defer statsResp.Body.Close()
	assert.Equal(t, statsResp.StatusCode, http.StatusOK)
	statsBody, err := io.ReadAll(statsResp.Body)
	assert.NilError(t, err)
	assert.Assert(t, bytes.Contains(statsBody, []byte("metric")))
}

func TestWorkspaceReportSelectionReturnsEmptyContentBeforeFilesExist(t *testing.T) {
	workspaceDir := t.TempDir()
	reportID := "2026-05-22_03-14-41-empty"
	err := os.MkdirAll(filepath.Join(workspaceDir, "reports", reportID), 0755)
	assert.NilError(t, err)

	s, err := NewServer(Config{WorkspaceDir: workspaceDir})
	assert.NilError(t, err)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	assert.NilError(t, err)

	testHost := listener.Addr().String()
	go func() {
		defer listener.Close()
		s.server.Serve(listener)
	}()
	defer s.server.Close()

	logResp, err := http.Get(fmt.Sprintf("http://%s/task-report.json?workspace_report=%s", testHost, reportID))
	assert.NilError(t, err)
	defer logResp.Body.Close()
	assert.Equal(t, logResp.StatusCode, http.StatusOK)
	logBody, err := io.ReadAll(logResp.Body)
	assert.NilError(t, err)
	assert.Equal(t, string(logBody), "{}")

	statsResp, err := http.Get(fmt.Sprintf("http://%s/stats.json?workspace_report=%s", testHost, reportID))
	assert.NilError(t, err)
	defer statsResp.Body.Close()
	assert.Equal(t, statsResp.StatusCode, http.StatusOK)
	statsBody, err := io.ReadAll(statsResp.Body)
	assert.NilError(t, err)
	assert.Equal(t, string(statsBody), "[]")
}

func TestCurrentWorkspaceReportSelectionUsesLiveReportBeforeArchiveExists(t *testing.T) {
	workspaceDir := t.TempDir()
	reportID := "2026-05-22_03-14-41-current"
	currentReportDir := filepath.Join(workspaceDir, "reports", reportID, "engine")
	err := os.MkdirAll(filepath.Join(workspaceDir, "reports", reportID), 0755)
	assert.NilError(t, err)

	danteLog.SetTaskContext("current-live-report", 0)
	danteLog.Info("visualizer current run marker")

	s, err := NewServer(Config{
		UseLiveReport:    true,
		WorkspaceDir:     workspaceDir,
		CurrentReportDir: currentReportDir,
	})
	assert.NilError(t, err)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	assert.NilError(t, err)

	testHost := listener.Addr().String()
	go func() {
		defer listener.Close()
		s.server.Serve(listener)
	}()
	defer s.server.Close()

	logResp, err := http.Get(fmt.Sprintf("http://%s/task-report.json?workspace_report=%s", testHost, reportID))
	assert.NilError(t, err)
	defer logResp.Body.Close()
	assert.Equal(t, logResp.StatusCode, http.StatusOK)
	logBody, err := io.ReadAll(logResp.Body)
	assert.NilError(t, err)
	assert.Assert(t, bytes.Contains(logBody, []byte("current-live-report")))
	assert.Assert(t, bytes.Contains(logBody, []byte("visualizer current run marker")))
}

func TestCurrentWorkspaceReportSelectionUsesBufferedContentBeforeArchiveExists(t *testing.T) {
	workspaceDir := t.TempDir()
	reportID := "2026-05-22_03-14-41-current"
	err := os.MkdirAll(filepath.Join(workspaceDir, "reports", reportID), 0755)
	assert.NilError(t, err)

	req := httptest.NewRequest(http.MethodGet, "/task-report.json?workspace_report="+reportID, nil)
	logResp := httptest.NewRecorder()
	(&taskReporter{
		reportContent:   `{"buffered-log":true}`,
		workspaceDir:    workspaceDir,
		currentReportID: func() string { return reportID },
	}).ServeHTTP(logResp, req)
	assert.Equal(t, logResp.Code, http.StatusOK)
	assert.Equal(t, logResp.Body.String(), `{"buffered-log":true}`)

	statsResp := httptest.NewRecorder()
	(&statsReporter{
		statsContent:    `[{"name":"buffered_metric"}]`,
		workspaceDir:    workspaceDir,
		currentReportID: func() string { return reportID },
	}).ServeHTTP(statsResp, req)
	assert.Equal(t, statsResp.Code, http.StatusOK)
	assert.Equal(t, statsResp.Body.String(), `[{"name":"buffered_metric"}]`)
}

func TestCurrentWorkspaceReportSelectionPrefersLiveContentOverExistingArchive(t *testing.T) {
	workspaceDir := t.TempDir()
	reportID := "2026-05-22_03-14-41-resumed"
	writeWorkspaceReportFile(t, workspaceDir, reportID, "log.json", `{"archived-log":true}`)
	writeWorkspaceReportFile(t, workspaceDir, reportID, "stats.json", `[{"name":"archived_metric"}]`)

	req := httptest.NewRequest(http.MethodGet, "/task-report.json?workspace_report="+reportID, nil)
	logResp := httptest.NewRecorder()
	(&taskReporter{
		reportContent:   `{"live-log":true}`,
		workspaceDir:    workspaceDir,
		currentReportID: func() string { return reportID },
	}).ServeHTTP(logResp, req)
	assert.Equal(t, logResp.Code, http.StatusOK)
	assert.Equal(t, logResp.Body.String(), `{"live-log":true}`)

	statsResp := httptest.NewRecorder()
	(&statsReporter{
		statsContent:    `[{"name":"live_metric"}]`,
		workspaceDir:    workspaceDir,
		currentReportID: func() string { return reportID },
	}).ServeHTTP(statsResp, req)
	assert.Equal(t, statsResp.Code, http.StatusOK)
	assert.Equal(t, statsResp.Body.String(), `[{"name":"live_metric"}]`)
}

func TestCurrentWorkspaceReportProviderCanChangeAfterServerStarts(t *testing.T) {
	workspaceDir := t.TempDir()
	currentReportDir := ""

	s, err := NewServer(Config{
		UseLiveReport: true,
		WorkspaceDir:  workspaceDir,
		CurrentReportDirProvider: func() string {
			return currentReportDir
		},
	})
	assert.NilError(t, err)

	reportID := "2026-05-22_03-14-41-current"
	currentReportDir = filepath.Join(workspaceDir, "reports", reportID, "engine")
	err = os.MkdirAll(filepath.Join(workspaceDir, "reports", reportID), 0755)
	assert.NilError(t, err)

	danteLog.SetTaskContext("provider-live-report", 0)
	danteLog.Info("visualizer provider marker")

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	assert.NilError(t, err)

	testHost := listener.Addr().String()
	go func() {
		defer listener.Close()
		s.server.Serve(listener)
	}()
	defer s.server.Close()

	logResp, err := http.Get(fmt.Sprintf("http://%s/task-report.json?workspace_report=%s", testHost, reportID))
	assert.NilError(t, err)
	defer logResp.Body.Close()
	assert.Equal(t, logResp.StatusCode, http.StatusOK)
	logBody, err := io.ReadAll(logResp.Body)
	assert.NilError(t, err)
	assert.Assert(t, bytes.Contains(logBody, []byte("provider-live-report")))
	assert.Assert(t, bytes.Contains(logBody, []byte("visualizer provider marker")))
}

func TestIsSafeReportIDRejectsTraversal(t *testing.T) {
	for _, reportID := range []string{"", ".", "..", "../outside", "nested/report", `nested\report`, "report/.."} {
		assert.Assert(t, !isSafeReportID(reportID), reportID)
	}
	assert.Assert(t, isSafeReportID("2026-05-22_03-14-41-current"))
}

func TestWorkspaceReportArtifactEndpointServesAnalysisFiles(t *testing.T) {
	workspaceDir := t.TempDir()
	reportID := "2026-05-22_03-14-41-analysis"
	writeWorkspaceReportAnalysisFile(t, workspaceDir, reportID, "manifest.json", `{"title":"Perf Summary","html":"perf-summary.html"}`)
	writeWorkspaceReportAnalysisFile(t, workspaceDir, reportID, "perf-summary.html", `<html><body>Perf Summary</body></html>`)

	s, err := NewServer(Config{WorkspaceDir: workspaceDir})
	assert.NilError(t, err)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	assert.NilError(t, err)

	testHost := listener.Addr().String()
	go func() {
		defer listener.Close()
		s.server.Serve(listener)
	}()
	defer s.server.Close()

	resp, err := http.Get(fmt.Sprintf(
		"http://%s/api/workspace-reports/artifact?workspace_report=%s&path=%s",
		testHost,
		reportID,
		url.QueryEscape("analysis/perf-summary.html"),
	))
	assert.NilError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, resp.StatusCode, http.StatusOK)
	assert.Equal(t, resp.Header.Get("Content-Type"), "text/html; charset=utf-8")
	assert.Assert(t, resp.Header.Get("Content-Security-Policy") != "")
	body, err := io.ReadAll(resp.Body)
	assert.NilError(t, err)
	assert.Assert(t, bytes.Contains(body, []byte("Perf Summary")))
}

func TestWorkspaceReportArtifactEndpointRejectsUnsafePaths(t *testing.T) {
	workspaceDir := t.TempDir()
	reportID := "2026-05-22_03-14-41-analysis"
	writeWorkspaceReportAnalysisFile(t, workspaceDir, reportID, "manifest.json", `{"title":"Perf Summary"}`)
	writeWorkspaceReportAnalysisFile(t, workspaceDir, reportID, "script.js", `alert("no")`)

	tests := []string{
		"",
		"/absolute.html",
		"../engine/log.json",
		"analysis/../engine/log.json",
		`analysis\perf-summary.html`,
		"engine/log.json",
		"analysis/script.js",
	}
	for _, artifactPath := range tests {
		req := httptest.NewRequest(
			http.MethodGet,
			"/api/workspace-reports/artifact?workspace_report="+reportID+"&path="+url.QueryEscape(artifactPath),
			nil,
		)
		resp := httptest.NewRecorder()

		(&workspaceReportArtifactHandler{workspaceDir: workspaceDir}).ServeHTTP(resp, req)

		assert.Equal(t, resp.Code, http.StatusNotAcceptable, artifactPath)
	}
}

func TestWorkspaceReportArtifactEndpointRejectsSymlinkEscape(t *testing.T) {
	workspaceDir := t.TempDir()
	reportID := "2026-05-22_03-14-41-analysis"
	writeWorkspaceReportAnalysisFile(t, workspaceDir, reportID, "manifest.json", `{"title":"Perf Summary"}`)
	outsidePath := filepath.Join(workspaceDir, "secret.html")
	err := os.WriteFile(outsidePath, []byte("secret"), 0644)
	assert.NilError(t, err)
	linkPath := filepath.Join(workspaceDir, "reports", reportID, "analysis", "escape.html")
	if err := os.Symlink(outsidePath, linkPath); err != nil {
		t.Skipf("symlink creation is unavailable: %s", err)
	}

	req := httptest.NewRequest(
		http.MethodGet,
		"/api/workspace-reports/artifact?workspace_report="+reportID+"&path="+url.QueryEscape("analysis/escape.html"),
		nil,
	)
	resp := httptest.NewRecorder()

	(&workspaceReportArtifactHandler{workspaceDir: workspaceDir}).ServeHTTP(resp, req)

	assert.Equal(t, resp.Code, http.StatusNotAcceptable)
}

func writeWorkspaceReportFile(t *testing.T, workspaceDir, reportID, filename, content string) {
	t.Helper()
	engineDir := filepath.Join(workspaceDir, "reports", reportID, "engine")
	err := os.MkdirAll(engineDir, 0755)
	assert.NilError(t, err)
	err = os.WriteFile(filepath.Join(engineDir, filename), []byte(content), 0644)
	assert.NilError(t, err)
}

func writeWorkspaceReportAnalysisFile(t *testing.T, workspaceDir, reportID, filename, content string) {
	t.Helper()
	analysisDir := filepath.Join(workspaceDir, "reports", reportID, "analysis")
	err := os.MkdirAll(analysisDir, 0755)
	assert.NilError(t, err)
	err = os.WriteFile(filepath.Join(analysisDir, filename), []byte(content), 0644)
	assert.NilError(t, err)
}
