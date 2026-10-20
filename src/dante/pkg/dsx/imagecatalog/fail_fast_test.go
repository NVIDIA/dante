// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package imagecatalog

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecatalog/types"
)

func TestPublicationGroupFailurePolicyPreservesProgress(t *testing.T) {
	enabled, disabled := true, false
	for _, test := range []struct {
		name     string
		failFast *bool
		wantStop bool
	}{
		{name: "default-continues"},
		{name: "explicit-false-continues", failFast: &disabled},
		{name: "fail-fast-stops", failFast: &enabled, wantStop: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			config := catalogConfig()
			config.WorkDir = t.TempDir()
			config.Groups = []string{"exchange", "launch-layer", "simulators"}
			config.FailFast = test.failFast
			config, err := normalize(config)
			if err != nil {
				t.Fatal(err)
			}
			images, err := Inventory(config)
			if err != nil {
				t.Fatal(err)
			}
			failure := errors.New("source lookup failed after one verified publication")
			var calls []string
			result, err := publishGroups(context.Background(), config, types.Result{Images: images, Failures: map[string]string{}},
				func(_ context.Context, _ types.Config, group string, progress *types.Result) error {
					calls = append(calls, group)
					if group == "launch-layer" {
						for index := range progress.Images {
							if progress.Images[index].Key == "mono-settings" {
								progress.Images[index].Status = "available"
							}
						}
						return failure
					}
					return nil
				})
			wantCalls := config.Groups
			wantLaterStatus := "available"
			if test.wantStop {
				wantCalls = config.Groups[:2]
				wantLaterStatus = "skipped"
			}
			if !reflect.DeepEqual(calls, wantCalls) || !errors.Is(err, failure) || result.Complete || result.Planned {
				t.Fatalf("calls=%v result=%+v error=%v", calls, result, err)
			}
			if len(result.Failures) != 1 || result.Failures["launch-layer"] != failure.Error() {
				t.Fatalf("original failure was lost: %+v", result.Failures)
			}
			for _, image := range result.Images {
				want := "unverified"
				if image.Group == "exchange" || image.Key == "mono-settings" {
					want = "available"
				} else if image.Group == "simulators" {
					want = wantLaterStatus
				}
				if image.Status != want {
					t.Errorf("%s status=%s want %s", image.Key, image.Status, want)
				}
			}
			raw, err := os.ReadFile(filepath.Join(config.WorkDir, "publication.json"))
			if err != nil {
				t.Fatal(err)
			}
			var saved types.Result
			if err := json.Unmarshal(raw, &saved); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(saved, result) {
				t.Fatalf("saved report lost publication progress: %+v", saved)
			}
		})
	}
}
