// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/chartcache"
	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
)

var pristineChartRoots = []string{
	"examples/nico-local-dpf/src/hbn-chart",
	"examples/nico-local-dpf/src/dpu-hardware-chart",
}

// DPFPristineChartArchive exports only the embedded HBN and hardware chart trees,
// including bundled subcharts, using their original relative snapshot paths.
// It never reads a runtime workspace or generated site values.
func DPFPristineChartArchive() ([]byte, error) {
	payload, _, err := referenceArchive()
	if err != nil {
		return nil, err
	}
	compressed, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	defer compressed.Close()
	input := tar.NewReader(compressed)
	var buffer bytes.Buffer
	zip := gzip.NewWriter(&buffer)
	output := tar.NewWriter(zip)
	for {
		header, err := input.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		selected := false
		for _, root := range pristineChartRoots {
			selected = selected || strings.HasPrefix(header.Name, root+"/")
		}
		if !selected {
			continue
		}
		if err := output.WriteHeader(header); err != nil {
			return nil, err
		}
		if _, err := io.Copy(output, input); err != nil {
			return nil, err
		}
	}
	if err := output.Close(); err != nil {
		return nil, err
	}
	if err := zip.Close(); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

// DPFPrepareChartCacheScript hydrates only pristine chart trees after the adapter
// copies its snapshot. Other runtime files and generated configuration remain
// owned by the existing adapter.
func DPFPrepareChartCacheScript(script, workingDirectory string, config charttypes.Config) (string, map[string]string, error) {
	if !config.IsEnabled() {
		return chartcache.WrapScript(script, config)
	}
	const marker = "python3 \"$snapshot/dante/configure.py\" \"$runtime\" \"$snapshot\"\n"
	if strings.Count(script, marker) != 1 {
		return "", nil, fmt.Errorf("DPF chart hydration requires the known snapshot-copy step")
	}
	commands := ""
	for _, root := range pristineChartRoots {
		commands += chartcache.HydrationCommand(path.Join(workingDirectory, "dpf/runtime/source", root))
	}
	script = strings.Replace(script, marker, marker+commands, 1)
	return chartcache.WrapScript(script, config)
}
