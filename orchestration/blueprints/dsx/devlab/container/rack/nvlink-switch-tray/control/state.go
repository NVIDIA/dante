// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package main

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"syscall"
	"time"
)

const (
	api       = "nvue-rest-api"
	manager   = "nmx-controller"
	telemetry = "nmx-telemetry"
	root      = "/var/lib/devlab-nvos"
	jail      = "/var/lib/devlab-nvos-ssh/chroot"
	socket    = "/run/control.sock"
)

var services = []string{api, manager, telemetry}
var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)
var staging = regexp.MustCompile(`^/home/admin/certs/[0-9]{4}-[0-9]{2}-[0-9]{2}_[0-9]{2}-[0-9]{2}-[0-9]{2}_[0-9]{3}/(ca\.pem|client\.pem|client\.key)$`)

type material struct{ Cert, Key []byte }
type binding struct {
	Entity, CA string
	Active     bool
}
type configuration struct {
	Version   uint64
	Material  map[string]material
	Bindings  map[string]binding
	Cluster   string
	AppStates map[string]string
}
type controller struct {
	mu         sync.RWMutex
	changed    chan struct{}
	current    configuration
	revisions  map[string]configuration
	applied    string
	sshPending *configuration
	bootstrap  *tls.Config
	assets     *os.Root
	filename   string
}

func fresh() configuration {
	return configuration{Material: map[string]material{}, Bindings: map[string]binding{}, AppStates: map[string]string{}, Cluster: "disabled"}
}
func (c configuration) clone() configuration {
	d := fresh()
	d.Version = c.Version
	d.Cluster = c.Cluster
	for k, v := range c.Material {
		d.Material[k] = v
	}
	for k, v := range c.Bindings {
		d.Bindings[k] = v
	}
	for k, v := range c.AppStates {
		d.AppStates[k] = v
	}
	return d
}
func certFor(m material) (*x509.Certificate, error) {
	b, _ := pem.Decode(m.Cert)
	if b == nil || b.Type != "CERTIFICATE" {
		return nil, errors.New("invalid certificate PEM")
	}
	return x509.ParseCertificate(b.Bytes)
}
func (c configuration) transport(service string) (*tls.Config, error) {
	b := c.Bindings[service]
	if !b.Active {
		return nil, nil
	}
	m, ok := c.Material[b.Entity]
	if !ok {
		return nil, errors.New("unknown entity certificate")
	}
	pair, err := tls.X509KeyPair(m.Cert, m.Key)
	if err != nil {
		return nil, err
	}
	ca := c.Material[b.CA]
	cert, err := certFor(ca)
	if err != nil || !cert.IsCA {
		return nil, errors.New("invalid issuing CA")
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca.Cert) {
		return nil, errors.New("invalid trust bundle")
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, err
	}
	intermediates := x509.NewCertPool()
	for _, der := range pair.Certificate[1:] {
		crt, err := x509.ParseCertificate(der)
		if err != nil {
			return nil, err
		}
		intermediates.AddCert(crt)
	}
	if _, err = leaf.Verify(x509.VerifyOptions{Roots: pool, Intermediates: intermediates, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); err != nil {
		return nil, fmt.Errorf("server certificate: %w", err)
	}
	return &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{pair}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool, NextProtos: []string{"h2", "http/1.1"}, SessionTicketsDisabled: true}, nil
}
func (c *controller) commit(d configuration) error {
	for _, s := range services {
		if _, err := d.transport(s); err != nil {
			return err
		}
	}
	d.Version = c.current.Version + 1
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(c.filename), ".pending-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Sync()
	}
	err = errors.Join(err, tmp.Close())
	if err != nil {
		return err
	}
	if err = os.Rename(tmp.Name(), c.filename); err != nil {
		return err
	}
	c.current = d
	close(c.changed)
	c.changed = make(chan struct{})
	return nil
}
func loadController() (*controller, error) {
	f := filepath.Join(root, "applied.json")
	d := fresh()
	if data, err := os.ReadFile(f); err == nil {
		if err = json.Unmarshal(data, &d); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, s := range services {
		if _, err := d.transport(s); err != nil {
			return nil, err
		}
	}
	pair, err := tls.LoadX509KeyPair("/etc/devlab/nvos-tls/tls.crt", "/etc/devlab/nvos-tls/tls.key")
	if err != nil {
		return nil, err
	}
	assets, err := os.OpenRoot(jail)
	if err != nil {
		return nil, err
	}
	return &controller{current: d, changed: make(chan struct{}), filename: f, assets: assets, revisions: map[string]configuration{}, bootstrap: &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{pair}, NextProtos: []string{"h2", "http/1.1"}, SessionTicketsDisabled: true}}, nil
}
func (c *controller) staged(uri, leaf string) ([]byte, error) {
	const prefix = "file://"
	if len(uri) <= len(prefix) || uri[:len(prefix)] != prefix {
		return nil, errors.New("expected a staged file URI")
	}
	name := uri[len(prefix):]
	if !staging.MatchString(name) || filepath.Base(name) != leaf {
		return nil, errors.New("invalid staged filename")
	}
	// Each lookup is contained by the kernel under the upload directory. Never open the rest of the chroot.
	dir, err := c.assets.OpenRoot("home/admin/certs")
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	f, err := dir.Open(filepath.Base(filepath.Dir(name)) + "/" + leaf)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > 65536 {
		return nil, errors.New("invalid staged file")
	}
	data, err := io.ReadAll(io.LimitReader(f, 65537))
	if len(data) > 65536 {
		return nil, errors.New("oversize PEM")
	}
	return data, err
}
func (c *controller) authorizedConnection(service string, peer *tls.ConnectionState) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	config, err := c.current.transport(service)
	if err != nil {
		return false
	}
	if config == nil {
		return true
	}
	if peer == nil || len(peer.PeerCertificates) == 0 {
		return false
	}
	chain := x509.NewCertPool()
	for _, v := range peer.PeerCertificates[1:] {
		chain.AddCert(v)
	}
	_, err = peer.PeerCertificates[0].Verify(x509.VerifyOptions{Roots: config.ClientCAs, Intermediates: chain, CurrentTime: time.Now(), KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}})
	return err == nil
}

func setSocketGroup(path string, info os.FileInfo) error {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return errors.New("missing staging directory owner")
	}
	return os.Chown(path, -1, int(stat.Gid))
}
