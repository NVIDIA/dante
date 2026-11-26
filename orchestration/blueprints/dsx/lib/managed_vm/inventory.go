// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package managed_vm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"time"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

// VirtualMachine exposes inventory fields only, never runtime environment,
// disk paths, bootstrap data or credentials returned by the VM daemon.
type VirtualMachine struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Stack         string `json:"stack,omitempty"`
	Role          string `json:"role"`
	State         string `json:"state"`
	Architecture  string `json:"architecture"`
	CPUs          int    `json:"cpus"`
	MemoryMiB     int    `json:"memoryMiB"`
	SerialNumber  string `json:"serialNumber,omitempty"`
	MachineID     string `json:"machineId,omitempty"`
	MachineStatus string `json:"machineStatus,omitempty"`
	JobID         string `json:"jobId,omitempty"`
	DisplayName   string `json:"displayName,omitempty"`
}

type Inventory struct {
	Machines   []VirtualMachine `json:"machines"`
	ObservedAt string           `json:"observedAt"`
	SiteID     string           `json:"siteId,omitempty"`
	NICoError  string           `json:"nicoError,omitempty"`
}

var labVMRole = regexp.MustCompile(`^nico-local-(?:dpf-)?(host|dpu|host-bmc|dpu-bmc)-[0-9]+$`)

// ReadInventory reads the configured daemon state, including machines with no
// launcher job. NICo enrichment is independently fallible and never hides VMs.
func ReadInventory(ctx context.Context, c Config) (Inventory, error) {
	result, err := ReadRuntimeInventory(ctx, c)
	if err != nil {
		return result, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var profile struct {
		SiteID string `json:"siteId"`
	}
	b, err := os.ReadFile(c.ExpectedMachineFile)
	if err != nil || json.Unmarshal(b, &profile) != nil || profile.SiteID == "" {
		result.NICoError = "NICo association unavailable: the Expected Machine profile has no readable site identity."
		return result, nil
	}
	result.SiteID = profile.SiteID
	machines, err := readNICoInventory(ctx, c.RESTURL, profile.SiteID)
	if err != nil {
		result.NICoError = err.Error()
		return result, nil
	}
	bySerial := map[string][]nicoInventoryMachine{}
	for _, m := range machines {
		if m.SerialNumber != "" {
			bySerial[m.SerialNumber] = append(bySerial[m.SerialNumber], m)
		}
	}
	for i := range result.Machines {
		m := &result.Machines[i]
		if matches := bySerial[m.SerialNumber]; len(matches) == 1 {
			m.MachineID, m.MachineStatus = matches[0].ID, matches[0].Status
		} else if len(matches) > 1 {
			m.MachineStatus = "Ambiguous identity"
		}
	}
	return result, nil
}

// ReadRuntimeInventory remains available when NICo is stopped or unreachable.
func ReadRuntimeInventory(ctx context.Context, c Config) (Inventory, error) {
	result := Inventory{Machines: []VirtualMachine{}}
	if dante_exec.DefaultExecMode == "dry-run" {
		return result, fmt.Errorf("live VM inventory is unavailable in dry-run mode")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := dante_exec.CommandContext(ctx, filepath.Join(c.WorkingDirectory, "bin", "vm"), "--state-dir", filepath.Join(c.WorkingDirectory, "state"), "ps", "--format", "json")
	cmd.Env = append(os.Environ(), "XDG_RUNTIME_DIR="+c.RuntimeDirectory)
	b, err := cmd.Output()
	if err != nil {
		return result, fmt.Errorf("could not read the configured VM runtime; check its daemon and access permissions")
	}
	result.Machines, err = decodeVirtualMachines(b)
	if err != nil {
		return result, err
	}
	result.ObservedAt = time.Now().UTC().Format(time.RFC3339)
	return result, nil
}

func decodeVirtualMachines(b []byte) ([]VirtualMachine, error) {
	var data struct {
		Machines *[]struct {
			ID        string `json:"id"`
			Name      string `json:"name"`
			Stack     string `json:"stack"`
			State     string `json:"state"`
			Arch      string `json:"arch"`
			CPUs      int    `json:"cpus"`
			MemoryMiB int    `json:"memory_mib"`
			Serial    string `json:"smbios_serial"`
		} `json:"machines"`
	}
	if json.Unmarshal(b, &data) != nil || data.Machines == nil {
		return nil, fmt.Errorf("VM runtime returned invalid inventory")
	}
	result := make([]VirtualMachine, 0, len(*data.Machines))
	seen := map[string]bool{}
	for _, m := range *data.Machines {
		if m.ID == "" || m.Name == "" || seen[m.ID] {
			return nil, fmt.Errorf("VM runtime returned invalid or duplicate identities")
		}
		seen[m.ID] = true
		role := "vm"
		if match := labVMRole.FindStringSubmatch(m.Name); match != nil {
			role = match[1]
		}
		result = append(result, VirtualMachine{ID: m.ID, Name: m.Name, Stack: m.Stack, Role: role, State: m.State, Architecture: m.Arch, CPUs: m.CPUs, MemoryMiB: m.MemoryMiB, SerialNumber: m.Serial})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result, nil
}

type nicoInventoryMachine struct {
	ID           string `json:"id"`
	SiteID       string `json:"siteId"`
	SerialNumber string `json:"serialNumber"`
	Status       string `json:"status"`
}

func readNICoInventory(ctx context.Context, base, site string) ([]nicoInventoryMachine, error) {
	client := dante_exec.NewHTTPClient(&http.Client{Timeout: 10 * time.Second})
	var all []nicoInventoryMachine
	seen := map[string]bool{}
	for page := 1; page <= 100; page++ {
		query := url.Values{"siteId": {site}, "pageSize": {"100"}, "pageNumber": {strconv.Itoa(page)}}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/machine?"+query.Encode(), nil)
		if err != nil {
			return nil, fmt.Errorf("NICo association unavailable: invalid REST endpoint")
		}
		r, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("NICo association unavailable: REST inventory could not be reached")
		}
		var records []nicoInventoryMachine
		err = json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&records)
		_ = r.Body.Close()
		if r.StatusCode != http.StatusOK || err != nil || records == nil {
			return nil, fmt.Errorf("NICo association unavailable: invalid inventory response (HTTP %d)", r.StatusCode)
		}
		for _, m := range records {
			if m.ID == "" || seen[m.ID] || m.SiteID != site {
				return nil, fmt.Errorf("NICo association unavailable: duplicate or out-of-scope machine identity")
			}
			seen[m.ID] = true
			all = append(all, m)
		}
		// Follow explicit pagination even if REST limits the requested page size.
		var pagination struct {
			Total      *int `json:"total"`
			PageNumber int  `json:"pageNumber"`
		}
		if encoded := r.Header.Get("X-Pagination"); encoded != "" {
			if json.Unmarshal([]byte(encoded), &pagination) != nil || (pagination.PageNumber != 0 && pagination.PageNumber != page) {
				return nil, fmt.Errorf("NICo association unavailable: invalid pagination")
			}
		}
		if pagination.Total != nil {
			if len(all) >= *pagination.Total {
				return all, nil
			}
			if len(records) == 0 {
				return nil, fmt.Errorf("NICo association unavailable: incomplete inventory")
			}
		} else if len(records) < 100 {
			return all, nil
		}
	}
	return nil, fmt.Errorf("NICo association unavailable: inventory pagination exceeded its limit")
}
