// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package simproxy

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protowire"
)

func helloBytes(major, minor uint64) []byte {
	b := protowire.AppendTag(nil, 1, protowire.BytesType)
	b = protowire.AppendString(b, "workshop-gateway")
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, major)
	b = protowire.AppendTag(b, 3, protowire.VarintType)
	b = protowire.AppendVarint(b, minor)
	b = protowire.AppendTag(b, 10, protowire.BytesType)
	return protowire.AppendString(b, "preserve-extension")
}
func grpcFrame(b []byte) []byte {
	f := make([]byte, 5, len(b)+5)
	binary.BigEndian.PutUint32(f[1:], uint32(len(b)))
	return append(f, b...)
}
func TestNMXCHelloTranslationPreservesUnselectedContracts(t *testing.T) {
	for _, tt := range []struct {
		name         string
		major, minor uint64
		target       uint32
		want         uint64
	}{
		{"RMS5 to pinned simulator4", 2, 5, 4, 4}, {"Core20 to pinned simulator4", 2, 20, 4, 4},
		{"disabled", 2, 5, 0, 5}, {"already selected", 2, 5, 5, 5}, {"unsupported major", 1, 5, 4, 5}, {"unknown minor", 2, 6, 4, 6},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, e := rewriteNMXCHello(grpcFrame(helloBytes(tt.major, tt.minor)), tt.target)
			if e != nil || !bytes.Equal(got, grpcFrame(helloBytes(tt.major, tt.want))) {
				t.Fatalf("translation=%x err=%v", got, e)
			}
		})
	}
	for _, b := range [][]byte{nil, {0, 0, 0, 0, 1}, {1, 0, 0, 0, 0}, {0, 0, 0, 0, 1, 0xff}} {
		if _, e := rewriteNMXCHello(b, 4); e == nil {
			t.Fatal("malformed frame accepted")
		}
	}
}

type nmxRawCodec struct{}

func (nmxRawCodec) Name() string                  { return "proto" }
func (nmxRawCodec) Marshal(v any) ([]byte, error) { return *v.(*[]byte), nil }
func (nmxRawCodec) Unmarshal(b []byte, v any) error {
	*v.(*[]byte) = append([]byte(nil), b...)
	return nil
}
func TestNMXCForwardsRealHTTP2RPCsAndUpstreamErrors(t *testing.T) {
	for _, tt := range []struct {
		name, path string
		want       []byte
		code       string
		status     codes.Code
	}{
		{"Hello handshake", "/nmx_c.NMX_Controller/Hello", helloBytes(2, 4), "0", codes.OK},
		{"supported operation unchanged", "/nmx_c.NMX_Controller/SetStaticConfig", helloBytes(2, 5), "0", codes.OK},
		{"upstream error unchanged", "/nmx_c.NMX_Controller/Hello", helloBytes(2, 4), "7", codes.PermissionDenied},
	} {
		t.Run(tt.name, func(t *testing.T) {
			received := make(chan []byte, 1)
			backend := httptest.NewServer(h2c.NewHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, e := io.ReadAll(r.Body)
				if e != nil {
					t.Error(e)
				}
				received <- b
				w.Header().Set("Content-Type", "application/grpc")
				w.Header().Set("Trailer", "Grpc-Status")
				w.WriteHeader(200)
				if tt.code == "0" {
					_, _ = w.Write(grpcFrame([]byte("real-simulator-response")))
				}
				w.Header().Set("Grpc-Status", tt.code)
			}), &http2.Server{}))
			defer backend.Close()
			u, _ := url.Parse(backend.URL)
			host, port, _ := net.SplitHostPort(u.Host)
			n, _ := strconv.Atoi(port)
			front := httptest.NewServer(NMXCHandler(Endpoint{Host: host, Port: n}, 4))
			defer front.Close()
			u, _ = url.Parse(front.URL)
			conn, e := grpc.NewClient(u.Host, grpc.WithTransportCredentials(insecure.NewCredentials()))
			if e != nil {
				t.Fatal(e)
			}
			defer conn.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			in := helloBytes(2, 5)
			var out []byte
			e = conn.Invoke(ctx, tt.path, &in, &out, grpc.ForceCodec(nmxRawCodec{}))
			if status.Code(e) != tt.status {
				t.Fatalf("got=%v want=%v", e, tt.status)
			}
			if tt.status == codes.OK && string(out) != "real-simulator-response" {
				t.Fatalf("response changed: %x", out)
			}
			select {
			case got := <-received:
				if !bytes.Equal(got, grpcFrame(tt.want)) {
					t.Fatalf("upstream request=%x", got)
				}
			case <-ctx.Done():
				t.Fatal("no upstream request")
			}
		})
	}
}
