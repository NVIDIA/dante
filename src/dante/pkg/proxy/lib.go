// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package proxy

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
)

const (
	ModeNVCF   = "nvcf"
	ModeBroker = "broker"
)

// NVCFProxy represents a Dante proxy server.
type NVCFProxy struct {
	server                *http.Server
	addr                  string
	host                  string
	port                  int
	sessions              *sync.Map
	enableSelfSignedCerts bool
	tracyBridge           *TracyBridge
}

type Config struct {
	Host                  string
	Port                  int
	Mode                  string
	EnableSelfSignedCerts bool
	ExposeTracyPorts      bool
	NVCF                  NVCFConfig
	Broker                BrokerConfig
}

type NVCFConfig struct {
	FunctionID string
	VersionID  string
	APIKey     string
}

type cookieStripper struct {
	sessions     *sync.Map
	reqToSession *sync.Map
	tracyBridge  *TracyBridge
}

func generateSessionID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "fallback-session"
	}
	return "fallback-" + hex.EncodeToString(b)
}

func isWebSocketUpgrade(req *http.Request) bool {
	return strings.Contains(strings.ToLower(req.Header.Get("Upgrade")), "websocket")
}

func parseSessionIDFromSubprotocol(headerValue string) string {
	auth := strings.Split(strings.TrimSpace(headerValue), ",")
	for _, p := range auth {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		parts := strings.Split(p, ".")
		if len(parts) != 2 {
			log.Debug("Invalid auth part passed by client lib", "param", p)
			continue
		}
		if parts[0] == "x-nv-sessionid" {
			return parts[1]
		}
	}
	return ""
}

func (t *cookieStripper) RoundTrip(req *http.Request) (*http.Response, error) {
	// Log the upstream target before dialing so it is visible even when
	// RoundTrip hangs and never returns.
	log.Debug("NVCF proxy dialing upstream",
		"url", req.URL.String(),
		"scheme", req.URL.Scheme,
		"host", req.URL.Host,
		"path", req.URL.Path,
		"isWebSocketUpgrade", isWebSocketUpgrade(req))

	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		return nil, err
	}

	reqID := strings.TrimSpace(resp.Header.Get("Nvcf-Reqid"))
	subprotocol := strings.TrimSpace(resp.Header.Get("Sec-Websocket-Protocol"))
	isUpgradeResponse := isWebSocketUpgrade(req) ||
		strings.Contains(strings.ToLower(resp.Header.Get("Upgrade")), "websocket") ||
		resp.StatusCode == http.StatusSwitchingProtocols

	// Ignore non-websocket responses so regular HTTP traffic does not create synthetic sessions.
	if !isUpgradeResponse && subprotocol == "" {
		// Signaling rejected upstream with a non-101 status (403/502/504/...):
		// surface it, the reverse proxy ErrorHandler never sees this case.
		if req.URL.Path == "/sign_in" || req.URL.Path == "/" {
			log.Debug("NVCF signaling request did not upgrade to websocket",
				"url", req.URL.String(),
				"scheme", req.URL.Scheme,
				"host", req.URL.Host,
				"path", req.URL.Path,
				"status", resp.StatusCode,
				"nvcfReqID", reqID)
		}
		resp.Header.Del("Set-Cookie")
		return resp, nil
	}

	log.Debug("NVCF proxy response",
		"status", resp.StatusCode,
		"path", req.URL.Path,
		"nvcfReqID", reqID,
		"secWebsocketProtocol", subprotocol)

	sessionID := parseSessionIDFromSubprotocol(subprotocol)
	if sessionID == "" {
		sessionID = generateSessionID()
		log.Warn("No x-nv-sessionid in response; generated synthetic session ID", "path", req.URL.Path, "sessionID", sessionID)
	}

	t.sessions.Store(sessionID, reqID)
	log.Debug("Stored session ID and request ID", "sessionID", sessionID, "requestID", reqID)

	if t.tracyBridge == nil {
		log.Debug("Tracy bridge not enabled; session captured only", "sessionID", sessionID)
		resp.Header.Del("Set-Cookie")
		return resp, nil
	}

	if reqID == "" {
		log.Warn("Session captured but missing Nvcf-Reqid; Tracy bridge not started", "sessionID", sessionID)
		resp.Header.Del("Set-Cookie")
		return resp, nil
	}

	// Deduplicate bridge startup by reqID.
	if existingSession, ok := t.reqToSession.Load(reqID); ok {
		if existingSessionID, castOK := existingSession.(string); castOK {
			if _, hasPort := t.tracyBridge.GetPort(existingSessionID); hasPort {
				log.Debug("Tracy bridge already active for reqID", "reqID", reqID, "sessionID", existingSessionID)
				resp.Header.Del("Set-Cookie")
				return resp, nil
			}
		}
	}

	port, startErr := t.tracyBridge.StartSession(sessionID, reqID)
	if startErr != nil {
		log.Error("Failed to start Tracy bridge for session", "sessionID", sessionID, "reqID", reqID, "err", startErr)
		resp.Header.Del("Set-Cookie")
		return resp, nil
	}

	t.reqToSession.Store(reqID, sessionID)
	log.Notice(fmt.Sprintf("Tracy profiling bridge for session %s available on port %d", sessionID, port))

	resp.Header.Del("Set-Cookie")
	return resp, nil
}

func normalizeMode(mode string) string {
	out := strings.ToLower(strings.TrimSpace(mode))
	if out == "" {
		return ModeNVCF
	}
	return out
}

func makeSelfSignedCert(host string) (tls.Certificate, error) {
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("failed generating private key: %w", err)
	}

	serialNumber, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("failed generating certificate serial number: %w", err)
	}

	certTemplate := &x509.Certificate{
		SerialNumber: serialNumber,
		Subject: pkix.Name{
			CommonName: "dante-proxy",
		},
		NotBefore:             time.Now().Add(-5 * time.Minute),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}

	trimmedHost := strings.TrimSpace(host)
	if trimmedHost == "" || trimmedHost == "0.0.0.0" {
		certTemplate.DNSNames = append(certTemplate.DNSNames, "localhost")
		certTemplate.IPAddresses = append(certTemplate.IPAddresses, net.ParseIP("127.0.0.1"))
	} else if ip := net.ParseIP(trimmedHost); ip != nil {
		certTemplate.IPAddresses = append(certTemplate.IPAddresses, ip)
	} else {
		certTemplate.DNSNames = append(certTemplate.DNSNames, trimmedHost)
	}

	certDER, err := x509.CreateCertificate(rand.Reader, certTemplate, certTemplate, &privateKey.PublicKey, privateKey)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("failed creating self-signed certificate: %w", err)
	}

	return tls.Certificate{
		Certificate: [][]byte{certDER},
		PrivateKey:  privateKey,
		Leaf:        certTemplate,
	}, nil
}

// Start starts the proxy server.
func (p *NVCFProxy) Start() error {
	listener, err := net.Listen("tcp4", p.addr)
	if err != nil {
		return err
	}
	if p.enableSelfSignedCerts {
		bindHost, _, splitErr := net.SplitHostPort(p.addr)
		if splitErr != nil {
			return fmt.Errorf("failed to parse proxy bind address %q: %w", p.addr, splitErr)
		}
		cert, certErr := makeSelfSignedCert(bindHost)
		if certErr != nil {
			return fmt.Errorf("failed creating self-signed certificate: %w", certErr)
		}
		p.server.TLSConfig = &tls.Config{
			MinVersion:   tls.VersionTLS12,
			Certificates: []tls.Certificate{cert},
		}
		return p.server.ServeTLS(listener, "", "")
	}
	return p.server.Serve(listener)
}

func (p *NVCFProxy) GetReqID(sessionID string) (string, bool) {
	key, ok := p.sessions.Load(sessionID)
	if !ok {
		return "", false
	}
	s, ok := key.(string)
	if !ok {
		panic("DEV ERROR - NON-STRING STORED AS SESSION ID! CRASHING...")
	}
	return s, true
}

func (p *NVCFProxy) GetAddress() string {
	return p.host
}

func (p *NVCFProxy) GetPort() int {
	return p.port
}

// GetTracyPort returns the local Tracy bridge port for a session, if Tracy ports are enabled.
func (p *NVCFProxy) GetTracyPort(sessionID string) (int, bool) {
	if p.tracyBridge == nil {
		return 0, false
	}
	return p.tracyBridge.GetPort(sessionID)
}
