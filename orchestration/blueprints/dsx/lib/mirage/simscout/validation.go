// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package simscout

import (
	"context"
	"fmt"
	"slices"
	"time"
)

// validate runs the selected synthetic device probe. It never executes shell,
// downloaded code, container plugins or physical hardware validation commands.
func (r *Runtime) validate(ctx context.Context, w *worker, action map[string]any) error {
	id := str(obj(action["validation_id"])["value"])
	if id == "" {
		return r.reject(w, "validation action omitted its ID")
	}
	if action["is_enabled"] != true {
		return r.reject(w, "disabled validation action requires explicit Core reconciliation")
	}
	filter := obj(action["filter"])
	requested := []string{}
	for _, v := range list(filter["allowed_tests"]) {
		requested = append(requested, str(v))
	}
	result, e := w.rpc.Call(ctx, "GetMachineValidationTests", map[string]any{"custom_tags": []string{r.config.CatalogTag}, "is_enabled": true})
	if e != nil {
		return e
	}
	tests := []any{}
	for _, raw := range list(result["tests"]) {
		test := obj(raw)
		tags := []string{}
		for _, t := range list(test["custom_tags"]) {
			tags = append(tags, str(t))
		}
		if !slices.Contains(tags, r.config.CatalogTag) {
			return r.reject(w, "Core returned an unselected validation test")
		}
		if len(requested) > 0 && !slices.Contains(requested, str(test["test_id"])) {
			continue
		}
		plugin := obj(test["plugin"])
		entry := list(plugin["entrypoint"])
		if plugin["image"] != r.config.ProbeImage || plugin["type"] != "container" || plugin["privileged"] == true || plugin["host_access_full"] == true || len(entry) != 3 || entry[0] != "/usr/local/bin/dsx-scout" || entry[1] != "probe" || entry[2] != "device-running" {
			return r.reject(w, "validation selected an unsupported plugin; no successful completion reported")
		}
		contexts := []string{}
		for _, c := range list(test["contexts"]) {
			contexts = append(contexts, str(c))
		}
		if len(contexts) > 0 && !slices.Contains(contexts, str(action["context"])) {
			continue
		}
		if filter["run_unverfied_tests"] != true && test["verified"] != true {
			continue
		}

		tests = append(tests, test)
	}
	if len(tests) == 0 || len(tests) > 128 {
		return r.reject(w, "validation selected no supported tests or exceeded 128 tests")
	}
	if _, e = r.mutation(ctx, w, "UpdateMachineValidationRun", id, map[string]any{"validation_id": map[string]string{"value": id}, "duration_to_complete": "60s", "total": len(tests), "selected_tests": tests}); e != nil {
		return e
	}
	failed := ""
	for _, raw := range tests {
		t := obj(raw)
		start := time.Now().UTC()
		probe := r.probe(ctx, w.host)
		exit := 0
		stderr := ""
		if probe != nil {
			exit = 1
			stderr = probe.Error()
			failed = "simulated device probe failed"
		}
		payload := map[string]any{"result": map[string]any{"validation_id": map[string]string{"value": id}, "test_id": t["test_id"], "name": t["name"], "description": "DANTE simulation: StratumSIM device runtime probe", "command": "/usr/local/bin/dsx-scout", "args": "probe device-running", "context": action["context"], "exit_code": exit, "std_out": "simulation=true; probe=device-running", "std_err": stderr, "start_time": start.Format(time.RFC3339Nano), "end_time": time.Now().UTC().Format(time.RFC3339Nano)}}
		if _, e = r.mutation(ctx, w, "PersistValidationResult", id+":"+str(t["test_id"]), payload); e != nil {
			return e
		}
	}
	complete := map[string]any{"machine_id": map[string]string{"id": w.record.MachineID}, "validation_id": map[string]string{"value": id}}
	if failed != "" {
		complete["machine_validation_error"] = failed
	}
	_, e = r.mutation(ctx, w, "MachineValidationCompleted", id, complete)
	if e != nil {
		return e
	}
	if failed != "" {
		return fmt.Errorf("%s", failed)
	}
	return nil
}
