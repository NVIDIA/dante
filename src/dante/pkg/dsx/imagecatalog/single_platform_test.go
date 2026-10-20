// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package imagecatalog

import "testing"

func TestNativePublicationCoversEveryContainerGroup(t *testing.T) {
	guests := map[string]bool{"nico-dpf-build-artifacts": true, "nico-vm-arm64-binaries": true}
	for _, architecture := range []string{"amd64", "arm64"} {
		t.Run(architecture, func(t *testing.T) {
			config := catalogConfig()
			config.Platform = "linux/" + architecture
			native := true
			config.SinglePlatform = &native
			images, err := Inventory(config)
			if err != nil {
				t.Fatal(err)
			}
			groups := map[string]bool{}
			seenGuests := map[string]bool{}
			for _, image := range images {
				groups[image.Group] = true
				if guests[image.Key] {
					seenGuests[image.Key] = true
					if architecture != "arm64" || image.Platform != "linux/arm64" {
						t.Errorf("ARM guest payload leaked into another architecture: %+v", image)
					}
				} else if image.Platform != config.Platform {
					t.Errorf("runnable container has wrong native platform: %+v", image)
				}
				if image.Key == "nico-dpf-ovs-cni" && (image.Source.Repository != "https://github.com/NVIDIA/doca-platform.git" || image.Source.Revision != "8551df0d3ac4ed51a67d4a5148a7646493a30e10") {
					t.Errorf("native CNI does not report its pinned source: %+v", image.Source)
				}
			}
			for _, group := range []string{"nico", "vm-support", "launch-layer", "exchange", "simulators", "rms-tests"} {
				if !groups[group] {
					t.Errorf("native inventory omitted image group %s", group)
				}
			}
			if architecture == "arm64" && len(seenGuests) != len(guests) {
				t.Fatalf("ARM publication lost required guest payloads: %v", seenGuests)
			}
		})
	}
}
