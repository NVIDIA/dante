// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strings"

	"github.com/nvidia/dante/src/dante/tasks"
)

const defaultNICoUIPath = "/nico-ui/"

//go:embed nico_ui_dist
var nicoUIAssets embed.FS

// NormalizeNICoUIConfig applies defaults for callers that do not pass through
// DANTE's YAML/default-tag initialization.
func NormalizeNICoUIConfig(conf tasks.VisualizerNICoUIConfig) tasks.VisualizerNICoUIConfig {
	if conf.Enabled == nil {
		enabled := false
		conf.Enabled = &enabled
	}
	if strings.TrimSpace(conf.Path) == "" {
		conf.Path = defaultNICoUIPath
	}
	conf.Path = normalizeProxyPath(conf.Path)
	if strings.TrimSpace(conf.DataMode) == "" {
		conf.DataMode = "live"
	}
	if strings.TrimSpace(conf.Organization) == "" {
		conf.Organization = "test-org"
	}
	if strings.TrimSpace(conf.NICoAPIBasePath) == "" {
		conf.NICoAPIBasePath = defaultNICoRESTProxyPath
	}
	conf.NICoAPIBasePath = normalizeProxyPath(conf.NICoAPIBasePath)
	if conf.KubernetesStatus == nil {
		enabled := true
		conf.KubernetesStatus = &enabled
	}
	if strings.TrimSpace(conf.KubernetesAPIBasePath) == "" {
		conf.KubernetesAPIBasePath = defaultNICoK8sProxyPath
	}
	conf.KubernetesAPIBasePath = normalizeProxyPath(conf.KubernetesAPIBasePath)
	if conf.DevelopmentAuth.Enabled == nil {
		enabled := false
		conf.DevelopmentAuth.Enabled = &enabled
	}
	if strings.TrimSpace(conf.DevelopmentAuth.ClientID) == "" {
		conf.DevelopmentAuth.ClientID = "ncx-service"
	}
	if strings.TrimSpace(conf.DevelopmentAuth.ClientSecret) == "" {
		conf.DevelopmentAuth.ClientSecret = "nico-local-secret"
	}
	if strings.TrimSpace(conf.DevelopmentAuth.TokenPath) == "" {
		conf.DevelopmentAuth.TokenPath = "/realms/nico/protocol/openid-connect/token"
	}
	if strings.TrimSpace(conf.DevelopmentAuth.AdminUser) == "" {
		conf.DevelopmentAuth.AdminUser = "admin"
	}
	if strings.TrimSpace(conf.DevelopmentAuth.AdminPassword) == "" {
		conf.DevelopmentAuth.AdminPassword = "admin"
	}
	return conf
}

func validateNICoUIConfig(conf tasks.VisualizerNICoUIConfig) error {
	if conf.PreparedMachineFile != "" && (conf.DataMode != "live" || conf.DevelopmentAuth.Enabled == nil || !*conf.DevelopmentAuth.Enabled) {
		return fmt.Errorf("prepared machine requires live mode and development auth")
	}
	if conf.DataMode != "live" && conf.DataMode != "mock" {
		return fmt.Errorf("NICo UI data mode must be live or mock")
	}
	if conf.Path == "/" || strings.HasPrefix(conf.Path, "/proxy/") {
		return fmt.Errorf("NICo UI path must be a dedicated non-proxy path")
	}
	for site, access := range conf.SSHAccess {
		if strings.TrimSpace(site) == "" || strings.TrimSpace(access.Host) == "" || strings.HasPrefix(access.Host, "-") || strings.ContainsAny(access.Host, " \t\r\n\x00") || strings.ContainsAny(access.VMCommand+access.ProxyJump, "\r\n\x00") {
			return fmt.Errorf("NICo UI SSH access requires a site ID, a valid SSH host and single-line helper and jump-host settings")
		}
	}
	return nil
}

// NICoUIURL returns the browser-facing URL for the static NICo UI embedded in
// the same DANTE process as the report Visualizer.
func NICoUIURL(conf tasks.WorkflowConfig) string {
	nicoUI := NormalizeNICoUIConfig(conf.Global.Visualizer.NICoUI)
	base := visualizerBrowserBaseURL(conf.Global.Visualizer.Host, conf.Global.Visualizer.Port)
	return strings.TrimRight(base, "/") + nicoUI.Path
}

func registerNICoUIHandlers(m *http.ServeMux, conf tasks.VisualizerNICoUIConfig) {
	assets, err := fs.Sub(nicoUIAssets, "nico_ui_dist")
	if err != nil {
		panic(fmt.Sprintf("resolve embedded NICo UI assets: %v", err))
	}
	pathWithoutSlash := strings.TrimSuffix(conf.Path, "/")
	m.Handle(pathWithoutSlash, http.RedirectHandler(conf.Path, http.StatusTemporaryRedirect))
	m.Handle(conf.Path+"config.js", nicoUIConfigHandler(conf))
	if conf.PreparedMachineFile != "" && conf.DevelopmentAuth.Enabled != nil && *conf.DevelopmentAuth.Enabled && conf.DataMode == "live" {
		m.Handle(conf.Path+"prepared-machine.json", nicoUIPreparedMachineHandler(conf.PreparedMachineFile))
	}
	if conf.PreparedOSFile != "" && conf.DevelopmentAuth.Enabled != nil && *conf.DevelopmentAuth.Enabled && conf.DataMode == "live" {
		m.Handle(conf.Path+"prepared-os.json", nicoUIPreparedMachineHandler(conf.PreparedOSFile))
	}
	if conf.CLIDownloadDirectory != "" {
		registerOnboardingCLIDownloads(m, conf)
	}
	staticAssets := http.StripPrefix(conf.Path, http.FileServer(http.FS(assets)))
	m.Handle(conf.Path, noStoreHandler(staticAssets))
}

func noStoreHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func nicoUIConfigHandler(conf tasks.VisualizerNICoUIConfig) http.Handler {
	kubernetesStatus := conf.KubernetesStatus != nil && *conf.KubernetesStatus
	developmentAuth := conf.DevelopmentAuth.Enabled != nil && *conf.DevelopmentAuth.Enabled
	preparedMachineURL := ""
	if conf.PreparedMachineFile != "" && developmentAuth && conf.DataMode == "live" {
		preparedMachineURL = conf.Path + "prepared-machine.json"
	}
	document, err := json.Marshal(map[string]any{
		"sshAccess":               conf.SSHAccess,
		"instanceSSHUser":         conf.InstanceSSHUser,
		"onboardingCLIURL":        conf.Path + "cli/",
		"onboardingCLIDownloads":  conf.CLIDownloadDirectory != "",
		"preparedOSURL":           conf.Path + "prepared-os.json",
		"preparedMachineURL":      preparedMachineURL,
		"dataMode":                conf.DataMode,
		"organization":            conf.Organization,
		"nicoApiBasePath":         conf.NICoAPIBasePath,
		"kubernetesApiBasePath":   conf.KubernetesAPIBasePath,
		"kubernetesStatusEnabled": kubernetesStatus,
		"bearerTokenStorageKey":   "nico.jwt",
		"developmentAuthEnabled":  developmentAuth,
	})
	if err != nil {
		panic(fmt.Sprintf("encode NICo UI runtime configuration: %v", err))
	}
	body := append([]byte("window.NICO_UI_CONFIG = Object.freeze("), document...)
	body = append(body, []byte(");\n")...)
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(body)
	})
}

// Prepared drafts are an opt-in part of the trusted development UI. They may
// include disposable BMC credentials, so keep them out of static assets/config.js
// and read the private file only when a create dialog requests it.
func nicoUIPreparedMachineHandler(path string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(w, "Cross-site request denied", http.StatusForbidden)
			return
		}
		file, err := os.Open(path)
		if err != nil {
			http.Error(w, "Prepared machine is unavailable", http.StatusServiceUnavailable)
			return
		}
		defer file.Close()
		body, err := io.ReadAll(io.LimitReader(file, 65537))
		var object map[string]json.RawMessage
		if err != nil || len(body) > 65536 || json.Unmarshal(body, &object) != nil || object == nil {
			http.Error(w, "Prepared machine is invalid", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	})
}
