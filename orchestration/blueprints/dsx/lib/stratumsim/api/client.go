// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/sync/errgroup"
	"io"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
)

const maxResponseBytes = 64 << 20

var (
	ErrDatasetMismatch = errors.New("refusing to replace a different or unowned StratumSIM dataset")
	ErrNotReady        = errors.New("selected StratumSIM listeners are not ready")
	ErrUnsupportedAPI  = errors.New("StratumSIM image lacks the required equipment API; select an image supporting deployments/current, simulators and config/load")
)

type Client struct {
	baseURL string
	http    *http.Client
	options Options
}

// NewClient accepts a caller-owned HTTP transport, including an SSH-backed
// transport. It copies client settings and disables redirects so configuration
// credentials cannot be posted to a different host.
func NewClient(baseURL string, httpClient *http.Client, options Options) (*Client, error) {
	u, err := url.Parse(baseURL)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") || u.Opaque != "" {
		return nil, errors.New("StratumSIM API requires an HTTP(S) origin without credentials, path, query or fragment")
	}
	if u.Port() != "" {
		port, err := strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 {
			return nil, errors.New("StratumSIM API port must be between 1 and 65535")
		}
	}
	if options.RequestTimeout < 0 || options.ReadyTimeout < 0 || options.PollInterval < 0 {
		return nil, errors.New("StratumSIM timeouts must be positive")
	}
	if options.RequestTimeout == 0 {
		options.RequestTimeout = 30 * time.Second
	}
	if options.ReadyTimeout == 0 {
		options.ReadyTimeout = 2 * time.Minute
	}
	if options.PollInterval == 0 {
		options.PollInterval = 2 * time.Second
	}
	var client http.Client
	if httpClient != nil {
		client = *httpClient
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), http: &client, options: options}, nil
}

func (c *Client) Health(ctx context.Context) error {
	if c.options.DryRun {
		return ctx.Err()
	}
	return c.request(ctx, http.MethodGet, "/api/v1/health", nil, nil)
}

// WaitHealthy retries only a read and always observes the caller's deadline.
func (c *Client) WaitHealthy(ctx context.Context) error {
	if c.options.DryRun {
		return ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, c.options.ReadyTimeout)
	defer cancel()
	for {
		if err := c.Health(ctx); err == nil {
			return nil
		}
		if err := c.pause(ctx); err != nil {
			return fmt.Errorf("StratumSIM API did not become healthy: %w", err)
		}
	}
}

// EnsureLoaded never clears a deployment. A retry after an ambiguous POST reads
// the ownership marker and exact inventory before deciding whether to load.
func (c *Client) EnsureLoaded(ctx context.Context, d *Dataset) (LoadResult, error) {
	if !d.valid() {
		return LoadResult{}, errors.New("a parsed dataset is required")
	}
	result := LoadResult{SHA256: d.identity}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if c.options.DryRun {
		result.Planned = true
		return result, nil
	}
	ctx, cancel := context.WithTimeout(ctx, c.options.ReadyTimeout)
	defer cancel()
	current, err := c.current(ctx)
	if err != nil {
		return result, err
	}
	if *current.Loaded {
		if !current.matches(d) {
			return result, ErrDatasetMismatch
		}
		result.Reused = true
	} else {
		inventory, err := c.inventory(ctx)
		if err != nil {
			return result, err
		}
		if len(inventory) != 0 {
			return result, ErrDatasetMismatch
		}
		var loaded struct {
			Failed   int               `json:"failed"`
			Failures []json.RawMessage `json:"failures"`
		}
		if err := c.request(ctx, http.MethodPost, "/api/v1/config/load", d.payload, &loaded); err != nil {
			return result, fmt.Errorf("load result uncertain; retry will inspect the current dataset: %w", err)
		}
		if loaded.Failed != 0 || len(loaded.Failures) != 0 {
			return result, errors.New("StratumSIM reported a partial dataset load; no equipment was started")
		}
	}
	if _, err := c.verify(ctx, d); err != nil {
		return result, err
	}
	result.Loaded = true
	return result, nil
}

// Start starts selected enabled listeners once, then observes their current
// ports. It does not start an entire datacenter or replay a failed mutation.
// Dry runs return no devices: requested ports are not observed endpoints.
func (c *Client) Start(ctx context.Context, d *Dataset, selected []Equipment) ([]Device, error) {
	if err := validateSelection(d, selected); err != nil {
		return nil, err
	}
	if c.options.DryRun {
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, c.options.ReadyTimeout)
	defer cancel()
	inventory, err := c.verify(ctx, d)
	if err != nil {
		return nil, err
	}
	status := indexInventory(inventory)
	for _, item := range selected {
		if !item.Enabled || len(item.Protocols) == 0 || status[item.Label].Running {
			continue
		}
		path := "/api/v1/simulators/" + url.PathEscape(item.Label) + "/start"
		if err := c.request(ctx, http.MethodPost, path, nil, nil); err != nil {
			return nil, fmt.Errorf("start result uncertain; retry will inspect running equipment: %w", err)
		}
	}
	for {
		devices, err := c.Discover(ctx, d, selected)
		if err == nil {
			return devices, nil
		}
		if !errors.Is(err, ErrNotReady) {
			return nil, err
		}
		if err := c.pause(ctx); err != nil {
			return nil, fmt.Errorf("StratumSIM listeners did not become ready: %w", err)
		}
	}
}

// Discover verifies the loaded dataset and retrieves actual runtime listeners.
// It never substitutes requested YAML ports for missing runtime observations.
func (c *Client) Discover(ctx context.Context, d *Dataset, selected []Equipment) ([]Device, error) {
	if err := validateSelection(d, selected); err != nil {
		return nil, err
	}
	if c.options.DryRun {
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, c.options.ReadyTimeout)
	defer cancel()
	inventory, err := c.verify(ctx, d)
	if err != nil {
		return nil, err
	}
	status := indexInventory(inventory)
	items := map[string]Equipment{}
	for _, item := range d.inventory {
		items[item.Label] = item
	}
	type simulatorDetail struct {
		Label       string       `json:"label"`
		Type        string       `json:"equipment_type"`
		Connections []Connection `json:"connections"`
	}
	details := make([]simulatorDetail, len(selected))
	group, readCtx := errgroup.WithContext(ctx)
	group.SetLimit(8)
	for i, item := range selected {
		if !item.Enabled || len(item.Protocols) == 0 {
			continue
		}
		i, item := i, item
		group.Go(func() error {
			if !status[item.Label].Running {
				return ErrNotReady
			}
			return c.request(readCtx, http.MethodGet, "/api/v1/simulators/"+url.PathEscape(item.Label), nil, &details[i])
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	devices := []Device{}
	listeners := map[string]bool{}
	for i, item := range selected {
		if !item.Enabled || len(item.Protocols) == 0 {
			continue
		}
		if !status[item.Label].Running {
			return nil, ErrNotReady
		}
		detail := details[i]
		if (detail.Label != "" && detail.Label != item.Label) || (detail.Type != "" && detail.Type != item.Type) {
			return nil, ErrDatasetMismatch
		}
		device := Device{Label: item.Label, Type: item.Type, Rack: containingRack(items, item)}
		protocols := map[string]bool{}
		for _, conn := range detail.Connections {
			protocol := canonicalProtocol(conn.Protocol, conn.Surface)
			if protocol == "" {
				return nil, errors.New("StratumSIM returned an invalid protocol name")
			}
			if conn.State != "" && conn.State != "available" && conn.State != "listening" && conn.State != "running" && conn.State != "ready" {
				return nil, ErrNotReady
			}
			ip := net.ParseIP(conn.Address)
			if ip == nil || ip.IsLoopback() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || conn.Port < 1 || conn.Port > 65535 {
				return nil, errors.New("StratumSIM returned a listener unsuitable for Pod networking")
			}
			key := fmt.Sprintf("TCP/%d", conn.Port)
			if protocol == "SNMP" || protocol == "BACnet" {
				key = fmt.Sprintf("UDP/%d", conn.Port)
			}
			if protocols[protocol] || listeners[key] {
				return nil, errors.New("StratumSIM returned ambiguous or conflicting runtime listeners")
			}
			protocols[protocol], listeners[key] = true, true
			conn.Protocol = protocol
			// Only a recognized protocol surface belongs in the public result.
			conn.Surface = canonicalProtocol("", conn.Surface)
			device.Connections = append(device.Connections, conn)
		}
		for _, p := range item.Protocols {
			for _, required := range requiredProtocols(p) {
				if !protocols[required] {
					return nil, ErrNotReady
				}
			}
		}
		if len(device.Connections) == 0 {
			return nil, ErrNotReady
		}
		sort.Slice(device.Connections, func(i, j int) bool { return device.Connections[i].Protocol < device.Connections[j].Protocol })
		devices = append(devices, device)
	}
	sort.Slice(devices, func(i, j int) bool { return devices[i].Label < devices[j].Label })
	return devices, nil
}

type currentDeployment struct {
	Loaded     *bool `json:"loaded"`
	Datacenter *struct {
		Description string `json:"description"`
	} `json:"datacenter"`
}

func (current currentDeployment) matches(d *Dataset) bool {
	return current.Loaded != nil && *current.Loaded && current.Datacenter != nil && strings.HasSuffix(current.Datacenter.Description, "\n"+marker(d.identity))
}

func (c *Client) current(ctx context.Context) (currentDeployment, error) {
	var current currentDeployment
	if err := c.request(ctx, http.MethodGet, "/api/v1/deployments/current", nil, &current); err != nil {
		return current, err
	}
	if current.Loaded == nil {
		return current, errors.New("StratumSIM current-deployment response lacks a loaded state")
	}
	return current, nil
}

type simulatorStatus struct {
	Label   string `json:"label"`
	Type    string `json:"equipment_type"`
	Running bool   `json:"running"`
}

func (c *Client) inventory(ctx context.Context) ([]simulatorStatus, error) {
	all := []simulatorStatus{}
	seen := map[string]bool{}
	total := -1
	for page := 1; page <= 501; page++ {
		var result struct {
			Simulators []simulatorStatus `json:"simulators"`
			Total      *int              `json:"total"`
		}
		path := fmt.Sprintf("/api/v1/simulators?page=%d&per_page=200", page)
		if err := c.request(ctx, http.MethodGet, path, nil, &result); err != nil {
			return nil, err
		}
		if result.Total == nil {
			// Older equipment API versions return the complete list without a
			// total. An omission on a later page is never a complete snapshot.
			if page != 1 || len(result.Simulators) > 100_000 {
				return nil, errors.New("StratumSIM inventory pagination changed or is invalid")
			}
			count := len(result.Simulators)
			result.Total = &count
		}
		if *result.Total < 0 || *result.Total > 100_000 || (total != -1 && total != *result.Total) {
			return nil, errors.New("StratumSIM inventory pagination changed or is invalid")
		}
		total = *result.Total
		for _, item := range result.Simulators {
			if !labelPattern.MatchString(item.Label) || !labelPattern.MatchString(item.Type) || seen[item.Label] {
				return nil, errors.New("StratumSIM inventory contains invalid or duplicate identities")
			}
			seen[item.Label] = true
			all = append(all, item)
		}
		if len(all) == total {
			return all, nil
		}
		if len(result.Simulators) == 0 || len(all) > total {
			return nil, errors.New("StratumSIM inventory pagination is inconsistent")
		}
	}
	return nil, errors.New("StratumSIM inventory exceeds the pagination limit")
}

func (c *Client) verify(ctx context.Context, d *Dataset) ([]simulatorStatus, error) {
	current, err := c.current(ctx)
	if err != nil {
		return nil, err
	}
	if !current.matches(d) {
		return nil, ErrDatasetMismatch
	}
	inventory, err := c.inventory(ctx)
	if err != nil {
		return nil, err
	}
	if len(inventory) != len(d.inventory) {
		return nil, ErrDatasetMismatch
	}
	wanted := map[string]string{}
	for _, item := range d.inventory {
		wanted[item.Label] = item.Type
	}
	for _, item := range inventory {
		if wanted[item.Label] != item.Type {
			return nil, ErrDatasetMismatch
		}
	}
	return inventory, nil
}

func validateSelection(d *Dataset, selected []Equipment) error {
	if !d.valid() || len(selected) == 0 {
		return errors.New("a parsed dataset and nonempty equipment selection are required")
	}
	known, seen := map[string]Equipment{}, map[string]bool{}
	for _, item := range d.inventory {
		known[item.Label] = item
	}
	for _, item := range selected {
		original, exists := known[item.Label]
		if !exists || seen[item.Label] || !reflect.DeepEqual(original, item) {
			return errors.New("equipment selection differs from the parsed dataset")
		}
		seen[item.Label] = true
	}
	return nil
}

func indexInventory(items []simulatorStatus) map[string]simulatorStatus {
	result := map[string]simulatorStatus{}
	for _, item := range items {
		result[item.Label] = item
	}
	return result
}

func containingRack(items map[string]Equipment, item Equipment) string {
	for label := item.Label; label != ""; label = items[label].Container {
		e := items[label]
		if e.Type == "rack" || strings.HasSuffix(e.Type, "-rack") {
			return label
		}
	}
	return ""
}

func requiredProtocols(p Protocol) []string {
	if strings.EqualFold(p.Type, "NVOS") {
		result := []string{}
		if p.Port != 0 || p.NVUEPort != 0 {
			result = append(result, "NVUE")
		}
		if p.SSHPort != 0 {
			result = append(result, "SSH/SFTP")
		}
		if p.NMXCPort != 0 && (p.NMXC == nil || p.NMXC.Enabled == nil || *p.NMXC.Enabled) {
			result = append(result, "NMX-C")
		}
		if p.GNMI != nil && p.GNMI.Enabled != nil && *p.GNMI.Enabled {
			result = append(result, "gNMI")
		}
		return result
	}
	return []string{canonicalProtocol(p.Type, "")}
}

func canonicalProtocol(protocol, surface string) string {
	canonical := func(value string) string {
		switch strings.ToLower(value) {
		case "redfish", "bmc.redfish":
			return "Redfish"
		case "nvue":
			return "NVUE"
		case "ssh", "sftp", "ssh/sftp":
			return "SSH/SFTP"
		case "nmxc", "nmx-c":
			return "NMX-C"
		case "gnmi":
			return "gNMI"
		case "snmp":
			return "SNMP"
		case "bacnet":
			return "BACnet"
		}
		return ""
	}
	if result := canonical(surface); result != "" {
		return result
	}
	if result := canonical(protocol); result != "" {
		return result
	}
	if labelPattern.MatchString(protocol) {
		return protocol
	}
	return ""
}

func (c *Client) pause(ctx context.Context) error {
	timer := time.NewTimer(c.options.PollInterval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (c *Client) request(ctx context.Context, method, path string, payload []byte, target any) error {
	ctx, cancel := context.WithTimeout(ctx, c.options.RequestTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(payload))
	if err != nil {
		return errors.New("cannot construct StratumSIM API request")
	}
	request.Header.Set("Accept", "application/json")
	if len(payload) != 0 {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.http.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("StratumSIM API transport failed")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		capability := strings.SplitN(path, "?", 2)[0]
		if response.StatusCode == http.StatusNotFound && (capability == "/api/v1/deployments/current" || capability == "/api/v1/simulators" || capability == "/api/v1/config/load") {
			return ErrUnsupportedAPI
		}
		return fmt.Errorf("StratumSIM API returned HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil || len(data) > maxResponseBytes {
		return errors.New("cannot read a bounded StratumSIM API response")
	}
	var envelope struct {
		Success *bool           `json:"success"`
		Data    json.RawMessage `json:"data"`
	}
	if method == http.MethodGet && path == "/api/v1/health" {
		// Health has a separate version-dependent response schema. Existing
		// StratumSIM deployment probes establish this contract by HTTP status;
		// do not impose the mutation envelope on an otherwise healthy server.
		if json.Unmarshal(data, &envelope) == nil && envelope.Success != nil && !*envelope.Success {
			return errors.New("StratumSIM health explicitly reported failure")
		}
		return nil
	}
	if json.Unmarshal(data, &envelope) != nil || envelope.Success == nil || !*envelope.Success {
		return errors.New("StratumSIM API returned an invalid or unsuccessful response")
	}
	if target != nil && (len(envelope.Data) == 0 || bytes.Equal(envelope.Data, []byte("null")) || json.Unmarshal(envelope.Data, target) != nil) {
		return errors.New("StratumSIM API returned invalid response data")
	}
	return nil
}
