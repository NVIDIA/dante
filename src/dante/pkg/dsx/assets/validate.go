// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package assets

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

const MaxChartBytes = 32 << 20
const MaxRegistryConfigBytes = 1 << 20
const maxExpandedChartBytes = 128 << 20

var dnsLabel = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

func normalize(req Request) (Request, error) {
	if req.WorkspaceDir == "" || req.ChartArchive == "" {
		return req, errors.New("workspace and chart_archive are required")
	}
	if !path.IsAbs(req.ChartPath) || path.Clean(req.ChartPath) != req.ChartPath || !strings.HasSuffix(req.ChartPath, ".tgz") || strings.ContainsAny(req.ChartPath, "\x00\r\n") {
		return req, errors.New("chart_path must be a clean absolute remote .tgz path")
	}
	if req.ImagePullSecret == "" {
		req.ImagePullSecret = "dante-simulator-registry"
	}
	if !dnsLabel.MatchString(req.ImagePullSecret) || len(req.ImagePullSecret) > 63 {
		return req, errors.New("image_pull_secret must be a Kubernetes DNS label")
	}
	if len(req.Namespaces) == 0 {
		req.Namespaces = []string{"stratumsim", "rack-manager"}
	}
	seen := map[string]bool{}
	for _, namespace := range req.Namespaces {
		if !dnsLabel.MatchString(namespace) || len(namespace) > 63 || seen[namespace] {
			return req, errors.New("namespaces must contain unique Kubernetes DNS labels")
		}
		seen[namespace] = true
	}
	if req.TimeoutSeconds == 0 {
		req.TimeoutSeconds = 300
	}
	if req.TimeoutSeconds < 1 || req.TimeoutSeconds > 3600 {
		return req, errors.New("timeout_seconds must be between 1 and 3600")
	}
	return req, nil
}

func readWorkspaceFile(workspace, name string, limit int64) ([]byte, error) {
	rootPath, err := filepath.Abs(workspace)
	if err != nil {
		return nil, errors.New("cannot resolve asset workspace")
	}
	rootPath, err = filepath.EvalSymlinks(rootPath)
	if err != nil {
		return nil, errors.New("cannot resolve asset workspace")
	}
	filePath := name
	if !filepath.IsAbs(filePath) {
		filePath = filepath.Join(rootPath, name)
	}
	filePath, err = filepath.EvalSymlinks(filePath)
	if err != nil {
		return nil, errors.New("asset file is unavailable")
	}
	rel, err := filepath.Rel(rootPath, filePath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, errors.New("asset file must remain inside the workspace")
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, errors.New("cannot open asset workspace")
	}
	defer root.Close()
	info, err := root.Lstat(rel)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("asset must be a bounded regular file")
	}
	file, err := root.Open(rel)
	if err != nil {
		return nil, errors.New("cannot open asset file")
	}
	defer file.Close()
	info, err = file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("asset must be a bounded regular file")
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || len(data) == 0 || int64(len(data)) > limit {
		return nil, errors.New("cannot read a bounded nonempty asset file")
	}
	return data, nil
}

// ValidateChartArchive validates a bounded Helm package without extracting it.
func ValidateChartArchive(data []byte) error {
	if len(data) == 0 || len(data) > MaxChartBytes {
		return errors.New("chart archive must contain between 1 byte and 32 MiB")
	}
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return errors.New("chart archive must be gzip-compressed tar")
	}
	defer gz.Close()
	bounded := &io.LimitedReader{R: gz, N: maxExpandedChartBytes + 1}
	archive := tar.NewReader(bounded)
	seen := map[string]bool{}
	root := ""
	chartFound := false
	for entries := 0; ; entries++ {
		entry, err := archive.Next()
		if err == io.EOF {
			break
		}
		if err != nil || entries >= 10000 {
			return errors.New("chart archive is invalid or exceeds entry limits")
		}
		name := strings.TrimSuffix(entry.Name, "/")
		parts := strings.Split(name, "/")
		if name == "" || path.IsAbs(name) || path.Clean(name) != name || strings.Contains(name, "\\") || strings.ContainsAny(name, "\x00\r\n") || parts[0] == ".." || seen[name] {
			return errors.New("chart archive contains unsafe or duplicate paths")
		}
		seen[name] = true
		if root == "" {
			root = parts[0]
		}
		if parts[0] != root {
			return errors.New("chart archive must have one top-level chart directory")
		}
		if entry.Typeflag != tar.TypeReg && entry.Typeflag != tar.TypeRegA && entry.Typeflag != tar.TypeDir {
			return errors.New("chart archive links and special files are unsupported")
		}
		if entry.Size < 0 || entry.Size > maxExpandedChartBytes {
			return errors.New("chart archive exceeds expanded size limits")
		}
		if name == root+"/Chart.yaml" && entry.Typeflag != tar.TypeDir {
			if entry.Size > 1<<20 {
				return errors.New("chart metadata file Chart.yaml exceeds the size limit")
			}
			metadata, err := io.ReadAll(archive)
			if err != nil {
				return errors.New("cannot read chart metadata")
			}
			var chart struct {
				APIVersion string `yaml:"apiVersion"`
				Name       string `yaml:"name"`
				Version    string `yaml:"version"`
			}
			if yaml.Unmarshal(metadata, &chart) != nil || chart.Name == "" || chart.Version == "" || (chart.APIVersion != "v1" && chart.APIVersion != "v2") {
				return errors.New("chart metadata file Chart.yaml requires apiVersion, name and version")
			}
			chartFound = true
		}
	}
	// Drain to validate the gzip checksum and bound padding/trailing content.
	if _, err := io.Copy(io.Discard, bounded); err != nil || bounded.N <= 0 {
		return errors.New("chart archive is corrupt or exceeds expanded size limits")
	}
	if !chartFound {
		return errors.New("chart archive must contain a top-level Chart.yaml")
	}
	return nil
}

func registryConfig(data []byte) ([]byte, error) {
	var config map[string]json.RawMessage
	if json.Unmarshal(data, &config) != nil {
		return nil, errors.New("registry config must be valid Docker config JSON")
	}
	var auths map[string]map[string]json.RawMessage
	if json.Unmarshal(config["auths"], &auths) != nil || len(auths) == 0 {
		return nil, errors.New("registry config requires nonempty inline auths; credential helpers are unsupported")
	}
	for registry, entry := range auths {
		if strings.TrimSpace(registry) == "" || strings.ContainsAny(registry, "\x00\r\n") {
			return nil, errors.New("registry config contains an invalid registry identity")
		}
		credential := false
		for _, key := range []string{"auth", "username", "password", "identitytoken"} {
			if raw, ok := entry[key]; ok {
				var value string
				if json.Unmarshal(raw, &value) != nil {
					return nil, errors.New("registry credentials must be strings")
				}
				if key == "auth" && value != "" {
					decoded, err := base64.StdEncoding.DecodeString(value)
					if err != nil || !bytes.Contains(decoded, []byte(":")) {
						return nil, errors.New("registry auth must encode username and password")
					}
					credential = true
				}
				if key == "identitytoken" && value != "" {
					credential = true
				}
			}
		}
		var username, password string
		_ = json.Unmarshal(entry["username"], &username)
		_ = json.Unmarshal(entry["password"], &password)
		if username != "" && password != "" {
			credential = true
		}
		if !credential {
			return nil, errors.New("registry auth entry has no inline credentials")
		}
	}
	// Only inline auths belong in a Kubernetes image-pull Secret.
	return json.Marshal(map[string]any{"auths": auths})
}
