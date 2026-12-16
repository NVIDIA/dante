// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type receiptCluster struct {
	*fakeCluster
	pod map[string]any
}

func (k *receiptCluster) Kubectl(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	if len(args) > 1 && args[0] == "get" && args[1] == "pods" {
		return json.Marshal(map[string]any{"items": []any{k.pod}})
	}
	return k.fakeCluster.Kubectl(ctx, input, args...)
}

func receiptFixture(t *testing.T) (Client, Request, plan, *receiptCluster) {
	t.Helper()
	r, sim, _ := prepared(t)
	r.HardwareBootReceiptSecret = "receipt-source-token"
	r.ValidationCatalogTag = "stratumsim-workshop"
	sim.APIURL = "http://192.0.2.7:8088"
	p := plan{Simulator: sim, Fingerprint: "same-admitted-inventory", Devices: []device{{Label: "host-z", Kind: "gb200-compute-tray", HostMAC: "02:00:00:00:00:01"}, {Label: "dpu-z", Kind: "bluefield-dpu", Parent: "host-z"}}}
	k := &receiptCluster{fakeCluster: newCluster()}
	k.pod = map[string]any{
		"metadata": map[string]any{"name": "hardware-pod", "namespace": sim.Namespace, "uid": "producer-uid", "labels": map[string]any{"app.kubernetes.io/managed-by": "DANTE", "dante.nvidia.com/stratumsim": sim.Name}, "annotations": map[string]any{"dante.nvidia.com/dataset-sha256": sim.DatasetSHA256}},
		"status":   map[string]any{"phase": "Running", "conditions": []any{map[string]any{"type": "Ready", "status": "True"}}},
		"spec": map[string]any{
			"volumes":    []any{map[string]any{"name": "auth", "secret": map[string]any{"secretName": r.HardwareBootReceiptSecret, "items": []any{map[string]any{"key": "token", "path": "token"}}}}},
			"containers": []any{map[string]any{"name": "stratumsim", "env": []any{map[string]any{"name": "STRATUMSIM_BOOT_RECEIPT_TOKEN_FILE", "value": "/receipt/token"}, map[string]any{"name": "STRATUMSIM_BOOT_RECEIPT_SOURCE_ID", "valueFrom": map[string]any{"fieldRef": map[string]any{"fieldPath": "metadata.uid"}}}}, "volumeMounts": []any{map[string]any{"name": "auth", "mountPath": "/receipt", "readOnly": true}}}},
		},
	}
	k.objects[objectKey(sim.Namespace, "pod", "hardware-pod")] = copyObject(k.pod)
	k.objects[objectKey(sim.Namespace, "secret", r.HardwareBootReceiptSecret)] = map[string]any{"metadata": map[string]any{"name": r.HardwareBootReceiptSecret, "namespace": sim.Namespace, "uid": "source-secret-uid", "resourceVersion": "3"}, "data": map[string]any{"token": base64.StdEncoding.EncodeToString([]byte(strings.Repeat("test-token", 4)))}}
	c := Client{Kube: k, HTTP: &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.URL.String() != sim.APIURL+"/api/v1/datacenter/inventory" {
			t.Fatal("unexpected receipt source request", req.Method, req.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":{"loaded":true,"inventory":{"static_revision":"sha256:` + strings.Repeat("a", 64) + `","deployment_generation":1}}}`))}, nil
	})}}
	return c, r, p, k
}

func TestBootReceiptBindingPreservesProducerGenerationAndSeparatesSecret(t *testing.T) {
	c, r, p, k := receiptFixture(t)
	result, err := c.prepareBootReceiptRuntime(context.Background(), r, p)
	if err != nil {
		t.Fatal(err)
	}
	if k.writes != 0 || len(result.resources) != 2 {
		t.Fatal("binding preparation must finish before writes")
	}
	var binding map[string]any
	if err := json.Unmarshal([]byte(result.binding), &binding); err != nil {
		t.Fatal(err)
	}
	if binding["deployment_generation"] != float64(1) || binding["source_id"] != "producer-uid" || obj(array(binding["hosts"])[0])["host_pf_mac"] != "02:00:00:00:00:01" {
		t.Fatal("producer authority was rewritten", binding)
	}
	for _, resource := range result.resources {
		if resource["kind"] == "ConfigMap" {
			data, _ := json.Marshal(resource)
			if strings.Contains(string(data), "token") || strings.Contains(string(data), "test-token") {
				t.Fatal("public receipt binding contains credential data")
			}
		}
	}
}

func TestBootReceiptBindingStopsOnStaleSourceOrForeignCopyBeforeWrites(t *testing.T) {
	for _, mode := range []string{"changed-pod", "foreign-secret", "wrong-dataset", "wrong-token-source"} {
		t.Run(mode, func(t *testing.T) {
			c, r, p, k := receiptFixture(t)
			switch mode {
			case "changed-pod":
				obj(k.objects[objectKey(p.Simulator.Namespace, "pod", "hardware-pod")]["metadata"])["uid"] = "replacement-uid"
			case "foreign-secret":
				k.objects[objectKey(r.Namespace, "secret", r.Name+"-boot-receipts")] = map[string]any{"metadata": map[string]any{"labels": map[string]any{ownerKey: "somebody-else"}}}
			case "wrong-dataset":
				obj(obj(k.pod["metadata"])["annotations"])["dante.nvidia.com/dataset-sha256"] = "another-dataset"
			case "wrong-token-source":
				obj(array(obj(k.pod["spec"])["volumes"])[0])["secret"] = map[string]any{"secretName": "unrelated-secret"}
			}
			if _, err := c.prepareBootReceiptRuntime(context.Background(), r, p); err == nil || k.writes != 0 {
				t.Fatal("invalid source accepted or wrote resources", mode, err)
			}
		})
	}
}

func TestBootReceiptBindingDryRunDoesNotReadCredentials(t *testing.T) {
	c := Client{DryRun: true}
	if _, err := c.prepareBootReceiptRuntime(context.Background(), Request{HardwareBootReceiptSecret: "unused"}, plan{}); err != nil {
		t.Fatal(err)
	}
}

func TestBootReceiptRuntimeMountsDoNotRewriteAdmittedPayload(t *testing.T) {
	c, r, p, k := receiptFixture(t)
	seedScoutRuntime(k.fakeCluster, r)
	payload := `{"equipment":[],"metadata":{"name":"existing-admitted-payload"}}`
	digest := scoutPayloadDigest([]byte(payload))
	ca, err := c.scoutCADigest(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	cm := map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "metadata": meta(r, r.Name+"-scout-config", r.Namespace), "data": map[string]any{"config.json": payload}}
	obj(cm["metadata"])["annotations"] = map[string]any{fingerprintKey: p.Fingerprint, "dante.nvidia.com/scout-config-sha256": digest, "dante.nvidia.com/scout-ca-sha256": ca}
	key := objectKey(r.Namespace, "configmap", r.Name+"-scout-config")
	k.objects[key] = copyObject(cm)
	k.objects[objectKey(r.Namespace, "configmap", r.Name+"-enrollment")] = map[string]any{"metadata": meta(r, r.Name+"-enrollment", r.Namespace), "data": map[string]any{"fingerprint": p.Fingerprint, "config_sha256": digest}}
	before, _ := json.Marshal(k.objects[key])
	dep, cfg := runtimeObjects(r)
	if err = c.install(context.Background(), r, p, dep, cfg); err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(k.objects[key])
	if string(before) != string(after) {
		t.Fatal("runtime receipt configuration rewrote the admitted Scout payload")
	}
	spec := obj(obj(obj(dep["spec"])["template"])["spec"])
	if obj(spec["securityContext"])["fsGroup"] == nil {
		t.Fatal("non-root Scout cannot read the group-readable receipt Secret")
	}
	found := false
	for _, value := range array(spec["containers"]) {
		container := obj(value)
		if container["name"] != r.Name+"-scout" {
			continue
		}
		env := map[string]string{}
		for _, value := range array(container["env"]) {
			entry := obj(value)
			env[str(entry["name"])] = str(entry["value"])
		}
		found = env["STRATUMSIM_VALIDATION_CATALOG_TAG"] == r.ValidationCatalogTag && env["STRATUMSIM_BOOT_RECEIPT_BINDING_FILE"] == "/run/stratumsim-boot-receipt-binding/binding.json" && env["STRATUMSIM_BOOT_RECEIPT_TOKEN_FILE"] == "/run/stratumsim-boot-receipts/token"
	}
	if !found {
		t.Fatal("runtime-only receipt or validation settings missing")
	}
	for _, value := range array(spec["volumes"]) {
		volume := obj(value)
		if volume["name"] == r.Name+"-boot-receipt-auth" && obj(volume["secret"])["secretName"] != r.Name+"-boot-receipts" {
			t.Fatal("Scout must use its owned namespace Secret copy")
		}
	}
}
