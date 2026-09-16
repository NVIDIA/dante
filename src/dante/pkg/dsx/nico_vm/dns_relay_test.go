// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestDNSRelayTCP(t *testing.T) {
	asset, err := os.ReadFile("assets/nico-local/k8s/dhcp-relay.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var config struct{ Data map[string]string }
	if err := yaml.Unmarshal(asset, &config); err != nil {
		t.Fatal(err)
	}
	const check = `
import ast
import ipaddress
import socket
import struct
import sys
import threading

tree = ast.parse(sys.stdin.read())
functions = ast.Module(body=[n for n in tree.body if isinstance(n, ast.FunctionDef)], type_ignores=[])
exec(compile(functions, '<relay>', 'exec'))
DNS_RECORDS = {'carbide-static-pxe.forge': ipaddress.IPv4Address('192.168.49.202').packed}

def query(name, kind=1):
    labels = b''.join(bytes([len(part)]) + part.encode() for part in name.split('.'))
    return struct.pack('!HHHHHH', 123, 256, 1, 0, 0, 0) + labels + b'\0' + struct.pack('!HH', kind, 1)

client, server = socket.socketpair()
client.settimeout(3)
worker = threading.Thread(target=proxy_dns_tcp, args=(server, ('local-test', 0)), daemon=True)
worker.start()
with client, client.makefile('rb') as stream:
    # Both address families must use the local records on a reused TCP connection.
    for kind in (1, 28):
        packet = query('carbide-static-pxe.forge', kind)
        frame = struct.pack('!H', len(packet)) + packet
        for byte in frame:
            client.sendall(bytes([byte]))
        size = struct.unpack('!H', stream.read(2))[0]
        assert stream.read(size) == local_dns_response(packet)
worker.join(3)
assert not worker.is_alive()

# Unrecognized names still go to the configured DNS server over TCP.
with socket.socket() as upstream:
    upstream.bind(('127.0.0.1', 0))
    upstream.listen()
    upstream.settimeout(3)
    DNS_UPSTREAM = upstream.getsockname()
    packet = query('other.example')
    response = packet[:2] + struct.pack('!H', 0x8183) + packet[4:]
    def serve_upstream():
        peer, _ = upstream.accept()
        with peer, peer.makefile('rb') as stream:
            size = struct.unpack('!H', stream.read(2))[0]
            assert stream.read(size) == packet
            peer.sendall(struct.pack('!H', len(response)) + response)
    responder = threading.Thread(target=serve_upstream, daemon=True)
    responder.start()
    client, server = socket.socketpair()
    client.settimeout(3)
    worker = threading.Thread(target=proxy_dns_tcp, args=(server, ('local-test', 0)), daemon=True)
    worker.start()
    with client, client.makefile('rb') as stream:
        client.sendall(struct.pack('!H', len(packet)) + packet)
        size = struct.unpack('!H', stream.read(2))[0]
        assert stream.read(size) == response
    worker.join(3)
    responder.join(3)
    assert not worker.is_alive() and not responder.is_alive()

# When the site DNS answers NXDOMAIN and a fallback resolver is configured,
# the same query is re-asked over TCP at the fallback and its answer returned.
with socket.socket() as upstream, socket.socket() as fallback:
    for listener in (upstream, fallback):
        listener.bind(('127.0.0.1', 0))
        listener.listen()
        listener.settimeout(3)
    DNS_UPSTREAM = upstream.getsockname()
    DNS_FALLBACK = fallback.getsockname()
    packet = query('public.example')
    nxdomain = packet[:2] + struct.pack('!H', 0x8183) + packet[4:]
    answer = packet[:2] + struct.pack('!HHHHH', 0x8180, 1, 1, 0, 0) + packet[12:] + b'\xc0\x0c' + struct.pack('!HHIH', 1, 1, 60, 4) + bytes([203, 0, 113, 7])
    def serve(listener, reply):
        peer, _ = listener.accept()
        with peer, peer.makefile('rb') as stream:
            size = struct.unpack('!H', stream.read(2))[0]
            assert stream.read(size) == packet
            peer.sendall(struct.pack('!H', len(reply)) + reply)
    responders = [threading.Thread(target=serve, args=(upstream, nxdomain), daemon=True),
                  threading.Thread(target=serve, args=(fallback, answer), daemon=True)]
    for responder in responders:
        responder.start()
    client, server = socket.socketpair()
    client.settimeout(3)
    worker = threading.Thread(target=proxy_dns_tcp, args=(server, ('local-test', 0)), daemon=True)
    worker.start()
    with client, client.makefile('rb') as stream:
        client.sendall(struct.pack('!H', len(packet)) + packet)
        size = struct.unpack('!H', stream.read(2))[0]
        assert stream.read(size) == answer
    worker.join(3)
    for responder in responders:
        responder.join(3)
    assert not worker.is_alive() and not any(r.is_alive() for r in responders)
`
	command := exec.Command("python3", "-c", check)
	command.Stdin = strings.NewReader(config.Data["relay.py"])
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("DNS TCP relay test: %v\n%s", err, output)
	}
}
