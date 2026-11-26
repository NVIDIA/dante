// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"

	dataset_types "github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/dataset"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"golang.org/x/sync/errgroup"
)

type StratumSIMDatasetHardware = dataset_types.Hardware
type StratumSIMDatasetSystem = dataset_types.System

// InspectStratumSIMDatasetModel keeps dry-run planning in the client. Without
// runtime Redfish evidence it reports a plan, never fabricated device identities.
func (c Client) InspectStratumSIMDatasetModel(ctx context.Context, endpoint string, manifest StratumSIMDataset, selected []StratumSIMDatasetEquipment) (*dataset_types.Compatibility, error) {
	report := &dataset_types.Compatibility{SHA256: manifest.SHA256}
	var err error
	report.Hardware, err = c.observeStratumSIMDatasetHardwarePhase(ctx, endpoint, selected, "initial-model")
	if err != nil {
		return report, err
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		report.Planned = true
		return report, dante_exec.RecordActionEvent("nico plan dataset enrollment and UI verification", map[string]any{
			"equipment_count": len(selected), "requires_live_redfish": true,
			"phases": []string{"identity routing", "native DHCP/PXE", "expected inventory", "per-host Scout", "NICo REST logical resources", "rack component verification"},
		})
	}
	report.Issues = StratumSIMDatasetCompatibility(report.Hardware)
	report.Model, err = ModelStratumSIMDataset(manifest, report.Hardware)
	if err == nil && len(report.Model.Devices) == 0 {
		err = fmt.Errorf("selected dataset has no observable Redfish devices")
	}
	return report, err
}

// ValidateStratumSIMDatasetEnrollment does not promote planned results to live
// evidence. A saved dry-run report cannot satisfy a standard-mode readiness gate.
func ValidateStratumSIMDatasetEnrollment(report *dataset_types.Compatibility) error {
	if dante_exec.DefaultExecMode == "dry-run" {
		return dante_exec.RecordActionEvent("nico plan managed dataset and UI readiness checks", nil)
	}
	if report == nil || report.Planned || report.Enrollment == nil || !report.Enrollment.ManagedVerified || !report.Enrollment.UIVerified {
		return fmt.Errorf("dataset loading and protocol inspection do not establish NICo readiness; per-device host topology and NICo linkage verification are required")
	}
	return nil
}

// StratumSIMDatasetCompatibility reports source-inventory gaps before any NICo
// registration. In particular an accelerator baseboard is not a complete host.
func StratumSIMDatasetCompatibility(hardware []StratumSIMDatasetHardware) []string {
	issues := []string{}
	macOwners := map[string]string{}
	uuids := map[string]string{}
	for _, item := range hardware {
		if item.Error != "" {
			issues = append(issues, item.Error)
			continue
		}
		if len(item.BMCMACs) == 0 {
			issues = append(issues, item.Label+": no BMC MAC")
		}
		for _, mac := range item.BMCMACs {
			if !nico.ValidMACAddress(mac) {
				issues = append(issues, item.Label+": invalid BMC MAC")
				continue
			}
			mac = strings.ToLower(mac)
			if owner := macOwners[mac]; owner != "" && owner != item.Label {
				issues = append(issues, item.Label+": BMC MAC duplicates "+owner)
			}
			macOwners[mac] = item.Label
		}
		if !strings.Contains(item.Type, "compute") && item.Type != "dgx-h100" {
			continue
		}
		if len(item.Systems) == 0 {
			issues = append(issues, item.Label+": no Redfish Systems")
		}
		for _, system := range item.Systems {
			if system.UUID == "" {
				issues = append(issues, item.Label+": system "+system.URI+" has no UUID")
			} else if owner := uuids[system.UUID]; owner != "" {
				issues = append(issues, item.Label+": system UUID duplicates "+owner)
			} else {
				uuids[system.UUID] = item.Label
			}
			if system.Serial == "" {
				issues = append(issues, item.Label+": system has no serial")
			}
			if len(system.HostMACs) == 0 {
				issues = append(issues, item.Label+": system "+system.URI+" has no host NICs; host topology must be supplied or explicitly modeled")
			}
		}
	}
	return issues
}

const stratumSIMDatasetIOWorkers = 20

// forEachStratumSIMDatasetItem bounds independent dataset IO and joins all
// workers on failure. It never retries an operation with an uncertain outcome.
func forEachStratumSIMDatasetItem(ctx context.Context, count int, operation func(context.Context, int) error) error {
	return forEachStratumSIMDatasetWorker(ctx, count, datasetWorkers(ctx, stratumSIMDatasetIOWorkers, 64), operation)
}

func forEachStratumSIMDatasetWorker(ctx context.Context, count, workers int, operation func(context.Context, int) error) error {
	group, workCtx := errgroup.WithContext(ctx)
	group.SetLimit(workers)
	for index := 0; index < count; index++ {
		if workCtx.Err() != nil {
			break
		}
		group.Go(func() error {
			if err := workCtx.Err(); err != nil {
				return err
			}
			return operation(workCtx, index)
		})
	}
	if err := group.Wait(); err != nil {
		return err
	}
	return ctx.Err()
}

// ObserveStratumSIMDatasetHardware enumerates actual Redfish Systems rather
// than inventing a DGX system or treating every compute tray as one host.
func (c Client) ObserveStratumSIMDatasetHardware(ctx context.Context, endpoint string, selected []StratumSIMDatasetEquipment) ([]StratumSIMDatasetHardware, error) {
	return c.observeStratumSIMDatasetHardwarePhase(ctx, endpoint, selected, "post-networking")
}

// RefreshStratumSIMDatasetHardware re-inspects hosts because networking adds
// their boot NICs. For unchanged non-host configuration it refreshes every
// listener and recorded identity leaf instead of traversing NIC collections
// again. Changed identities or absent run-local evidence require a full probe.
func (c Client) RefreshStratumSIMDatasetHardware(ctx context.Context, endpoint string, selected []StratumSIMDatasetEquipment, previous []StratumSIMDatasetHardware) ([]StratumSIMDatasetHardware, error) {
	if dante_exec.DefaultExecMode == "dry-run" {
		return nil, dante_exec.RecordActionEvent("stratumsim plan targeted post-networking hardware refresh", map[string]any{"equipment_count": len(selected)})
	}
	byLabel := map[string]StratumSIMDatasetHardware{}
	for _, item := range previous {
		if _, exists := byLabel[item.Label]; exists {
			return nil, fmt.Errorf("duplicate prior dataset observation %s", item.Label)
		}
		byLabel[item.Label] = item
	}
	observed := make([][]StratumSIMDatasetHardware, len(selected))
	var completed, full, refreshed atomic.Int64
	started := time.Now()
	err := forEachStratumSIMDatasetItem(ctx, len(selected), func(ctx context.Context, i int) error {
		item := selected[i]
		old, exists := byLabel[item.Label]
		reuse := exists && old.Type == item.Type && old.Error == "" && len(old.IdentityResources) > 0 && item.Enabled && !strings.Contains(item.Type, "compute") && item.Type != "dgx-h100"
		if reuse {
			if err := readStratumSIMDatasetListener(ctx, endpoint, item.Label, &old); err != nil {
				return err
			}
			for path, identity := range old.IdentityResources {
				var current map[string]json.RawMessage
				if err := readStratumSIMDatasetRedfish(ctx, endpoint, item.Label, path, &current); err != nil {
					return err
				}
				actual := map[string]string{}
				for key := range identity {
					var value string
					// Match the initial string-field decode: an omitted optional
					// identity is empty, not malformed JSON. A formerly populated
					// field disappearing still fails the comparison below.
					if raw, present := current[key]; present {
						if err := json.Unmarshal(raw, &value); err != nil {
							reuse = false
							break
						}
					}
					actual[key] = value
				}
				if !reflect.DeepEqual(actual, identity) {
					reuse = false
					break
				}
			}
		}
		if reuse {
			observed[i] = []StratumSIMDatasetHardware{old}
			refreshed.Add(1)
		} else {
			var err error
			observed[i], err = c.observeStratumSIMDatasetHardware(ctx, endpoint, selected[i:i+1])
			if err != nil {
				return err
			}
			full.Add(1)
		}
		count := completed.Add(1)
		if count%128 == 0 || count == int64(len(selected)) {
			log.Notice("Dataset hardware refresh progress", "phase", "post-networking", "inspected_equipment", count, "selected_equipment", len(selected), "full_probes", full.Load(), "identity_refreshes", refreshed.Load(), "elapsed_seconds", time.Since(started).Seconds())
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	result := []StratumSIMDatasetHardware{}
	for _, items := range observed {
		result = append(result, items...)
	}
	return result, nil
}

func (c Client) observeStratumSIMDatasetHardwarePhase(ctx context.Context, endpoint string, selected []StratumSIMDatasetEquipment, phase string) ([]StratumSIMDatasetHardware, error) {
	if dante_exec.DefaultExecMode == "dry-run" || len(selected) < 2 {
		return c.observeStratumSIMDatasetHardware(ctx, endpoint, selected)
	}
	started := time.Now()
	log.Notice("Dataset hardware inspection started", "phase", phase, "selected_equipment", len(selected), "workers", datasetWorkers(ctx, stratumSIMDatasetIOWorkers, 64))
	observations := make([][]StratumSIMDatasetHardware, len(selected))
	var completed atomic.Int64
	err := forEachStratumSIMDatasetItem(ctx, len(selected), func(workCtx context.Context, index int) error {
		var err error
		observations[index], err = c.observeStratumSIMDatasetHardware(workCtx, endpoint, selected[index:index+1])
		if err == nil {
			count := completed.Add(1)
			if count%128 == 0 || count == int64(len(selected)) {
				log.Notice("Dataset hardware inspection progress", "phase", phase, "inspected_equipment", count, "selected_equipment", len(selected), "elapsed_seconds", time.Since(started).Seconds())
			}
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	var result []StratumSIMDatasetHardware
	for _, observation := range observations {
		result = append(result, observation...)
	}
	return result, nil
}

func (c Client) observeStratumSIMDatasetHardware(ctx context.Context, endpoint string, selected []StratumSIMDatasetEquipment) ([]StratumSIMDatasetHardware, error) {
	var result []StratumSIMDatasetHardware
	if dante_exec.DefaultExecMode == "dry-run" {
		return result, dante_exec.RecordActionEvent("stratumsim inspect selected Redfish systems", map[string]any{"equipment_count": len(selected)})
	}
	for _, item := range selected {
		redfish := false
		for _, protocol := range item.Protocols {
			if protocol.Type == "Redfish" {
				redfish = true
			}
		}
		if !redfish || !item.Enabled {
			continue
		}
		observed := StratumSIMDatasetHardware{Label: item.Label, Type: item.Type, Systems: []StratumSIMDatasetSystem{}, BMCMACs: []string{}, IdentityResources: map[string]map[string]string{}}
		if err := readStratumSIMDatasetListener(ctx, endpoint, item.Label, &observed); err != nil {
			return result, err
		}
		read := func(path string, target any) error {
			return readStratumSIMDatasetRedfish(ctx, endpoint, item.Label, path, target)
		}
		members := func(path string) ([]string, error) {
			var collection struct {
				Members []struct {
					URI string `json:"@odata.id"`
				} `json:"Members"`
			}
			if err := read(path, &collection); err != nil {
				return nil, err
			}
			uris := []string{}
			for _, member := range collection.Members {
				if !strings.HasPrefix(member.URI, "/redfish/v1/") {
					return nil, fmt.Errorf("nonlocal Redfish member URI")
				}
				uris = append(uris, member.URI)
			}
			return uris, nil
		}
		macs := func(path string) ([]string, error) {
			uris, err := members(path)
			if err != nil {
				return nil, err
			}
			values := []string{}
			for _, uri := range uris {
				var iface struct {
					MAC string `json:"MACAddress"`
				}
				if err := read(uri, &iface); err != nil {
					return nil, err
				}
				if iface.MAC != "" {
					observed.IdentityResources[uri] = map[string]string{"MACAddress": iface.MAC}
					values = append(values, strings.ToLower(iface.MAC))
				}
			}
			return values, nil
		}
		systemURIs, err := members("/redfish/v1/Systems")
		if err == nil {
			for _, uri := range systemURIs {
				var system struct {
					UUID     string `json:"UUID"`
					Serial   string `json:"SerialNumber"`
					Model    string `json:"Model"`
					Ethernet struct {
						URI string `json:"@odata.id"`
					} `json:"EthernetInterfaces"`
				}
				if err = read(uri, &system); err != nil {
					break
				}
				host := StratumSIMDatasetSystem{URI: uri, UUID: system.UUID, Serial: system.Serial, Model: system.Model, HostMACs: []string{}}
				observed.IdentityResources[uri] = map[string]string{"UUID": system.UUID, "SerialNumber": system.Serial, "Model": system.Model}
				if system.Ethernet.URI != "" {
					host.HostMACs, err = macs(system.Ethernet.URI)
					if err != nil {
						break
					}
				}
				observed.Systems = append(observed.Systems, host)
			}
		}
		if err == nil {
			var managers []string
			managers, err = members("/redfish/v1/Managers")
			if err == nil {
				for _, uri := range managers {
					values, e := macs(strings.TrimRight(uri, "/") + "/EthernetInterfaces")
					if e != nil {
						err = e
						break
					}
					observed.BMCMACs = append(observed.BMCMACs, values...)
				}
			}
		}
		if err != nil {
			observed.Error = err.Error()
		}
		result = append(result, observed)
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
	}
	return result, nil
}

func readStratumSIMDatasetListener(ctx context.Context, endpoint, label string, observed *StratumSIMDatasetHardware) error {
	var runtime struct {
		Connections []struct {
			Protocol string `json:"protocol"`
			Address  string `json:"address"`
			Port     int    `json:"port"`
			State    string `json:"state"`
		} `json:"connections"`
	}
	if err := stratumSIMNativeJSON(ctx, endpoint, http.MethodGet, "/api/v1/simulators/"+url.PathEscape(label), nil, &runtime); err != nil {
		return fmt.Errorf("observe runtime listener for %s: %w", label, err)
	}
	observed.RedfishPort, observed.RedfishAddress = 0, ""
	for _, connection := range runtime.Connections {
		if connection.Protocol == "Redfish" && connection.State == "available" {
			if observed.RedfishPort != 0 {
				return fmt.Errorf("dataset equipment %s reports ambiguous runtime Redfish listeners", label)
			}
			observed.RedfishPort, observed.RedfishAddress = connection.Port, connection.Address
		}
	}
	if observed.RedfishPort < 1 || observed.RedfishPort > 65535 {
		return fmt.Errorf("dataset equipment %s has no available runtime Redfish listener", label)
	}
	return nil
}

func readStratumSIMDatasetRedfish(ctx context.Context, endpoint, label, path string, target any) error {
	base, err := url.Parse(endpoint)
	if err != nil || base.User != nil || base.RawQuery != "" || base.Fragment != "" || base.Scheme != "http" || (base.Hostname() != "localhost" && base.Hostname() != "127.0.0.1" && base.Hostname() != "::1") {
		return fmt.Errorf("dataset observation requires a private loopback API endpoint")
	}
	if !strings.HasPrefix(path, "/redfish/v1/") || strings.Contains(path, "..") {
		return fmt.Errorf("invalid dataset Redfish resource path")
	}
	address := strings.TrimRight(endpoint, "/") + "/api/v1/simulators/" + url.PathEscape(label) + "/redfish-proxy?" + url.Values{"path": []string{path}}.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return fmt.Errorf("dataset Redfish redirect refused") }}
	for attempt := 1; attempt <= 3; attempt++ {
		response, readErr := client.Do(request)
		retryable := readErr != nil
		if readErr == nil {
			if response.StatusCode == http.StatusOK {
				readErr = json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(target)
				response.Body.Close()
				return readErr
			}
			readErr = fmt.Errorf("equipment %s Redfish %s returned HTTP %d", label, path, response.StatusCode)
			// The native proxy can briefly return 404 while a running
			// simulator's Redfish resource or connection becomes available.
			// Retry reads only; a persistent absence still fails inspection.
			retryable = response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusTooManyRequests || response.StatusCode == http.StatusBadGateway || response.StatusCode == http.StatusServiceUnavailable || response.StatusCode == http.StatusGatewayTimeout
			response.Body.Close()
		}
		if !retryable || attempt == 3 || ctx.Err() != nil {
			return readErr
		}
		log.Warn("Retrying dataset Redfish observation", "equipment", label, "path", path, "attempt", attempt)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt) * 500 * time.Millisecond):
		}
	}
	return fmt.Errorf("dataset Redfish observation retries exhausted")
}
