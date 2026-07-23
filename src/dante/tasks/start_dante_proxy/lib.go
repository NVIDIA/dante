// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package start_dante_proxy

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/proxy"
	"github.com/nvidia/dante/src/dante/tasks"
	deploy_slim_kit_task "github.com/nvidia/dante/src/dante/tasks/deploy_slim_kit_task/types"
	types "github.com/nvidia/dante/src/dante/tasks/start_dante_proxy/types"
)

const (
	TaskName    = "start-dante-proxy"
	Description = "Starts Dante's signaling proxy"
)

type Task struct {
	conf    types.Config
	clients tasks.ClientConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{
		conf:    conf.Tasks.StartDanteProxy,
		clients: conf.Clients(),
	}
	return &t, nil
}

func (t *Task) GetName() string {
	return TaskName
}

func normalizeMode(mode string) string {
	out := strings.TrimSpace(strings.ToLower(mode))
	if out == "" {
		return proxy.ModeNVCF
	}
	return out
}

func (t *Task) nvcfFunctionInputs(r tasks.WorkflowResults) (string, string) {
	functionID := strings.TrimSpace(t.conf.NVCF.FunctionID)
	versionID := strings.TrimSpace(t.conf.NVCF.VersionID)
	if functionID == "" && r.CreateNvcfFunction != nil {
		functionID = strings.TrimSpace(r.CreateNvcfFunction.NVCFFunctionID)
	}
	if versionID == "" && r.CreateNvcfFunction != nil {
		versionID = strings.TrimSpace(r.CreateNvcfFunction.NVCFVersionID)
	}
	return functionID, versionID
}

// slimKitSignalingAddresses builds a user→signaling-address map from deploy-slim-kit-task
// NodePorts when the result is available. Entries already present in the config take precedence.
func slimKitSignalingAddresses(result *deploy_slim_kit_task.Result) map[string]string {
	if result == nil || result.NodeIP == "" || len(result.NodePorts) == 0 {
		return nil
	}
	m := make(map[string]string, len(result.NodePorts))
	for _, instance := range result.NodePorts {
		m[instance.Name] = "ws://" + result.NodeIP + ":" + strconv.Itoa(instance.SignalingPort)
	}
	return m
}

func (t *Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: StartDanteProxy skipped")
		return r, nil
	}

	if r.CreateNvcfFunction != nil && r.CreateNvcfFunction.Proxy != nil {
		log.Notice("Using proxy that was already started by create-nvcf-function")
		r.StartDanteProxy = &types.Result{
			ProxyAddress: r.CreateNvcfFunction.ProxyAddress,
			ProxyPort:    r.CreateNvcfFunction.ProxyPort,
			Mode:         normalizeMode(t.conf.Mode),
			Proxy:        r.CreateNvcfFunction.Proxy,
		}
		return r, nil
	}

	mode := normalizeMode(t.conf.Mode)
	if mode != proxy.ModeNVCF && mode != proxy.ModeBroker {
		return r, fmt.Errorf("invalid mode %q; valid values are %q and %q", t.conf.Mode, proxy.ModeNVCF, proxy.ModeBroker)
	}

	functionID, versionID := t.nvcfFunctionInputs(r)
	if mode == proxy.ModeNVCF && functionID == "" {
		return r, fmt.Errorf("nvcf mode requires function_id or create-nvcf-function output")
	}

	apiKey := strings.TrimSpace(t.conf.NVCF.APIKey)
	if apiKey == "" {
		apiKey = t.clients.NGC.APIKey
	}

	host := strings.TrimSpace(t.conf.Host)
	if host == "" {
		host = "0.0.0.0"
	}

	// Merge any signaling addresses discovered by deploy-slim-kit-task into the broker map.
	// Statically configured entries take precedence over auto-discovered ones.
	userSignalingAddressMap := t.conf.Broker.UserSignalingAddressMap
	for name, addr := range slimKitSignalingAddresses(r.DeploySlimKitTask) {
		if _, exists := userSignalingAddressMap[name]; !exists {
			if userSignalingAddressMap == nil {
				userSignalingAddressMap = make(map[string]string)
			}
			userSignalingAddressMap[name] = addr
			log.Notice("Auto-configured broker signaling address from deploy-slim-kit-task", "name", name, "address", addr)
		}
	}

	log.Notice(fmt.Sprintf("Launching Dante proxy on %s:%d in %s mode", host, t.conf.Port, mode))
	proxyServer, err := proxy.NewNVCFProxy(t.clients.NVCF, proxy.Config{
		Host:                  host,
		Port:                  t.conf.Port,
		Mode:                  mode,
		EnableSelfSignedCerts: *t.conf.EnableSelfSignedCerts,
		NVCF: proxy.NVCFConfig{
			FunctionID: functionID,
			VersionID:  versionID,
			APIKey:     apiKey,
		},
		Broker: proxy.BrokerConfig{
			CookieName:              t.conf.Broker.CookieName,
			UserSignalingAddressMap: userSignalingAddressMap,
		},
	}, r)
	if err != nil {
		return r, fmt.Errorf("failed to create proxy server: %w", err)
	}

	// Create error channel to communicate proxy server errors
	errChan := make(chan error, 1)

	// Start proxy in a goroutine
	go func() {
		if err := proxyServer.Start(); err != nil {
			log.Error(fmt.Sprintf("Proxy server error: %v", err))
			errChan <- fmt.Errorf("proxy server error: %w", err)
		}
		log.Notice("Dante proxy server stopped")
	}()

	// Check for immediate errors
	select {
	case err := <-errChan:
		return r, fmt.Errorf("proxy server failed to start: %w", err)
	default:
		// No immediate error, continue
	}

	r.StartDanteProxy = &types.Result{
		ProxyAddress: host,
		ProxyPort:    t.conf.Port,
		Mode:         mode,
		Proxy:        proxyServer,
	}

	log.Notice(fmt.Sprintf("OK: Dante proxy server started on %s:%d", host, t.conf.Port))
	return r, nil
}
