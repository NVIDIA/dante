// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package workshop

import (
	"embed"
	"encoding/json"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	workshoptypes "github.com/nvidia/dante/src/dante/pkg/dsx/workshop/types"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed dist
var workshopAssets embed.FS

const Path = "/dsx-workshop/"
const LegacyPath = "/workshop/"

// Service describes a public route. Upstream addresses and credentials stay in the proxy.
type Service struct {
	Path    string `json:"path"`
	Enabled bool   `json:"enabled"`
}

// Config contains application settings and public routes supplied by the host.
type Config struct {
	Workshop           workshoptypes.Config
	Organization       string
	InfrastructurePath string
	APIBasePath        string
	DevlabRouterID     string
	RackTopology       func() any
	Services           map[string]Service
}

// NewHandler serves only the workshop, independently of any dashboard or proxy implementation.
func NewHandler(conf Config) (http.Handler, error) {
	if mode := conf.Workshop.ExecutionMode; mode != "" && mode != "simulation" && mode != "live" {
		return nil, fmt.Errorf("dsx_workshop.execution_mode must be simulation or live")
	}
	m := http.NewServeMux()
	m.Handle(strings.TrimSuffix(LegacyPath, "/"), workshopReadOnly(http.HandlerFunc(redirectLegacy)))
	m.Handle(LegacyPath, workshopReadOnly(http.HandlerFunc(redirectLegacy)))
	assets, err := fs.Sub(workshopAssets, "dist")
	if err != nil {
		panic(err)
	}
	installation := map[string]string{}
	for _, key := range []string{"source", "ref", "target", "user", "workspace", "name", "key", "nicoSource", "nicoCommit", "stratumCommit", "rmsCommit", "dataset", "port"} {
		if value := conf.Workshop.Installation[key]; value != "" {
			installation[key] = value
		}
	}
	m.Handle(strings.TrimSuffix(Path, "/"), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		target := Path
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusTemporaryRedirect)
	}))
	m.Handle(Path+"config.js", workshopReadOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		if r.Method != http.MethodHead {
			fixtures, simulatorBMCDefaults, fixtureError := workshopFixtureInventory(conf.Workshop.InventoryFile)
			var rack any
			if conf.RackTopology != nil {
				rack = conf.RackTopology()
			}
			document, err := json.Marshal(map[string]any{
				"apiBasePath": strings.TrimRight(conf.APIBasePath, "/"), "nicoUIPath": conf.InfrastructurePath,
				"organization": conf.Organization, "siteName": conf.Workshop.SiteName, "agentWorkspace": conf.Workshop.AgentWorkspace,
				"installation": installation, "executionMode": "live", "services": conf.Services,
				"fixtureInventory": fixtures, "fixtureError": fixtureError, "devlabRouterId": conf.DevlabRouterID, "rackTopology": rack,
				"simulatorBMCDefaults": simulatorBMCDefaults,
			})
			if err != nil {
				panic(err)
			}
			body := "window.DSX_WORKSHOP_CONFIG = window.DANTE_WORKSHOP_CONFIG = Object.freeze(Object.assign(" + string(document) + ", {apiBaseUrl: new URL(" + string(mustJSON(strings.TrimRight(conf.APIBasePath, "/"))) + ", window.location.origin).href}));\n"
			_, _ = w.Write([]byte(body))
		}
	})))
	m.Handle(Path, workshopReadOnly(http.StripPrefix(Path, http.FileServer(http.FS(assets)))))
	return m, nil
}

func redirectLegacy(w http.ResponseWriter, r *http.Request) {
	target := strings.TrimSuffix(Path, "/") + strings.TrimPrefix(r.URL.EscapedPath(), strings.TrimSuffix(LegacyPath, "/"))
	if target == strings.TrimSuffix(Path, "/") {
		target += "/"
	}
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	http.Redirect(w, r, target, http.StatusPermanentRedirect)
}

func workshopFixtureInventory(path string) (map[string][]map[string]any, bool, string) {
	out := map[string][]map[string]any{}
	if path == "" {
		return out, false, ""
	}
	records, err := nico.ReadExpectedInventory(path)
	if err != nil || len(records) > 10000 {
		return out, false, "The workshop fixture inventory is unavailable. Ask the instructor to check its configuration."
	}
	allHostsUseSimulatorDefaults := true
	for _, record := range records {
		row := map[string]any{}
		for _, key := range []string{"name", "rackId", "rackProfileId", "chassisSerialNumber", "switchSerialNumber", "shelfSerialNumber", "fallbackDPUSerialNumbers", "nvosMacAddresses", "isDpfEnabled"} {
			if value, ok := record.Desired[key]; ok {
				row[key] = value
			}
		}
		if record.ManagementMAC != "" {
			row["bmcMacAddress"] = record.ManagementMAC
		}
		if record.RackID != "" {
			row["rackId"] = record.RackID
		}
		if record.Kind == nico.ExpectedMachineResource {
			credentials := record.CreateCredentials
			// These public factory defaults are documented in the StratumSIM example.
			allHostsUseSimulatorDefaults = allHostsUseSimulatorDefaults && credentials != nil &&
				credentials.DefaultBMCUsername == "root" && credentials.DefaultBMCPassword == "0penBmc"
		}
		// Write-only credentials, free-form metadata and private paths never
		// enter the public configuration or downloadable exercise templates.
		out[string(record.Kind)] = append(out[string(record.Kind)], row)
	}
	return out, len(out[string(nico.ExpectedMachineResource)]) > 0 && allHostsUseSimulatorDefaults, ""
}

func mustJSON(value string) []byte {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return data
}

func workshopReadOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		next.ServeHTTP(w, r)
	})
}
