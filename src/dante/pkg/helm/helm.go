// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package helm provides a client for managing Helm charts and releases.
// It wraps helm command execution and provides typed methods for common operations.
package helm

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/chartcache"
	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"gopkg.in/yaml.v3"
)

type HelmOption func(c Client) Client

func WithChartRegistry(config charttypes.Config) HelmOption {
	return func(c Client) Client { c.chartRegistry = config; return c }
}

func WithConfigPath(path string) HelmOption {
	return func(c Client) Client {
		log.Debug(fmt.Sprintf("helm::setting configpath to %s", path))
		c.configPath = path
		return c
	}
}

func WithRetries(retries int) HelmOption {
	return func(c Client) Client {
		log.Debug(fmt.Sprintf("helm::setting retries to %d", retries))
		c.retries = retries
		return c
	}
}

func NewClient(options ...HelmOption) Client {
	client := Client{
		retries:    5,
		retryTimer: 100 * time.Millisecond,
	}
	for _, o := range options {
		client = o(client)
	}
	return client
}

type Client struct {
	chartRegistry charttypes.Config
	configPath    string

	retries    int
	retryTimer time.Duration
}

func (c Client) exec(cmd string) error {
	return c.execWithStreams(cmd, log.StdoutStream(), log.StderrStream())
}

func (c Client) execWithOutput(cmd string) ([]byte, error) {
	b := bytes.NewBuffer(make([]byte, 0))
	err := c.execWithStreams(cmd, b, log.StderrStream())
	return b.Bytes(), err
}

func (c Client) execWithStreams(cmd string, sout io.Writer, serr io.Writer) error {
	var err error
	wrapped, env, err := chartcache.WrapScript(cmd, c.chartRegistry)
	if err != nil {
		return err
	}
	for i := 0; i < c.retries; i++ {
		cmd := exec.Command("bash", "-c", wrapped)
		cmd.Env = append(cmd.Env, os.Environ()...)
		for key, value := range env {
			if exec.DefaultExecMode == "dry-run" && (key == "DANTE_CHART_NGC_KEY" || key == "DANTE_CHART_SOURCE_KEYS") {
				value = "DRY_RUN_REDACTED"
			}
			cmd.Env = append(cmd.Env, key+"="+value)
		}
		if c.configPath != "" {
			cmd.Env = append(cmd.Env, fmt.Sprintf("KUBECONFIG=%s", c.configPath))
		}
		cmd.Stdout = sout
		cmd.Stderr = serr
		err = cmd.Run()
		if err != nil {
			time.Sleep(c.retryTimer)
			continue
		}
		return nil
	}
	return err
}

func RepoAdd(name string, repoURL string, username string, password string) error {
	return NewClient().RepoAdd(RepoAddRequest{
		Name:     name,
		URL:      repoURL,
		Username: username,
		Password: password,
	})
}

type RepoAddRequest struct {
	Name     string
	URL      string
	Username string
	Password string
}

// ParseRepoNameFromURL extracts the repo name from a repository URL.
// It returns the last path element of the URL.
// For "https://helm.ngc.nvidia.com/nvidia/nvcf-byoc", it returns "nvcf-byoc".
// For "https://aws.github.io/eks-charts", it returns "eks-charts".
func ParseRepoNameFromURL(repoURL string) string {
	// Try parsing as a URL
	if u, err := url.Parse(repoURL); err == nil {
		path := strings.TrimSuffix(u.Path, "/")
		parts := strings.Split(path, "/")
		// Return the last non-empty element
		for i := len(parts) - 1; i >= 0; i-- {
			if parts[i] != "" {
				return parts[i]
			}
		}
	}

	// Fallback: just split on "/" and return the last element
	parts := strings.Split(strings.TrimSuffix(repoURL, "/"), "/")
	if len(parts) > 0 {
		return parts[len(parts)-1]
	}

	return ""
}

func (c Client) RepoAdd(req RepoAddRequest) error {
	// If Name is empty, derive it from the URL (last path element)
	name := req.Name
	if name == "" {
		name = ParseRepoNameFromURL(req.URL)
		if name == "" {
			return fmt.Errorf("helm::RepoAdd failed: Name is empty and could not derive from URL")
		}
		log.Debug("helm::RepoAdd derived repo name from URL", "name", name, "url", req.URL)
	}

	command := fmt.Sprintf("helm repo add --force-update %s %s", name, req.URL)
	if req.Username != "" && req.Password != "" {
		command += fmt.Sprintf(" '--username=%s' '--password=%s'", req.Username, req.Password)
	}
	if err := c.exec(command); err != nil {
		return fmt.Errorf("helm::RepoAdd failed: %w", err)
	}
	return nil
}

type RepoRemoveRequest struct {
	Name string
}

func (c Client) RepoRemove(req RepoRemoveRequest) error {
	command := fmt.Sprintf("helm repo remove %s", req.Name)
	if err := c.exec(command); err != nil {
		return fmt.Errorf("helm::RepoRemove failed: %w", err)
	}
	return nil
}

type RegistryLoginRequest struct {
	Registry string
	Username string
	Password string
}

func (c Client) RegistryLogin(req RegistryLoginRequest) error {
	if req.Registry == "" {
		return fmt.Errorf("helm::RegistryLogin registry is required")
	}
	if req.Username == "" || req.Password == "" {
		return fmt.Errorf("helm::RegistryLogin username and password are required")
	}

	command := fmt.Sprintf("helm registry login '%s' --username '%s' --password '%s'", req.Registry, req.Username, req.Password)
	if err := c.exec(command); err != nil {
		return fmt.Errorf("helm::RegistryLogin failed: %w", err)
	}
	return nil
}

type InstallRequest struct {
	Name      string
	RepoPath  string
	Namespace string
	Version   string

	DefaultValuesPath string
	ValuesPath        string
	Values            map[string]any
	Labels            map[string]any
	Wait              bool
	WaitJobs          bool

	// Optional helm flags
	TimeoutSeconds int
	Debug          bool
}

func Install(name string, repoPath string, namespace string, version string, valuesPath string) error {
	return NewClient().Install(InstallRequest{
		Name:      name,
		RepoPath:  repoPath,
		Namespace: namespace,
	})
}

func (c Client) Install(req InstallRequest) error {
	// Check if release already exists (always check, use "default" namespace if not specified)
	releaseExists := false
	namespace := req.Namespace
	if namespace == "" {
		namespace = "default"
	}

	checkCmd := fmt.Sprintf("helm list -n %s --short", namespace)
	out, err := c.execWithOutput(checkCmd)
	if err == nil {
		releases := strings.Split(string(out), "\n")
		for _, release := range releases {
			if strings.TrimSpace(release) == req.Name {
				releaseExists = true
				log.Debug("helm::Install found existing release", "name", req.Name, "namespace", namespace)
				break
			}
		}
	}

	// Build command based on whether release exists
	var command string
	if releaseExists {
		log.Info("helm::Upgrading existing release", "name", req.Name, "namespace", req.Namespace)
		command = fmt.Sprintf("helm upgrade %s %s", req.Name, req.RepoPath)
	} else {
		log.Info("helm::Installing new release", "name", req.Name, "namespace", req.Namespace)
		command = fmt.Sprintf("helm install %s %s", req.Name, req.RepoPath)
		command += " --create-namespace"
	}
	if req.Namespace != "" {
		command += fmt.Sprintf(" --namespace %s", req.Namespace)
	}
	if req.Version != "" {
		command += fmt.Sprintf(" --version %s", req.Version)
	}
	if req.TimeoutSeconds > 0 {
		command += fmt.Sprintf(" --timeout %ds", req.TimeoutSeconds)
	}
	if req.DefaultValuesPath != "" {
		command += fmt.Sprintf(" -f %s", req.DefaultValuesPath)
	}
	if req.ValuesPath != "" {
		command += fmt.Sprintf(" -f %s", req.ValuesPath)
	}
	if req.Values != nil {
		for k, v := range req.Values {
			switch vv := v.(type) {
			case string:
				// Strings passed as-is (caller should avoid commas/equals or use nested maps via --set-json)
				command += fmt.Sprintf(" --set %s=%s", k, vv)
			case bool, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
				// Primitive scalars rendered verbatim
				command += fmt.Sprintf(" --set %s=%v", k, vv)
			case []any:
				// Lists must be JSON-encoded for robust passing
				jsonBytes, err := json.Marshal(vv)
				if err != nil {
					log.Error(fmt.Sprintf("Error marshaling JSON: %v", err))
					return err
				}
				log.Debug("helm::Install setting value", "key", k, "json", string(jsonBytes))
				command += " --set-json '" + k + "=" + string(jsonBytes) + "'"
			case map[string]any:
				// Nested maps are JSON-encoded and passed via --set-json
				jsonBytes, err := json.Marshal(vv)
				if err != nil {
					log.Error(fmt.Sprintf("Error marshaling JSON: %v", err))
					return err
				}
				log.Debug("helm::Install setting value", "key", k, "json", string(jsonBytes))
				command += " --set-json '" + k + "=" + string(jsonBytes) + "'"
			default:
				// Fallback: try JSON, otherwise use string representation
				if jsonBytes, err := json.Marshal(vv); err == nil {
					log.Debug("helm::Install setting value", "key", k, "json", string(jsonBytes))
					command += " --set-json '" + k + "=" + string(jsonBytes) + "'"
				} else {
					command += " --set " + k + "=" + fmt.Sprintf("%v", vv)
				}
			}
		}
	}
	if req.Labels != nil {
		labels := []string{}
		for k, v := range req.Labels {
			labels = append(labels, fmt.Sprintf("%s=%s", k, fmt.Sprintf("%v", v)))
		}
		command += fmt.Sprintf(" --labels %s", strings.Join(labels, ","))
	}
	if req.Wait {
		command += " --wait"
	}
	if req.WaitJobs {
		command += " --wait-for-jobs"
	}
	if req.Debug {
		command += " --debug"
	}

	log.Notice("helm::Install executing command", "cmd", command)
	fmt.Println(command)

	if err := c.exec(command); err != nil {
		return fmt.Errorf("helm::Install failed: %w", err)
	}
	return nil
}

type UninstallRequest struct {
	Name      string
	Namespace string
}

func (c Client) Uninstall(req UninstallRequest) error {
	checkCmd := fmt.Sprintf("helm list -n %s --short", req.Namespace)
	out, err := c.execWithOutput(checkCmd)
	if err != nil {
		return fmt.Errorf("helm::Check failed: %w", err)
	}
	found := false
	for _, release := range strings.Split(string(out), "\n") {
		if release == req.Name {
			found = true
		}
	}
	if !found {
		return nil
	}

	command := fmt.Sprintf("helm uninstall %s --namespace %s", req.Name, req.Namespace)
	if err := c.exec(command); err != nil {
		return fmt.Errorf("helm::Uninstall failed: %w", err)
	}
	return nil
}

type PullRequest struct {
	// The chart reference to pull (e.g., repo/chart or chart URL)
	Chart    string
	Username string
	Password string

	// The specific chart version to pull
	Version string
	// The directory path where the chart will be downloaded
	Destination string
	// If true, untar the chart after downloading
	Untar bool
}

func (c Client) Pull(req PullRequest) error {
	// If untarring, clean up any existing chart directory to avoid conflicts
	if req.Untar && req.Destination != "" {
		// Extract chart name from the chart reference
		chartName := req.Chart
		if i := strings.LastIndex(req.Chart, "/"); i >= 0 {
			chartName = req.Chart[i+1:]
		}

		// Build the expected extraction path
		chartPath := filepath.Join(req.Destination, chartName)

		// Remove existing chart directory if it exists
		if _, err := os.Stat(chartPath); err == nil {
			log.Debug("helm::Pull removing existing chart directory", "path", chartPath)
			if err := os.RemoveAll(chartPath); err != nil {
				return fmt.Errorf("helm::Pull failed to remove existing chart directory %s: %w", chartPath, err)
			}
		}
	}

	command := fmt.Sprintf("helm pull %s", req.Chart)
	if req.Version != "" {
		command += fmt.Sprintf(" --version %s", req.Version)
	}
	if req.Destination != "" {
		command += fmt.Sprintf(" --destination %s", req.Destination)
	}
	if req.Username != "" {
		command += fmt.Sprintf(" --username '%s'", req.Username)
	}
	if req.Password != "" {
		command += fmt.Sprintf(" --password '%s'", req.Password)
	}
	if req.Untar {
		command += " --untar"
	}
	println(command)
	if err := c.exec(command); err != nil {
		return fmt.Errorf("helm::Pull failed: %w", err)
	}
	return nil
}

type HelmfileApplyRequest struct {
	HelmfileSpecification HelmfileSpec
}

func (c Client) HelmfileApply(req HelmfileApplyRequest) error {
	if req.HelmfileSpecification.Repositories != nil {
		for _, repository := range req.HelmfileSpecification.Repositories {
			if err := c.RepoAdd(RepoAddRequest(repository)); err != nil {
				return fmt.Errorf("helm::HelmfileApply failed: %w", err)
			}
		}
	}
	if req.HelmfileSpecification.Releases != nil {
		for _, release := range req.HelmfileSpecification.Releases {
			values := mergeMaps(release.Values)

			if err := c.Install(InstallRequest{
				Name:      release.Name,
				RepoPath:  release.Chart,
				Namespace: release.Namespace,
				Version:   release.Version,
				Values:    values,
				Labels:    release.Labels,
				Wait:      release.Wait,
			}); err != nil {
				return fmt.Errorf("helm::HelmfileApply failed: %w", err)
			}
		}
	}
	return nil
}

func mergeMaps(s []map[string]any) map[string]any {
	merged := make(map[string]any)
	for _, m := range s {
		for k, v := range m {
			merged[k] = v
		}
	}
	return merged
}

func LoadHelmfile(bytes []byte) (HelmfileSpec, error) {
	var h HelmfileSpec
	if err := yaml.Unmarshal(bytes, &h); err != nil {
		return h, fmt.Errorf("helm::LoadHelmfile failed: %w", err)
	}
	return h, nil
}
