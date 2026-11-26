// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package proxy

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"

	"github.com/nvidia/dante/src/dante/pkg/log"
	nvcf "github.com/nvidia/dante/src/dante/pkg/nvcf/types"
	"github.com/nvidia/dante/src/dante/tasks"
)

func parseTarget(raw string) (*url.URL, error) {
	candidate := strings.TrimSpace(raw)
	if candidate == "" {
		return nil, errors.New("empty target URL")
	}
	if !strings.Contains(candidate, "://") {
		candidate = "https://" + candidate
	}
	target, err := url.Parse(candidate)
	if err != nil {
		return nil, err
	}
	if target.Scheme == "" || target.Host == "" {
		return nil, fmt.Errorf("invalid target URL: %q", raw)
	}
	return target, nil
}

func makeNVCFTarget(conf nvcf.Config, results tasks.WorkflowResults) (*url.URL, error) {
	// Use API key from get-nvcf-api-key task if available
	grpcHost := conf.GRPCEndpoint.Host
	grpcPort := conf.GRPCEndpoint.Port
	grpcScheme := conf.GRPCEndpoint.Scheme
	if results.TaskResult("deploy-nvcf-gateway-routes") != nil && results.TaskResultString("deploy-nvcf-gateway-routes", "GatewayAddress") != "" {
		grpcHost = results.TaskResultString("deploy-nvcf-gateway-routes", "GatewayAddress")
		log.Info("Using gateway address for NVCF gRPC endpoint", "gateway", grpcHost)
	}

	return parseTarget(fmt.Sprintf("%s%s:%d", grpcScheme, grpcHost, grpcPort))
}

func makeTracyTarget(results tasks.WorkflowResults, grpcScheme string, grpcTarget *url.URL) string {
	tracyTarget := grpcTarget.String()
	if results.TaskResult("deploy-nvcf-gateway-routes") != nil && results.TaskResultString("deploy-nvcf-gateway-routes", "GatewayAddress") != "" {
		// /tcp is a WebSocket route on the gateway HTTP listener.
		tracyScheme := "https://"
		tracyPort := 443
		normalizedGRPCScheme := strings.ToLower(strings.TrimSpace(grpcScheme))
		if strings.HasPrefix(normalizedGRPCScheme, "http://") || normalizedGRPCScheme == "http" {
			tracyScheme = "http://"
			tracyPort = 80
		}
		tracyTarget = fmt.Sprintf("%s%s:%d", tracyScheme, results.TaskResultString("deploy-nvcf-gateway-routes", "GatewayAddress"), tracyPort)
		log.Info("Tracy bridge using gateway HTTP endpoint", "tracyTarget", tracyTarget)
	}
	return tracyTarget
}

func newNVCFReverseProxy(target *url.URL, sessions *sync.Map, functionID, versionID, apiKey string, tracyBridge *TracyBridge) *httputil.ReverseProxy {
	proxy := &httputil.ReverseProxy{
		Transport: &cookieStripper{sessions: sessions, reqToSession: new(sync.Map), tracyBridge: tracyBridge},
		Director: func(req *http.Request) {
			req.URL.Scheme = target.Scheme
			req.URL.Host = target.Host
			req.Host = target.Host

			// Set required headers for NVCF invocation.
			req.Header.Set("Authorization", "Bearer "+apiKey)
			req.Header.Set("Function-ID", functionID)
			if versionID != "" {
				req.Header.Set("Function-Version-ID", versionID)
			}
			req.Header.Set("Cookie", "")

			// Handle WebSocket upgrade.
			if isWebSocketUpgrade(req) {
				req.Header.Set("Connection", "upgrade")
			}
		},
		// Without this, a failed upstream RoundTrip returns a bare 502 and the
		// cause (deadline, connection refused, TLS error, ...) is never logged.
		ErrorHandler: func(w http.ResponseWriter, req *http.Request, err error) {
			log.Debug("NVCF reverse proxy upstream error",
				"url", req.URL.String(),
				"scheme", req.URL.Scheme,
				"host", req.URL.Host,
				"path", req.URL.Path,
				"upstreamTarget", target.String(),
				"upstreamHost", target.Host,
				"upstreamScheme", target.Scheme,
				"isWebSocketUpgrade", isWebSocketUpgrade(req),
				"err", err.Error())
			w.WriteHeader(http.StatusBadGateway)
		},
	}
	return proxy
}

// NewNVCFProxy creates a new Dante proxy server.
func NewNVCFProxy(conf nvcf.Config, proxyConfig Config, results tasks.WorkflowResults) (*NVCFProxy, error) {
	mode := normalizeMode(proxyConfig.Mode)
	if mode != ModeNVCF && mode != ModeBroker {
		return nil, fmt.Errorf("invalid proxy mode %q; valid values are %q and %q", proxyConfig.Mode, ModeNVCF, ModeBroker)
	}

	host := strings.TrimSpace(proxyConfig.Host)
	if host == "" {
		host = "0.0.0.0"
	}

	if proxyConfig.Port <= 0 {
		return nil, fmt.Errorf("invalid proxy port: %d", proxyConfig.Port)
	}

	sessions := new(sync.Map)
	var handler http.Handler
	var tracyBridge *TracyBridge

	switch mode {
	case ModeNVCF:
		apiKey := strings.TrimSpace(proxyConfig.NVCF.APIKey)
		if results.TaskResult("get-nvcf-api-key") != nil && results.TaskResultString("get-nvcf-api-key", "APIToken") != "" {
			apiKey = results.TaskResultString("get-nvcf-api-key", "APIToken")
		}
		if apiKey == "" {
			return nil, fmt.Errorf("nvcf mode requires an API key")
		}
		if strings.TrimSpace(proxyConfig.NVCF.FunctionID) == "" {
			return nil, fmt.Errorf("nvcf mode requires function_id")
		}

		target, err := makeNVCFTarget(conf, results)
		if err != nil {
			return nil, fmt.Errorf("failed to determine NVCF target URL: %w", err)
		}
		log.Info("Using nvcf grpc endpoint as target", "target", target)

		if proxyConfig.ExposeTracyPorts {
			tracyTarget := makeTracyTarget(results, conf.GRPCEndpoint.Scheme, target)
			tracyBridge = NewTracyBridge(tracyTarget, proxyConfig.NVCF.FunctionID, proxyConfig.NVCF.VersionID, apiKey)
			log.Notice("Tracy port exposure enabled — will start per-session TCP bridges on /tcp")
		}

		handler = newNVCFReverseProxy(target, sessions, proxyConfig.NVCF.FunctionID, proxyConfig.NVCF.VersionID, apiKey, tracyBridge)
	case ModeBroker:
		if len(proxyConfig.Broker.UserSignalingAddressMap) == 0 {
			return nil, fmt.Errorf("broker mode requires a non-empty user signaling address map")
		}

		handler = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			target, statusCode, err := resolveBrokerTarget(req, proxyConfig.Broker)
			if err != nil {
				http.Error(w, err.Error(), statusCode)
				return
			}
			newBrokerReverseProxy(target, sessions).ServeHTTP(w, req)
		})
	default:
		panic("DEV ERROR - unexpected proxy mode")
	}

	// Create server
	server := &http.Server{
		Handler: handler,
	}

	return &NVCFProxy{
		server:                server,
		addr:                  fmt.Sprintf("%s:%d", host, proxyConfig.Port),
		host:                  host,
		port:                  proxyConfig.Port,
		sessions:              sessions,
		enableSelfSignedCerts: proxyConfig.EnableSelfSignedCerts,
		tracyBridge:           tracyBridge,
	}, nil
}
