// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package web_host composes independent HTTP applications on a shared listener.
package web_host

import (
	"fmt"
	"net"
	"net/http"
	"path"
	"strconv"
	"strings"
)

type Mount struct {
	Path    string
	Handler http.Handler
}

type Config struct {
	Host          string
	Port          int
	Fallback      http.Handler
	Mounts        []Mount
	ReservedPaths []string
}

type Server struct{ server *http.Server }

// NewServer rejects overlapping application routes before constructing the mux.
// ReservedPaths are routes owned by the fallback application, supplied by its caller.
func NewServer(conf Config) (Server, error) {
	if conf.Fallback == nil {
		return Server{}, fmt.Errorf("HTTP host requires a fallback handler")
	}
	paths := append([]string(nil), conf.ReservedPaths...)
	mux := http.NewServeMux()
	mux.Handle("/", conf.Fallback)
	for _, mount := range conf.Mounts {
		base := strings.TrimSuffix(mount.Path, "/")
		if mount.Handler == nil || !strings.HasPrefix(base, "/") || base == "" || path.Clean(base) != base || strings.ContainsAny(base, "{}?#\\ \t\r\n") {
			return Server{}, fmt.Errorf("invalid HTTP application mount %q", mount.Path)
		}
		for _, reserved := range paths {
			other := strings.TrimSuffix(reserved, "/")
			if base == other || strings.HasPrefix(base, other+"/") || strings.HasPrefix(other, base+"/") {
				return Server{}, fmt.Errorf("HTTP application path %s overlaps reserved path %s", mount.Path, reserved)
			}
		}
		paths = append(paths, mount.Path)
		// The application owns both its exact entry point and its subtree.
		mux.Handle(base, mount.Handler)
		mux.Handle(base+"/", mount.Handler)
	}
	if conf.Host == "" {
		conf.Host = "127.0.0.1"
	}
	return Server{server: &http.Server{Addr: net.JoinHostPort(conf.Host, strconv.Itoa(conf.Port)), Handler: mux}}, nil
}

func (s Server) Handler() http.Handler { return s.server.Handler }
func (s Server) Listen() error         { return s.server.ListenAndServe() }
