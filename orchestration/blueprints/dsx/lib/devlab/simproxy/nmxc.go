// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package simproxy

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"time"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"
	"google.golang.org/protobuf/encoding/protowire"
)

// NMXCHandler adapts only explicitly selected, wire-compatible Hello versions.
// Every operation still executes on StratumSIM, including its lifecycle checks
// and application return codes. It never synthesizes controller success.
func NMXCHandler(endpoint Endpoint, minor uint32) http.Handler {
	target := &url.URL{Scheme: "http", Host: net.JoinHostPort(endpoint.Host, fmt.Sprint(endpoint.Port))}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.Transport = &http2.Transport{AllowHTTP: true, DialTLSContext: func(ctx context.Context, network, address string, _ *tls.Config) (net.Conn, error) {
		return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, address)
	}}
	proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, _ error) {
		grpcFailure(w, "14", "simulator NMX-C upstream unavailable")
	}
	return h2c.NewHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/nmx_c.NMX_Controller/Hello" {
			encoded, err := io.ReadAll(io.LimitReader(r.Body, (64<<10)+1))
			_ = r.Body.Close()
			if err != nil || len(encoded) > 64<<10 {
				grpcFailure(w, "3", "invalid NMX-C Hello frame")
				return
			}
			encoded, err = rewriteNMXCHello(encoded, minor)
			if err != nil {
				grpcFailure(w, "3", "invalid NMX-C Hello frame")
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(encoded))
			r.ContentLength = int64(len(encoded))
			r.Header.Del("Content-Length")
		}
		proxy.ServeHTTP(w, r)
	}), &http2.Server{MaxConcurrentStreams: 128})
}

func grpcFailure(w http.ResponseWriter, code, message string) {
	w.Header().Set("Content-Type", "application/grpc")
	w.Header().Set("Grpc-Status", code)
	w.Header().Set("Grpc-Message", message)
	w.WriteHeader(http.StatusOK)
}

func rewriteNMXCHello(frame []byte, minor uint32) ([]byte, error) {
	if len(frame) < 5 || frame[0] != 0 || int(binary.BigEndian.Uint32(frame[1:5])) != len(frame)-5 {
		return nil, fmt.Errorf("invalid uncompressed unary frame")
	}
	payload := frame[5:]
	var major, version uint64
	seenMajor, seenMinor := false, false
	for data := payload; len(data) > 0; {
		n, t, k := protowire.ConsumeTag(data)
		if k < 0 {
			return nil, fmt.Errorf("invalid tag")
		}
		data = data[k:]
		length := protowire.ConsumeFieldValue(n, t, data)
		if length < 0 {
			return nil, fmt.Errorf("invalid value")
		}
		if n == 2 || n == 3 {
			if t != protowire.VarintType {
				return nil, fmt.Errorf("invalid version")
			}
			v, _ := protowire.ConsumeVarint(data)
			if n == 2 {
				if seenMajor {
					return nil, fmt.Errorf("duplicate major")
				}
				seenMajor = true
				major = v
			} else {
				if seenMinor {
					return nil, fmt.Errorf("duplicate minor")
				}
				seenMinor = true
				version = v
			}
		}
		data = data[length:]
	}
	// Explicit version translation applies to the two NICo/RMS client contracts.
	// Missing, unknown, or incompatible major versions retain upstream rejection.
	if minor == 0 || major != 2 || (version != 5 && version != 20) || version == uint64(minor) {
		return frame, nil
	}
	result := make([]byte, 5, len(frame))
	for data := payload; len(data) > 0; {
		n, t, k := protowire.ConsumeTag(data)
		length := protowire.ConsumeFieldValue(n, t, data[k:])
		if n == 3 {
			result = protowire.AppendTag(result, 3, protowire.VarintType)
			result = protowire.AppendVarint(result, uint64(minor))
		} else {
			result = append(result, data[:k+length]...)
		}
		data = data[k+length:]
	}
	binary.BigEndian.PutUint32(result[1:5], uint32(len(result)-5))
	return result, nil
}
