// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package chartcache

import (
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/log"
)

func TestCacheEventsAcceptOnlyBoundedArtifactIdentity(t *testing.T) {
	digest := strings.Repeat("a", 64)
	hit := `DANTE_CHART_CACHE {"event":"hit","reference":"oci://nvcr.io/org/team/chart:1.2.3_source.abcd","version":"1.2.3+source.abcd","manifest_digest":"sha256:` + digest + `","package_sha256":"` + digest + `"}`
	miss := `DANTE_CHART_CACHE {"event":"miss","reference":"oci://registry.example:5000/org/chart:1.2.3","version":"1.2.3"}`
	bypass := `DANTE_CHART_CACHE {"event":"bypass","reason":"local_chart"}`
	for _, valid := range []string{hit, miss, bypass} {
		if _, ok := parseCacheEvent([]byte(valid)); !ok {
			t.Fatalf("rejected valid artifact event: %s", valid)
		}
	}
	for _, invalid := range []string{
		`rendered Secret: secret-must-stay-private`,
		strings.Replace(hit, `"event":"hit"`, `"event":"hit","password":"secret-must-stay-private"`, 1),
		strings.Replace(hit, "nvcr.io/org", "user:secret-must-stay-private@nvcr.io/org", 1),
		strings.Replace(hit, `"version":"1.2.3+source.abcd"`, `"version":"not-semver"`, 1),
		strings.Replace(hit, `"manifest_digest":"sha256:`+digest+`"`, `"manifest_digest":"secret-must-stay-private"`, 1),
		strings.Replace(hit, `,"package_sha256":"`+digest+`"`, "", 1),
		strings.Replace(bypass, "local_chart", "secret-must-stay-private", 1),
		bypass + ` {"secret":"secret-must-stay-private"}`,
		bypass + strings.Repeat(" ", 4096),
	} {
		if _, ok := parseCacheEvent([]byte(invalid)); ok {
			t.Fatal("accepted unvalidated diagnostic data")
		}
	}
	log.SetTaskContext("chart-cache-identity", 1)
	defer log.SetTaskContext("", 0)
	RecordEvents([]byte("rendered Secret: secret-must-stay-private\n" + hit + "\n" + miss + "\n" + bypass))
	report := log.GetReport()
	if !strings.Contains(report, "DSX chart cache event=hit") || !strings.Contains(report, "package_sha256="+digest) || strings.Contains(report, "secret-must-stay-private") {
		t.Fatal("artifact identity was lost or private stderr entered the action report")
	}
}
