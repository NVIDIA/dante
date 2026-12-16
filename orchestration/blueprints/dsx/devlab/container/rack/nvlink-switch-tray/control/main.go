// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type serviceListener struct {
	net.Listener
	c       *controller
	service string
}

func (l serviceListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	l.c.mu.RLock()
	secure := l.service == api || l.c.current.Bindings[l.service].Active
	l.c.mu.RUnlock()
	if !secure {
		return conn, nil
	}
	return tls.Server(conn, &tls.Config{MinVersion: tls.VersionTLS12, GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
		l.c.mu.RLock()
		defer l.c.mu.RUnlock()
		conf, err := l.c.current.transport(l.service)
		if err == nil && conf == nil {
			if l.service == api {
				return l.c.bootstrap, nil
			}
			return nil, errors.New("TLS binding changed")
		}
		return conf, err
	}}), nil
}
func backend(address string, h2 bool) *httputil.ReverseProxy {
	p := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "http", Host: address})
	protocols := new(http.Protocols)
	if h2 {
		protocols.SetUnencryptedHTTP2(true)
	} else {
		protocols.SetHTTP1(true)
	}
	p.Transport = &http.Transport{Protocols: protocols, MaxIdleConnsPerHost: 16}
	return p
}
func (c *controller) serve(service, addr string, h http.Handler) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetHTTP2(true)
	protocols.SetUnencryptedHTTP2(service == manager)
	s := http.Server{Protocols: protocols, ReadHeaderTimeout: 8 * time.Second, IdleTimeout: 60 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !c.authorizedConnection(service, r.TLS) {
				http.Error(w, "client certificate required", 403)
				return
			}
			ctx, cancel := context.WithCancel(r.Context())
			defer cancel()
			// Cancel existing streams when a new binding invalidates their connection.
			c.mu.RLock()
			changed := c.changed
			c.mu.RUnlock()
			go func() {
				for {
					select {
					case <-ctx.Done():
						return
					case <-changed:
						c.mu.RLock()
						changed = c.changed
						c.mu.RUnlock()
						if !c.authorizedConnection(service, r.TLS) {
							cancel()
							return
						}
					}
				}
			}()
			h.ServeHTTP(w, r.WithContext(ctx))
		})}
	return s.Serve(serviceListener{ln, c, service})
}
func run() error {
	c, err := loadController()
	if err != nil {
		return err
	}
	defer c.assets.Close()
	user := os.Getenv("INFRASIM_NVOS_ADMIN_USERNAME")
	pass := os.Getenv("INFRASIM_NVOS_ADMIN_PASSWORD")
	if user == "" || pass == "" {
		return errors.New("missing NVOS administrator")
	}
	var inventory switchInventory
	data, err := os.ReadFile("/etc/devlab/nvos.json")
	if err != nil {
		return err
	}
	if err = json.Unmarshal(data, &inventory); err != nil {
		return err
	}
	localAPI := backend("127.0.0.1:18443", false)
	dispatch := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || subtle.ConstantTimeCompare([]byte(user), []byte(u)) != 1 || subtle.ConstantTimeCompare([]byte(pass), []byte(p)) != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="nvueapi"`)
			http.Error(w, "unauthorized", 401)
			return
		}
		if inventory.chassisLocation(w, r) {
			return
		}
		data, err := readObject(w, r)
		if err != nil {
			http.Error(w, "invalid request", 400)
			return
		}
		out, handled, err := c.management(r, data)
		if err != nil {
			http.Error(w, "invalid NVUE operation", 409)
			return
		}
		if handled {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(out)
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			http.Error(w, "unsupported method", 405)
			return
		}
		localAPI.ServeHTTP(w, r)
	})
	metrics := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/xcset/nvlink_domain_telemetry" || r.Method != "GET" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		fmt.Fprintf(w, "# HELP devlab_nvlink_tray_info Simulated tray inventory.\n# TYPE devlab_nvlink_tray_info gauge\ndevlab_nvlink_tray_info{serial=%q} 1\n", inventory.Serial)
	})
	sp := filepath.Join(jail, socket)
	if err := os.Remove(sp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	listener, err := net.Listen("unix", sp)
	if err != nil {
		return err
	}
	defer listener.Close()
	// The root-owned socket lives within the unprivileged account's chroot.
	if err = os.Chmod(sp, 0660); err != nil {
		return err
	}
	g, err := os.Stat(filepath.Join(jail, "home/admin/certs"))
	if err != nil {
		return err
	}
	if err = setSocketGroup(sp, g); err != nil {
		return err
	}
	errs := make(chan error, 4)
	go func() {
		s := http.Server{Handler: http.HandlerFunc(c.command), ReadTimeout: 5 * time.Second, WriteTimeout: 8 * time.Second}
		errs <- s.Serve(listener)
	}()
	go func() { errs <- c.serve(api, ":8443", dispatch) }()
	go func() { errs <- c.serve(manager, ":9370", backend("127.0.0.1:19370", true)) }()
	go func() { errs <- c.serve(telemetry, ":9352", metrics) }()
	return <-errs
}
func main() {
	var err error
	switch {
	case len(os.Args) == 3 && os.Args[1] == "-c":
		err = login(os.Args[2])
	case len(os.Args) == 2 && os.Args[1] == "serve" && !strings.HasSuffix(os.Args[0], "login"):
		err = run()
	default:
		err = errors.New("unsupported operation")
	}
	if err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
