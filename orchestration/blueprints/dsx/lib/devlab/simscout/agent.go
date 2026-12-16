// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package simscout

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"maps"
	"net/url"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/simulatorruntime"
)

func (r *Runtime) step(ctx context.Context, w *worker) error {
	// The stock agent is the only Forge writer after transfer. Boot receipts
	// still follow the StratumSIM device lifecycle in reportVirtualNode.
	if w.stockForge {
		return nil
	}
	if w.record.Stage == "unknown" || w.record.Stage == "rejected" {
		return fmt.Errorf("Scout session requires explicit reconciliation")
	}

	if e := r.probe(ctx, w.host); e != nil {
		return e
	}
	if w.rpc == nil {
		client, e := r.dial(ctx, *r.config, w.host, w.record)
		if e != nil {
			return e
		}
		w.rpc = client
	}
	if w.record.Stage == "prepared" {
		history, e := r.get(ctx, "/api/v1/simulators/"+url.PathEscape(w.host.Label)+"/lifecycle")
		if e != nil {
			return e
		}
		for _, raw := range list(history["operations"]) {
			op := obj(raw)
			if op["equipment_label"] == w.host.Label && op["deployment_generation"] == float64(r.config.HardwareGeneration) && op["action"] == "restart" && op["state"] == "completed" {
				w.record.LastBoot = str(op["id"])
				break
			}
		}
		payload, revision := discoveryPayload(w.host)
		return r.discover(ctx, w, payload, revision, true)
	}
	if e := r.renew(ctx, w); e != nil {
		return e
	}
	id := map[string]any{"machine_id": map[string]any{"id": w.record.MachineID}}
	control, e := w.rpc.Call(ctx, "ForgeAgentControl", id)
	if e != nil {
		return e
	}
	requested := control["discovery"] != nil
	if !requested && w.record.DPUDiscoveryActive {
		w.record.DPUDiscoveryActive = false
		if err := r.store.save(w.host, w.record); err != nil {
			w.record.DPUDiscoveryActive = true
			return err
		}
	}
	key := w.record.LastBoot
	if w.host.DPU != nil && (requested || control["noop"] != nil) {
		payload, revision := discoveryPayload(w.host)
		if revision != "" {
			// An existing enrolled DPU also reports its hardware once when its agent
			// starts. Core decides whether its current topology accepts the report.
			if w.record.DiscoveryRevision != revision || (requested && !w.record.DPUDiscoveryActive) || (!requested && !w.inventoryReported) {
				if w.record.MachineID != w.host.DPU.MachineID || len(w.record.Certificate) == 0 {
					return r.reject(w, "cannot refresh DPU discovery without its enrolled identity")
				}
				return r.discover(ctx, w, payload, revision, requested)
			}
			key = fmt.Sprintf("dpu-%d", w.record.DPUDiscoveryCycle)
		}
	}
	switch {
	case requested:
		_, e = r.mutation(ctx, w, "DiscoveryCompleted", key, id)
	case w.host.DPU != nil:
		if control["noop"] == nil && control["retry"] == nil {
			return fmt.Errorf("unsupported DPU Scout action")
		}
	case control["reset"] != nil:
		p := map[string]any{"machine_id": id["machine_id"], "result": "OK"}
		for _, s := range []string{"nvme", "ram", "mem_overwrite", "ib", "hdd"} {
			p[s] = map[string]any{"result": "OK", "message": "DANTE simulated device cleanup; no physical media"}
		}
		_, e = r.mutation(ctx, w, "CleanupMachineCompleted", w.record.LastBoot, p)
	case control["machine_validation"] != nil:
		e = r.validate(ctx, w, obj(control["machine_validation"]))
	case control["measure"] != nil || control["firmware_upgrade"] != nil || control["mlx_action"] != nil || control["rebuild"] != nil:
		e = r.reject(w, "unsupported physical Scout action; no success reported")
	}
	if e != nil {
		return e
	}
	// Only an observed completed device-owned restart can acknowledge a boot.
	history, e := r.get(ctx, "/api/v1/simulators/"+url.PathEscape(w.host.Label)+"/lifecycle")
	if e != nil {
		return e
	}
	for _, raw := range list(history["operations"]) {
		op := obj(raw)
		boot := str(op["id"])
		if op["equipment_label"] != w.host.Label || op["deployment_generation"] != float64(r.config.HardwareGeneration) || op["action"] != "restart" || op["state"] != "completed" || boot == "" {
			continue
		}
		if boot == w.record.LastBoot {
			break
		}
		w.record.LastBoot = boot
		_, e = r.mutation(ctx, w, "RebootCompleted", boot, id)
		return e
	}
	if w.host.DPU != nil {
		return r.reportDPU(ctx, w)
	}
	return nil
}
func (r *Runtime) reject(w *worker, reason string) error {
	w.record.Stage = "rejected"
	w.record.LastError = reason
	if e := r.store.save(w.host, w.record); e != nil {
		return e
	}
	return fmt.Errorf("%s", reason)
}

func (r *Runtime) renew(ctx context.Context, w *worker) error {
	block, _ := pem.Decode(w.record.Certificate)
	if block == nil {
		return r.reject(w, "saved certificate is invalid")
	}
	leaf, e := x509.ParseCertificate(block.Bytes)
	if e != nil {
		return r.reject(w, "saved certificate is invalid")
	}
	if time.Until(leaf.NotAfter) > 6*time.Hour {
		return nil
	}
	key := leaf.NotAfter.UTC().Format(time.RFC3339Nano)
	w.record.Action = "RenewMachineCertificate:" + key
	if e = r.store.save(w.host, w.record); e != nil {
		return e
	}
	response, e := w.rpc.Call(ctx, "RenewMachineCertificate", map[string]any{})
	if e != nil {
		w.record.Stage = "unknown"
		_ = r.store.save(w.host, w.record)
		return e
	}
	c := obj(response["machine_certificate"])
	certificate, e := base64.StdEncoding.DecodeString(str(c["public_key"]))
	if e != nil {
		return r.reject(w, "renewed certificate invalid")
	}
	private, e := base64.StdEncoding.DecodeString(str(c["private_key"]))
	if e != nil {
		return r.reject(w, "renewed key invalid")
	}
	if _, e = tls.X509KeyPair(certificate, private); e != nil {
		return r.reject(w, "renewed identity invalid")
	}
	w.record.Certificate = certificate
	w.record.Key = private
	w.record.Action = ""
	if e = r.store.save(w.host, w.record); e != nil {
		w.record.Stage = "unknown"
		return e
	}
	w.rpc.Close()
	w.rpc = nil
	client, e := r.dial(ctx, *r.config, w.host, w.record)
	if e != nil {
		return e
	}
	w.rpc = client
	return nil
}

// Match the firmware model to the declared DMI part without changing the enrolled
// machine identity or the durable fleet configuration used by previous agents.
func discoveryPayload(h Host) (map[string]any, string) {
	info := obj(h.Discovery["info"])
	model := str(obj(info["dmi_data"])["product_name"])
	if h.DPU == nil || model != "BlueField-3 SmartNIC Main Card" {
		return h.Discovery, ""
	}
	payload := maps.Clone(h.Discovery)
	hardware := maps.Clone(info)
	dpu := maps.Clone(obj(hardware["dpu_info"]))
	dpu["part_description"] = model
	if str(dpu["firmware_version"]) == "" {
		dpu["firmware_version"] = simulatorruntime.WorkshopBF3NICFirmware
	}
	hardware["dpu_info"] = dpu
	payload["info"] = hardware
	return payload, "bf3-nic-firmware-v2"
}

func (r *Runtime) discover(ctx context.Context, w *worker, payload map[string]any, revision string, discoveryActive bool) error {
	w.record.Stage = "sending"
	if e := r.store.save(w.host, w.record); e != nil {
		return e
	}
	v, e := w.rpc.Call(ctx, "DiscoverMachine", payload)
	if e != nil {
		w.record.Stage = "unknown"
		_ = r.store.save(w.host, w.record)
		return e
	}
	cred := obj(v["machine_certificate"])
	cert, e := base64.StdEncoding.DecodeString(str(cred["public_key"]))
	if e != nil {
		return r.reject(w, "invalid enrolled certificate")
	}
	key, e := base64.StdEncoding.DecodeString(str(cred["private_key"]))
	if e != nil {
		return r.reject(w, "invalid enrolled private key")
	}
	if _, e = tls.X509KeyPair(cert, key); e != nil {
		return r.reject(w, "unusable enrolled identity")
	}
	id := str(obj(v["machine_id"])["id"])
	if w.host.DPU != nil && (id != w.host.DPU.MachineID || str(obj(v["machine_interface_id"])["value"]) != w.host.InterfaceID) {
		return r.reject(w, "DPU enrollment returned a different machine or source interface")
	}
	if id == "" {
		return r.reject(w, "discovery omitted machine identity")
	}
	w.record.MachineID = id
	w.record.Certificate = cert
	w.record.Key = key
	w.record.Stage = "succeeded"
	w.inventoryReported = true
	w.record.DiscoveryRevision = revision
	if revision != "" {
		w.record.DPUDiscoveryActive = discoveryActive
		if discoveryActive {
			w.record.DPUDiscoveryCycle++
		}
	}
	if e = r.store.save(w.host, w.record); e != nil {
		w.record.Stage = "unknown"
		return e
	}
	w.rpc.Close()
	w.rpc = nil
	return nil
}
