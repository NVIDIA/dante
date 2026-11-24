// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package report_visualizer provides a web-based interface for visualizing Dante execution reports.
// It serves an embedded web application for interactive report analysis.
package report_visualizer

import (
	"embed"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"

	"github.com/nvidia/dante/src/dante/pkg/dantai"
	"github.com/nvidia/dante/src/dante/pkg/dsx/managed_vm"
	simvisualizer "github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/visualizer"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
)

//go:embed build/*
var content embed.FS

type staticHandler struct {
	rootDir string
}

func (s *staticHandler) resolvePath(reqPath string) string {
	p := reqPath

	// Serve directory-style URLs like /docs/Tasks/deploy-k8s/ as index.html,
	// matching how MkDocs emits files.
	if p == "/" || p == "" || filepath.Ext(p) == "" {
		p = filepath.Join(p, "index.html")
	}

	return filepath.Clean(filepath.Join("build", s.rootDir, p))
}

func (s *staticHandler) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	p := s.resolvePath(req.URL.Path)

	f, err := content.Open(p)
	if errors.Is(err, os.ErrNotExist) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if err != nil {
		log.Warn(fmt.Sprintf("failed to read embedded file: %s", err))
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	defer f.Close()

	ext := filepath.Ext(p)
	ct := "text/plain"
	switch ext {
	case ".js":
		ct = "text/javascript"
	case ".html":
		ct = "text/html"
	case ".css":
		ct = "text/css"
	case ".ttf":
		ct = "font/ttf"
	}
	w.Header().Add("Content-Type", ct)

	w.WriteHeader(http.StatusOK)
	_, err = io.Copy(w, f)
	if err != nil {
		log.Warn(fmt.Sprintf("failed to write file to user: %s", err))
		return
	}
}

type Config struct {
	ManagedVMs managed_vm.Config

	Host string `helptext:"Host address to bind the server to"`
	Port int    `helptext:"Port number to listen on"`

	WorkspaceDir             string        `helptext:"Workspace directory used to discover archived run reports"`
	CurrentReportDir         string        `helptext:"Current run report directory used to pair a pending report folder with live logs"`
	CurrentReportDirProvider func() string `helptext:"Returns the current run report directory while workflows are running"`
	ReportFile               string        `helptext:"Path to static report file (if not using live report)"`
	StatsFile                string        `helptext:"Path to static stats file (if not using live stats)"`
	Theme                    string        `helptext:"Initial visualizer theme. Valid values are 'light' and 'dark'"`

	OpenClawProxy   tasks.VisualizerOpenClawProxyConfig `helptext:"OpenClaw dashboard reverse proxy configuration"`
	HermesProxy     tasks.VisualizerHermesProxyConfig   `helptext:"NemoHermes dashboard reverse proxy configuration"`
	OpenAPIProxy    tasks.VisualizerHTTPProxyConfig     `helptext:"NICo OpenAPI Swagger UI reverse proxy configuration"`
	NICoUI          tasks.VisualizerNICoUIConfig        `helptext:"Embedded NICo UI configuration"`
	NICoK8sProxy    tasks.VisualizerHTTPProxyConfig     `helptext:"NICo Kubernetes status reverse proxy configuration"`
	NICoRESTProxy   tasks.VisualizerHTTPProxyConfig     `helptext:"NICo REST API reverse proxy configuration"`
	TemporalProxy   tasks.VisualizerHTTPProxyConfig     `helptext:"NICo Temporal UI reverse proxy configuration"`
	KeycloakProxy   tasks.VisualizerHTTPProxyConfig     `helptext:"NICo Keycloak reverse proxy configuration"`
	StratumSIMProxy tasks.VisualizerHTTPProxyConfig     `helptext:"StratumSIM API reverse proxy configuration"`

	UseLiveReport bool `helptext:"Use live report data from running DANTE instance"`

	AllowedRetryTasks []string       `helptext:"Trusted configured task names allowed for browser reruns; empty disables reruns"`
	RunTasksCallback  func([]string) `helptext:"Callback function to retry tasks"`

	// DantAI configuration for MCP/AI integration
	DantAI DantAIConfig `helptext:"DantAI configuration for MCP integration"`
}

// DantAIConfig controls DantAI MCP server integration
type DantAIConfig struct {
	Enabled      bool                `helptext:"Enable DantAI MCP server"`
	ClientConfig *tasks.ClientConfig `helptext:"Client configuration to expose via MCP (optional)"`
}

type Server struct {
	conf   Config
	server *http.Server
}

func NewServer(conf Config) (Server, error) {
	if conf.Host == "" {
		conf.Host = "127.0.0.1"
	}
	if err := validateVisualizerEndpoints(conf); err != nil {
		return Server{}, err
	}

	m := http.NewServeMux()
	s := &staticHandler{}

	reportContent, err := s.getReportContent(conf)
	if err != nil {
		return Server{}, err
	}
	statsContent, err := s.getStatsContent(conf)
	if err != nil {
		return Server{}, err
	}
	currentReportDirProvider := conf.CurrentReportDirProvider
	if currentReportDirProvider == nil {
		currentReportDir := conf.CurrentReportDir
		currentReportDirProvider = func() string {
			return currentReportDir
		}
	}
	staticReportID := currentWorkspaceReportID(conf.WorkspaceDir, filepath.Dir(conf.ReportFile))
	currentReportID := func() string {
		if staticReportID != "" {
			return staticReportID
		}
		return currentWorkspaceReportID(conf.WorkspaceDir, currentReportDirProvider())
	}

	m.Handle("/", s)
	m.Handle("/task-report.json", &taskReporter{
		reportContent:   reportContent,
		workspaceDir:    conf.WorkspaceDir,
		currentReportID: currentReportID,
	})
	m.Handle("/stats.json", &statsReporter{
		statsContent:    statsContent,
		workspaceDir:    conf.WorkspaceDir,
		currentReportID: currentReportID,
	})
	openClawProxy := NormalizeOpenClawProxyConfig(conf.OpenClawProxy)
	if openClawProxy.Enabled == nil || *openClawProxy.Enabled {
		registerOpenClawProxyHandlers(m, openClawProxy)
	}
	hermesProxy := NormalizeHermesProxyConfig(conf.HermesProxy)
	hermesProxyEnabled := hermesProxy.Enabled == nil || *hermesProxy.Enabled
	if hermesProxyEnabled {
		registerHermesProxyHandlers(m, hermesProxy)
	}
	openAPIProxy := NormalizeOpenAPIProxyConfig(conf.OpenAPIProxy)
	if openAPIProxy.Enabled != nil && *openAPIProxy.Enabled {
		registerHTTPProxyHandler(m, openAPIProxy, "NICo OpenAPI")
	}
	if err := registerManagedVMs(m, conf); err != nil {
		return Server{}, err
	}
	nicoUI := NormalizeNICoUIConfig(conf.NICoUI)
	if nicoUI.PreparedFilesRoot == "" {
		nicoUI.PreparedFilesRoot = conf.WorkspaceDir
	}
	nicoK8sProxy := NormalizeNICoKubernetesProxyConfig(conf.NICoK8sProxy)
	nicoRESTProxy := NormalizeNICoRESTProxyConfig(conf.NICoRESTProxy)
	keycloakProxy := NormalizeKeycloakProxyConfig(conf.KeycloakProxy)
	developmentTokens, err := newKeycloakDevelopmentTokenProvider(nicoUI.DevelopmentAuth, keycloakProxy)
	if err != nil {
		return Server{}, err
	}
	if nicoUI.Enabled != nil && *nicoUI.Enabled {
		if err := validateNICoUIConfig(nicoUI); err != nil {
			return Server{}, err
		}
		if nicoUI.DataMode != "mock" && (nicoRESTProxy.Enabled == nil || !*nicoRESTProxy.Enabled) {
			return Server{}, fmt.Errorf("embedded NICo UI live mode requires the NICo REST proxy")
		}
		if nicoUI.KubernetesStatus != nil && *nicoUI.KubernetesStatus && (nicoK8sProxy.Enabled == nil || !*nicoK8sProxy.Enabled) {
			return Server{}, fmt.Errorf("embedded NICo UI Kubernetes status requires the NICo Kubernetes proxy")
		}
		registerNICoUIHandlers(m, nicoUI, conf.Host)
	}
	if nicoUI.InstanceTerminal.Enabled != nil && *nicoUI.InstanceTerminal.Enabled && (nicoRESTProxy.Enabled == nil || !*nicoRESTProxy.Enabled) {
		return Server{}, fmt.Errorf("DANTE instance SSH requires the NICo REST proxy")
	}
	if err := registerInstanceTerminal(m, conf); err != nil {
		return Server{}, err
	}
	if nicoK8sProxy.Enabled != nil && *nicoK8sProxy.Enabled {
		registerNICoKubernetesProxyHandler(m, nicoK8sProxy)
	}
	if nicoRESTProxy.Enabled != nil && *nicoRESTProxy.Enabled {
		registerNICoRESTProxyHandler(m, nicoRESTProxy, developmentTokens)
	}
	temporalProxy := NormalizeTemporalProxyConfig(conf.TemporalProxy)
	if temporalProxy.Enabled != nil && *temporalProxy.Enabled {
		registerHTTPProxyHandler(m, temporalProxy, "NICo Temporal UI")
	}
	if keycloakProxy.Enabled != nil && *keycloakProxy.Enabled {
		registerHTTPProxyHandler(m, keycloakProxy, "NICo Keycloak")
	}
	stratumSIMProxy := NormalizeStratumSIMProxyConfig(conf.StratumSIMProxy)
	if stratumSIMProxy.Enabled != nil && *stratumSIMProxy.Enabled {
		registerStratumSIMProxyHandler(m, stratumSIMProxy)
	}
	m.Handle("/visualizer-config.json", &configReporter{
		config: ClientConfig{
			Theme: normalizeTheme(conf.Theme),
		},
	})

	// Serve documentation at /docs
	docsHandler := &staticHandler{rootDir: "docs"}
	m.Handle("/docs/", http.StripPrefix("/docs", docsHandler))

	m.Handle("/api/tasks/retry", new(http.CrossOriginProtection).Handler(&taskRetrier{callback: conf.RunTasksCallback, allowed: conf.AllowedRetryTasks}))
	m.Handle("/api/engine/status", &engineStatusHandler{})
	m.Handle("/api/workspace-reports", &workspaceReportsHandler{
		workspaceDir:    conf.WorkspaceDir,
		currentReportID: currentReportID,
	})
	m.Handle("/api/workspace-reports/artifact", &workspaceReportArtifactHandler{workspaceDir: conf.WorkspaceDir})

	// Register DantAI MCP handlers if enabled
	if conf.DantAI.Enabled {
		dantaiConfig := dantai.Config{
			Enabled:      true,
			ClientConfig: conf.DantAI.ClientConfig,
			DocsContent:  content,
		}
		dantai.RegisterHandlers(m, dantaiConfig)
	} else {
		m.HandleFunc("/api/mcp", http.NotFound)
		m.HandleFunc("/api/mcp/", http.NotFound)
	}

	handler := http.Handler(m)
	if openClawProxy.Enabled == nil || *openClawProxy.Enabled {
		handler = newOpenClawRelativePathFallbackHandler(handler, openClawProxy)
	}
	if hermesProxyEnabled {
		handler = newHermesRelativePathFallbackHandler(handler, hermesProxy)
	}

	svr := &http.Server{
		Handler: handler,
	}
	return Server{conf: conf, server: svr}, nil
}

func validateVisualizerEndpoints(conf Config) error {
	sim := NormalizeStratumSIMProxyConfig(conf.StratumSIMProxy)
	if sim.Enabled == nil || !*sim.Enabled {
		return nil
	}
	type endpoint struct {
		name    string
		enabled bool
		path    string
		port    int
	}
	openClaw := NormalizeOpenClawProxyConfig(conf.OpenClawProxy)
	hermes := NormalizeHermesProxyConfig(conf.HermesProxy)
	proxies := []endpoint{
		{"OpenClaw", openClaw.Enabled == nil || *openClaw.Enabled, openClaw.Path, openClaw.LocalPort},
		{"NemoHermes", hermes.Enabled == nil || *hermes.Enabled, hermes.Path, hermes.LocalPort},
	}
	for _, proxy := range []struct {
		name string
		conf tasks.VisualizerHTTPProxyConfig
	}{
		{"NICo OpenAPI", NormalizeOpenAPIProxyConfig(conf.OpenAPIProxy)},
		{"NICo Kubernetes", NormalizeNICoKubernetesProxyConfig(conf.NICoK8sProxy)},
		{"NICo REST", NormalizeNICoRESTProxyConfig(conf.NICoRESTProxy)},
		{"NICo Temporal", NormalizeTemporalProxyConfig(conf.TemporalProxy)},
		{"NICo Keycloak", NormalizeKeycloakProxyConfig(conf.KeycloakProxy)},
		{"StratumSIM", NormalizeStratumSIMProxyConfig(conf.StratumSIMProxy)},
	} {
		if proxy.name == "StratumSIM" {
			if err := simvisualizer.ValidateHost(proxy.conf.Enabled != nil && *proxy.conf.Enabled, proxy.conf.LocalHost); err != nil {
				return err
			}
		}
		proxies = append(proxies, endpoint{proxy.name, proxy.conf.Enabled != nil && *proxy.conf.Enabled, proxy.conf.Path, proxy.conf.LocalPort})
	}
	owners := make(map[int]string, len(proxies))
	paths := make(map[string]string, len(proxies))
	if conf.Port > 0 {
		owners[conf.Port] = "Visualizer"
	}
	for _, proxy := range proxies {
		if !proxy.enabled {
			continue
		}
		if proxy.port < 1 || proxy.port > 65535 {
			return fmt.Errorf("%s proxy local port must be between 1 and 65535", proxy.name)
		}
		if owner, found := owners[proxy.port]; found {
			return fmt.Errorf("visualizer proxy local port %d is shared by %s and %s; enabled proxy ports must be distinct", proxy.port, owner, proxy.name)
		}
		owners[proxy.port] = proxy.name
		path := normalizeHandlerPath(proxy.path)
		if owner, found := paths[path]; found {
			return fmt.Errorf("visualizer proxy path %s is shared by %s and %s; enabled proxy paths must be distinct", path, owner, proxy.name)
		}
		paths[path] = proxy.name
	}
	return nil
}

func (s staticHandler) getReportContent(conf Config) (string, error) {
	path := filepath.Join("build", s.rootDir, "task-report.json")
	return getContent(conf.UseLiveReport, conf.ReportFile, path, "{}")
}

func (s staticHandler) getStatsContent(conf Config) (string, error) {
	path := filepath.Join("build", s.rootDir, "stats.json")
	return getContent(conf.UseLiveReport, conf.StatsFile, path, "[]")
}

func getContent(useLive bool, filepath, defaultPath, emptyContent string) (string, error) {
	if useLive {
		return "", nil
	} else if filepath != "" {
		content, err := os.ReadFile(filepath)
		if err != nil {
			return "", fmt.Errorf("could not read file: %w", err)
		}
		return string(content), nil
	} else {
		// Load the default report file if none passed
		content, err := content.ReadFile(defaultPath)
		if errors.Is(err, os.ErrNotExist) {
			return emptyContent, nil
		}
		if err != nil {
			return "", fmt.Errorf("could not read default file: %w", err)
		}
		return string(content), nil
	}
}

func (s Server) Listen() error {
	log.Info(fmt.Sprintf("Serving dashboard on http://%s:%d...", s.conf.Host, s.conf.Port))
	listener, err := net.Listen("tcp", fmt.Sprintf("%s:%d", s.conf.Host, s.conf.Port))
	if err != nil {
		return err
	}
	defer listener.Close()
	return s.server.Serve(listener)
}
