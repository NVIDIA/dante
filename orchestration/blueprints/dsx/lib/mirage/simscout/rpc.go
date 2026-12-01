// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package simscout

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"sync"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/reflection"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

var schemas = struct {
	sync.Mutex
	entries map[string]protoreflect.ServiceDescriptor
}{entries: map[string]protoreflect.ServiceDescriptor{}}

type RPC interface {
	Call(context.Context, string, map[string]any) (map[string]any, error)
	Close() error
}
type rpcClient struct {
	conn    *grpc.ClientConn
	service protoreflect.ServiceDescriptor
}

func dial(ctx context.Context, c Config, h Host, r Record) (RPC, error) {
	u, _ := url.Parse(c.Endpoint)
	pem, e := os.ReadFile(c.CAFile)
	if e != nil {
		return nil, e
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("invalid Core CA")
	}
	t := &tls.Config{RootCAs: roots, ServerName: u.Hostname(), MinVersion: tls.VersionTLS12}
	if len(r.Certificate) > 0 {
		pair, e := tls.X509KeyPair(r.Certificate, r.Key)
		if e != nil {
			return nil, fmt.Errorf("invalid machine credential")
		}
		t.Certificates = []tls.Certificate{pair}
	}
	d := &net.Dialer{Timeout: 10 * time.Second, LocalAddr: &net.TCPAddr{IP: net.ParseIP(h.SourceIP)}}
	conn, e := grpc.NewClient(u.Host, grpc.WithTransportCredentials(credentials.NewTLS(t)), grpc.WithContextDialer(func(ctx context.Context, address string) (net.Conn, error) { return d.DialContext(ctx, "tcp", address) }), grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(4<<20), grpc.MaxCallSendMsgSize(4<<20)))
	if e != nil {
		return nil, e
	}
	bounded, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// Schema descriptors are immutable and shared across the fleet. Keeping a
	// reflected graph per machine would make large fleets unnecessarily costly.
	schemaKey := c.Endpoint + ":" + digest(string(pem))
	schemas.Lock()
	s := schemas.entries[schemaKey]
	if s == nil {
		s, e = reflection.Forge(bounded, conn)
		if e == nil {
			schemas.entries[schemaKey] = s
		}
	}
	schemas.Unlock()
	if e != nil {
		conn.Close()
		return nil, fmt.Errorf("Core schema unavailable")
	}
	return &rpcClient{conn: conn, service: s}, nil
}
func (c *rpcClient) Close() error { return c.conn.Close() }
func (c *rpcClient) Call(ctx context.Context, name string, payload map[string]any) (map[string]any, error) {
	m := c.service.Methods().ByName(protoreflect.Name(name))
	if m == nil {
		return nil, fmt.Errorf("missing Core operation %s", name)
	}
	b, e := json.Marshal(payload)
	if e != nil {
		return nil, e
	}
	in, out := dynamicpb.NewMessage(m.Input()), dynamicpb.NewMessage(m.Output())
	if e = protojson.Unmarshal(b, in); e != nil {
		return nil, fmt.Errorf("incompatible %s request", name)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if e = c.conn.Invoke(ctx, "/forge.Forge/"+name, in, out); e != nil {
		return nil, fmt.Errorf("%s returned %s", name, status.Code(e))
	}
	b, e = (protojson.MarshalOptions{UseProtoNames: true}).Marshal(out)
	if e != nil {
		return nil, e
	}
	v := map[string]any{}
	e = json.Unmarshal(b, &v)
	return v, e
}
