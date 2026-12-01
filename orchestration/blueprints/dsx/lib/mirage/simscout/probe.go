// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package simscout

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// RunProbe is the public entrypoint for the one supported, nonprivileged
// simulation plugin. The fleet invokes the same probe in its pinned container.
// It performs read-only observations; it cannot run arbitrary commands.
func RunProbe(args []string, input io.Reader, output io.Writer) error {
	if len(args) != 1 || args[0] != "device-running" {
		return fmt.Errorf("only the device-running simulation probe is supported")
	}
	var request struct {
		Config    Config `json:"config"`
		Equipment string `json:"equipment"`
	}
	if e := json.NewDecoder(io.LimitReader(input, 8<<20)).Decode(&request); e != nil {
		return e
	}
	if e := request.Config.Validate(); e != nil {
		return e
	}
	var host *Host
	for i := range request.Config.Hosts {
		if request.Config.Hosts[i].Label == request.Equipment {
			host = &request.Config.Hosts[i]
			break
		}
	}
	if host == nil {
		return fmt.Errorf("probe equipment is outside the admitted fleet")
	}
	runtime := &Runtime{config: &request.Config, http: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	e := runtime.probe(ctx, *host)
	result := map[string]any{"simulation": true, "equipment": host.Label, "probe": "device-running", "passed": e == nil}
	if e != nil {
		result["error"] = e.Error()
	}
	if write := json.NewEncoder(output).Encode(result); write != nil {
		return write
	}
	return e
}
