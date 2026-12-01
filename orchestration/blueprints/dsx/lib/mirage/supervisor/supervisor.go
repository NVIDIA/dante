// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package supervisor

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

type mirageConfig struct {
	HostScoutInIncus bool     `json:"hostScoutInIncus,omitempty"`
	Proxy            []string `json:"proxy"`
	HostScout        []string `json:"hostScout"`
	DPUAgent         []string `json:"dpuAgent"`
}

type component struct {
	name string
	port string
	args []string
}

func (cfg mirageConfig) components() ([]component, error) {
	if len(cfg.Proxy) < 2 || cfg.Proxy[0] != "proxy" || len(cfg.DPUAgent) == 0 || !strings.HasPrefix(cfg.DPUAgent[0], "--") {
		return nil, fmt.Errorf("expected proxy and DPU agent arguments")
	}
	if cfg.HostScoutInIncus && len(cfg.HostScout) == 0 {
		return []component{{"proxy", "8089", cfg.Proxy}, {"dpu-agent", "8093", cfg.DPUAgent}}, nil
	}
	if cfg.HostScoutInIncus || len(cfg.HostScout) == 0 || !strings.HasPrefix(cfg.HostScout[0], "--") {
		return nil, fmt.Errorf("expected one host Scout provider")
	}
	return []component{{"proxy", "8089", cfg.Proxy}, {"host-scout", "8092", cfg.HostScout}, {"dpu-agent", "8093", cfg.DPUAgent}}, nil
}

func componentReadiness(children []component) http.Handler {
	client := &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 750 * time.Millisecond}
	mux := http.NewServeMux()
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		result := map[string]bool{}
		code := http.StatusOK
		for _, child := range children {
			req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, "http://127.0.0.1:"+child.port+"/healthz", nil)
			resp, err := client.Do(req)
			up := false
			if err == nil {
				up = resp.StatusCode == http.StatusOK
				resp.Body.Close()
			}
			result[child.name] = up
			if !up {
				code = http.StatusServiceUnavailable
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(result)
	})
	return mux
}

// Kubernetes owns container restart/backoff. A failed component terminates its
// siblings so a replacement cannot race their persistent state.
func Run(ctx context.Context, args []string) error {
	var cfg mirageConfig
	if len(args) != 1 {
		return fmt.Errorf("mirage expects a JSON process configuration")
	}
	if err := json.Unmarshal([]byte(args[0]), &cfg); err != nil {
		return fmt.Errorf("invalid Mirage configuration: %w", err)
	}
	children, err := cfg.components()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp4", ":8094")
	if err != nil {
		return err
	}
	server := &http.Server{Handler: componentReadiness(children), ReadHeaderTimeout: 3 * time.Second, WriteTimeout: 4 * time.Second}
	defer server.Close()
	failed := make(chan error, len(children)+1)
	go func() {
		if e := server.Serve(listener); e != nil && e != http.ErrServerClosed {
			failed <- e
		}
	}()
	childCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{}, len(children))
	started := 0
	defer func() {
		stop()
		for i := 0; i < started; i++ {
			<-done
		}
	}()
	for _, child := range children {
		cmd := exec.CommandContext(childCtx, exe, child.args...)
		cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
		cmd.WaitDelay = 8 * time.Second
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		cmd.Env = []string{}
		for _, kv := range os.Environ() {
			if strings.HasPrefix(kv, "MIRAGE_COMPONENT=") || (child.name != "dpu-agent" && strings.HasPrefix(kv, "DSX_SIMULATED_NODE_ACCESS=")) {
				continue
			}
			cmd.Env = append(cmd.Env, kv)
		}
		cmd.Env = append(cmd.Env, "MIRAGE_COMPONENT="+child.name)
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("start %s: %w", child.name, err)
		}
		started++
		log.Printf("started %s pid=%d", child.name, cmd.Process.Pid)
		go func(name string, c *exec.Cmd) {
			err := c.Wait()
			failed <- fmt.Errorf("%s exited (%v)", name, err)
			done <- struct{}{}
		}(child.name, cmd)
	}
	select {
	case <-ctx.Done():
		return nil
	case err := <-failed:
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
}
