// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/nvidia/dante/src/dante/tasks"
)

// CLI downloads are read-only. Commands are prepared in the browser and run
// exclusively in the user's terminal; DANTE never executes supplied commands.
func registerOnboardingCLIDownloads(m *http.ServeMux, conf tasks.VisualizerNICoUIConfig) {
	platforms := []string{"darwin-arm64", "darwin-amd64", "linux-arm64", "linux-amd64"}
	m.HandleFunc(conf.Path+"cli/downloads", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		available := []map[string]any{}
		for _, platform := range platforms {
			f, err := os.Open(filepath.Join(conf.CLIDownloadDirectory, "nicocli-"+platform))
			if err != nil {
				continue
			}
			stat, err := f.Stat()
			if err != nil || !stat.Mode().IsRegular() {
				_ = f.Close()
				continue
			}
			hash := sha256.New()
			_, err = io.Copy(hash, f)
			_ = f.Close()
			if err != nil {
				continue
			}
			available = append(available, map[string]any{"platform": platform, "sha256": hex.EncodeToString(hash.Sum(nil)), "size": stat.Size(), "url": conf.Path + "cli/downloads/" + platform})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(available)
	})
	for _, platform := range platforms {
		m.HandleFunc(conf.Path+"cli/downloads/"+platform, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				w.Header().Set("Allow", "GET, HEAD")
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			f, err := os.Open(filepath.Join(conf.CLIDownloadDirectory, "nicocli-"+platform))
			if err != nil {
				http.Error(w, "CLI build unavailable", http.StatusNotFound)
				return
			}
			defer f.Close()
			stat, err := f.Stat()
			if err != nil || !stat.Mode().IsRegular() {
				http.Error(w, "CLI build unavailable", http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", `attachment; filename="nicocli-`+platform+`"`)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "no-store")
			http.ServeContent(w, r, "nicocli-"+platform, stat.ModTime(), f)
		})
	}
}
