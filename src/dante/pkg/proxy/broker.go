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
)

type BrokerConfig struct {
	CookieName              string
	UserSignalingAddressMap map[string]string
}

func normalizeBrokerProtocol(protocol string) (string, error) {
	p := strings.ToLower(strings.TrimSpace(protocol))
	switch p {
	case "", "http", "ws":
		return "http", nil
	case "https", "wss":
		return "https", nil
	default:
		return "", fmt.Errorf("invalid broker target protocol %q (valid: ws, wss, http, https)", protocol)
	}
}

func parseBrokerTarget(address string, protocol string) (*url.URL, error) {
	trimmedAddress := strings.TrimSpace(address)
	if trimmedAddress == "" {
		return nil, errors.New("empty broker target address")
	}

	normalizedProtocol, err := normalizeBrokerProtocol(protocol)
	if err != nil {
		return nil, err
	}

	if strings.Contains(trimmedAddress, "://") {
		target, err := url.Parse(trimmedAddress)
		if err != nil {
			return nil, err
		}
		if target.Scheme == "" || target.Host == "" {
			return nil, fmt.Errorf("invalid target URL: %q", address)
		}
		if protocol != "" {
			target.Scheme = normalizedProtocol
		} else {
			target.Scheme, err = normalizeBrokerProtocol(target.Scheme)
			if err != nil {
				return nil, err
			}
		}
		return target, nil
	}

	target, err := url.Parse(fmt.Sprintf("%s://%s", normalizedProtocol, trimmedAddress))
	if err != nil {
		return nil, err
	}
	if target.Host == "" {
		return nil, fmt.Errorf("invalid target URL from broker address: %q", address)
	}
	return target, nil
}

func newBrokerReverseProxy(target *url.URL, sessions *sync.Map) *httputil.ReverseProxy {
	proxy := &httputil.ReverseProxy{
		Transport: &cookieStripper{sessions: sessions},
		Director: func(req *http.Request) {
			req.URL.Scheme = target.Scheme
			req.URL.Host = target.Host
			req.Host = target.Host

			// Do not forward browser cookies to upstream signaling backends.
			req.Header.Set("Cookie", "")

			// Handle WebSocket upgrade.
			if req.Header.Get("Upgrade") == "websocket" {
				req.Header.Set("Connection", "upgrade")
			}
		},
	}
	return proxy
}

func resolveBrokerTarget(req *http.Request, conf BrokerConfig) (*url.URL, int, error) {
	cookieName := strings.TrimSpace(conf.CookieName)
	if cookieName == "" {
		cookieName = "dante-broker"
	}
	brokerCookie, err := req.Cookie(cookieName)
	if err != nil {
		return nil, http.StatusUnauthorized, fmt.Errorf("missing required cookie %q", cookieName)
	}

	userID := strings.TrimSpace(brokerCookie.Value)
	if userID == "" {
		return nil, http.StatusBadRequest, fmt.Errorf("cookie %q has no user id", cookieName)
	}

	targetRaw, ok := conf.UserSignalingAddressMap[userID]
	if !ok {
		return nil, http.StatusForbidden, fmt.Errorf("no signaling address configured for user %q", userID)
	}
	target, err := parseBrokerTarget(targetRaw, "")
	if err != nil {
		return nil, http.StatusBadGateway, fmt.Errorf("invalid signaling address for user %q: %w", userID, err)
	}
	return target, http.StatusOK, nil
}
