// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package chartcache

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	"github.com/nvidia/dante/src/dante/pkg/log"
)

type cacheEvent struct {
	Event          string `json:"event"`
	Reference      string `json:"reference,omitempty"`
	Version        string `json:"version,omitempty"`
	Reason         string `json:"reason,omitempty"`
	ManifestDigest string `json:"manifest_digest,omitempty"`
	PackageSHA256  string `json:"package_sha256,omitempty"`
}

var eventSHA256 = regexp.MustCompile(`^[0-9a-f]{64}$`)

func parseCacheEvent(line []byte) (cacheEvent, bool) {
	var event cacheEvent
	const prefix = "DANTE_CHART_CACHE "
	if len(line) > 4096 || !bytes.HasPrefix(line, []byte(prefix)) {
		return event, false
	}
	decoder := json.NewDecoder(bytes.NewReader(line[len(prefix):]))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&event) != nil || decoder.Decode(new(any)) != io.EOF {
		return event, false
	}
	if event.Event == "bypass" {
		switch event.Reason {
		case "chart_disabled", "registry_disabled", "no_repository", "local_chart", "explicit_source":
			return event, event.Reference == "" && event.Version == "" && event.ManifestDigest == "" && event.PackageSHA256 == ""
		default:
			return event, false
		}
	}
	if (event.Event != "hit" && event.Event != "miss") || event.Reason != "" || event.Version == "" {
		return event, false
	}
	suffix := ":" + strings.ReplaceAll(event.Version, "+", "_")
	if !strings.HasSuffix(event.Reference, suffix) {
		return event, false
	}
	base := strings.TrimSuffix(event.Reference, suffix)
	slash := strings.LastIndexByte(base, '/')
	if slash < len("oci://") || !strings.HasPrefix(base, "oci://") {
		return event, false
	}
	resolved, _, err := (types.Config{Repository: base[:slash]}).Resolve(base[slash+1:], event.Version)
	if err != nil || resolved != base {
		return event, false
	}
	if event.ManifestDigest != "" && (!strings.HasPrefix(event.ManifestDigest, "sha256:") || !eventSHA256.MatchString(strings.TrimPrefix(event.ManifestDigest, "sha256:"))) {
		return event, false
	}
	if event.PackageSHA256 != "" && !eventSHA256.MatchString(event.PackageSHA256) {
		return event, false
	}
	if event.Event == "hit" && event.PackageSHA256 == "" {
		return event, false
	}
	return event, event.Event != "miss" || (event.ManifestDigest == "" && event.PackageSHA256 == "")
}

// RecordEvents forwards only validated chart-cache identity records. Other
// Helm stderr may contain private values and must remain withheld by callers.
func RecordEvents(stderr []byte) {
	for _, line := range bytes.Split(stderr, []byte{'\n'}) {
		event, ok := parseCacheEvent(line)
		if !ok {
			continue
		}
		args := []any{"event", event.Event}
		for _, field := range [][2]string{{"reference", event.Reference}, {"version", event.Version}, {"reason", event.Reason}, {"manifest_digest", event.ManifestDigest}, {"package_sha256", event.PackageSHA256}} {
			if field[1] != "" {
				args = append(args, field[0], field[1])
			}
		}
		log.Info("DSX chart cache", args...)
	}
}
