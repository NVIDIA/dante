// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"encoding/json"
	factorytypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
	"testing"
)

func TestRetirementRefusesForeignSiteAndSharedInfrastructure(t *testing.T) {
	r := SiteRetirement{Name: "course-core", SiteID: "972950b5-7706-4a78-9884-600f77c3f942", DatabaseNamespace: "postgres"}
	for _, mode := range []string{"owned", "foreign UUID", "foreign namespace", "protected", "dry-run"} {
		t.Run(mode, func(t *testing.T) {
			k := newCluster()
			owner := Request{Name: r.Name}
			ns := map[string]any{"kind": "Namespace", "metadata": meta(owner, r.Name, "")}
			obj(ns["metadata"])["annotations"] = map[string]any{"dante.nvidia.com/site-id": r.SiteID}
			switch mode {
			case "foreign UUID":
				obj(obj(ns["metadata"])["annotations"])["dante.nvidia.com/site-id"] = "other"
			case "foreign namespace":
				obj(obj(ns["metadata"])["labels"])[ownerKey] = "other"
			}
			k.objects[objectKey("", "namespace", r.Name)] = ns
			request := r
			if mode == "protected" {
				request.Name = "nico-system"
			}
			c := Client{Kube: k, DryRun: mode == "dry-run"}
			err := c.CheckSiteRetirement(context.Background(), request)
			wantError := mode != "owned" && mode != "dry-run"
			if (err != nil) != wantError {
				t.Fatalf("unexpected retirement result: %v", err)
			}
			if k.writes != 0 || len(k.commands) != 0 {
				t.Fatal("preflight mutated infrastructure")
			}
		})
	}
}

func TestReplayResetResolvesOnlyTheCurrentOwnedRegistration(t *testing.T) {
	k := newCluster()
	r := SiteRetirement{Name: "course-core", DatabaseNamespace: "postgres"}
	current := "972950b5-7706-4a78-9884-600f77c3f942"
	ns := map[string]any{"kind": "Namespace", "metadata": meta(Request{Name: r.Name}, r.Name, "")}
	obj(ns["metadata"])["annotations"] = map[string]any{"dante.nvidia.com/site-id": current}
	k.objects[objectKey("", "namespace", r.Name)] = ns
	resolved, err := (Client{Kube: k}).ResolveSiteRetirement(context.Background(), r)
	if err != nil || resolved.SiteID != current {
		t.Fatalf("did not resolve current owned registration: %+v, %v", resolved, err)
	}
	obj(obj(ns["metadata"])["labels"])[ownerKey] = "another-owner"
	if _, err = (Client{Kube: k}).ResolveSiteRetirement(context.Background(), r); err == nil {
		t.Fatal("resolved a foreign site's UUID")
	}
}

func TestRetirementClaimsRequireExactClusterNames(t *testing.T) {
	for _, name := range []string{"pgdata-course-core-pg-0", "pgdata-other-0", "course-core-pg-anything"} {
		raw, _ := json.Marshal(map[string]any{"items": []any{map[string]any{"metadata": map[string]any{"name": name, "labels": map[string]any{"cluster-name": "course-core-pg"}}}}})
		_, err := retirementClaims(raw, "course-core-pg")
		if (err == nil) != (name == "pgdata-course-core-pg-0") {
			t.Fatalf("unexpected claim admission: %s, %v", name, err)
		}
	}
}

type coreReleaseProbe struct {
	*fakeCluster
	status string
	calls  int
}

func (k *coreReleaseProbe) Helm(_ context.Context, _ []byte, args ...string) ([]byte, error) {
	k.calls++
	if args[0] != "status" {
		panic("rerun attempted a Helm migration")
	}
	return []byte(`{"info":{"status":"` + k.status + `"}}`), nil
}
func TestCoreRerunInspectsReleaseWithoutReplayingMigrations(t *testing.T) {
	for _, status := range []string{"deployed", "failed", "pending-upgrade", "different-image"} {
		k := &coreReleaseProbe{fakeCluster: newCluster(), status: status}
		if status == "different-image" {
			k.status = "deployed"
		}
		r := factorytypes.SiteRequest{Name: "course-core", LoopbackNetwork: "10.223.0.0/24", CoreRepository: "example.invalid/nico", CoreTag: "pinned"}
		k.objects[objectKey(r.Name, "deployment", r.Name+"-api")] = map[string]any{"metadata": map[string]any{"annotations": map[string]any{"meta.helm.sh/release-name": r.Name, "meta.helm.sh/release-namespace": r.Name}}}

		image := r.CoreRepository + ":" + r.CoreTag
		if status == "different-image" {
			image = "example.invalid/nico:other"
		}
		k.objects[objectKey(r.Name, "deployment", r.Name+"-api")]["spec"] = map[string]any{"template": map[string]any{"spec": map[string]any{"containers": []any{map[string]any{"name": r.Name + "-api", "image": image}}}}}
		err := (Client{Kube: k}).deployCore(context.Background(), r, nil)
		if (err == nil) != (status == "deployed") || k.calls != 1 {
			t.Fatalf("unexpected Core rerun result: %s, %v", status, err)
		}
	}
}

func TestPreparedDPUInterfacesRefuseForeignNativeIdentity(t *testing.T) {
	host := device{Label: "host"}
	devices := []device{{Label: "dpu", Parent: "host", MAC: "02:00:00:00:00:01", IP: "198.18.0.1", HostMAC: "02:00:00:00:00:02", HostIP: "198.19.0.1"}}
	wanted, err := preparedDPUNICs(host, devices, nil)
	if err != nil || len(wanted) != 2 {
		t.Fatalf("missing prepared declarations: %v", err)
	}
	for _, nic := range wanted {
		if _, present := obj(nic)["primary"]; present {
			t.Fatal("DPU primary behavior must be derived by Core")
		}
	}
	obj(wanted[0])["fixedIp"] = "198.18.0.9"
	if _, err = preparedDPUNICs(host, devices, wanted); err == nil {
		t.Fatal("overwrote a conflicting native DPU interface")
	}
}

func TestRetirementRejectsIncompleteClaimListing(t *testing.T) {
	for _, raw := range []string{`{}`, `{"items":null}`, `{"items":{}}`} {
		if _, err := retirementClaims([]byte(raw), "course-core-pg"); err == nil {
			t.Fatal("accepted incomplete database inventory", raw)
		}
	}
	if claims, err := retirementClaims([]byte(`{"items":[]}`), "course-core-pg"); err != nil || len(claims) != 0 {
		t.Fatal("valid empty inventory rejected", err)
	}
}

func TestRetirementChecksAllFleetAttachmentsBeforeDeleting(t *testing.T) {
	for _, mode := range []string{"owned", "foreign-site", "foreign-owner"} {
		t.Run(mode, func(t *testing.T) {
			k := newCluster()
			r := SiteRetirement{Name: "course-core", SiteID: "972950b5-7706-4a78-9884-600f77c3f942", DatabaseNamespace: "postgres", FleetName: "course-fleet", RMSNamespace: "course-rms", SimulatorNamespace: "course-hardware", SimulatorName: "course-hardware"}
			for _, target := range []struct{ ns, kind, name string }{{r.RMSNamespace, "configmap", r.FleetName}, {r.SimulatorNamespace, "service", r.SimulatorName + "-fleet-runtime"}} {
				metadata := meta(Request{Name: r.FleetName}, target.name, target.ns)
				metadata["annotations"] = map[string]any{"dante.nvidia.com/site-id": r.SiteID}
				if target.kind == "service" && mode == "foreign-site" {
					obj(metadata["annotations"])["dante.nvidia.com/site-id"] = "foreign"
				}
				if target.kind == "service" && mode == "foreign-owner" {
					obj(metadata["labels"])[ownerKey] = "foreign"
				}
				k.objects[objectKey(target.ns, target.kind, target.name)] = map[string]any{"metadata": metadata}
			}
			if err := validateRetirement(r); err != nil {
				t.Fatal(err)
			}
			err := (Client{Kube: k}).retirementAttachments(context.Background(), r, true)
			if (err == nil) != (mode == "owned") {
				t.Fatalf("unexpected ownership outcome %v", err)
			}
			if mode != "owned" && len(k.commands) != 0 {
				t.Fatal("deleted an attachment before checking the full scope")
			}
			if mode == "owned" && len(k.commands) != 2 {
				t.Fatal("did not remove both owned attachments")
			}
		})
	}
}
