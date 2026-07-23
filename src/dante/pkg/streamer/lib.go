// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package streamer provides a web-based streaming client for Dante.
// It serves an embedded web application for streaming content from Kit applications.
package streamer

import (
	"embed"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
)

//go:embed build/*
var content embed.FS

type staticHandler struct {
}

func (s *staticHandler) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	u, err := url.Parse(req.RequestURI)
	if err != nil {
		log.Error(fmt.Sprintf("Invalid request URI passed: %s", err))
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	p := u.Path
	if p == "/" {
		p = "index.html"
	}
	p = filepath.Clean(filepath.Join("build", p))

	f, err := content.Open(p)
	if errors.Is(err, os.ErrNotExist) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if err != nil {
		log.Warn(fmt.Sprintf("failed to read embedded file: %s", err))
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	defer f.Close()

	ext := filepath.Ext(p)
	ct := "text/plain"
	switch ext {
	case ".js":
		ct = "text/javascript"
	case ".html":
		ct = "text/html"
	case ".css":
		ct = "text/css"
	case ".ttf":
		ct = "font/ttf"
	}
	w.Header().Add("Content-Type", ct)

	w.WriteHeader(http.StatusOK)
	_, err = io.Copy(w, f)
	if err != nil {
		log.Warn(fmt.Sprintf("failed to write file to user: %s", err))
		return
	}
}

type Config struct {
	Host          string
	Port          int
	ReportFile    string
	UseLiveReport bool
}

type Server struct {
	conf   Config
	server *http.Server
}

func NewServer(conf Config) (Server, error) {
	if conf.Host == "" {
		conf.Host = "127.0.0.1"
	}

	h := &staticHandler{}
	s := &http.Server{
		Handler: h,
	}
	return Server{conf: conf, server: s}, nil
}

func (s Server) Listen() error {
	listener, err := net.Listen("tcp", fmt.Sprintf("%s:%d", s.conf.Host, s.conf.Port))
	if err != nil {
		return err
	}
	defer listener.Close()
	return s.server.Serve(listener)
}

type GetLinkRequest struct {
	MaxReconnects int

	// An optional SessionID
	// If passed, the proxy will record the
	// NVCF Request ID for this session ID
	// Then, a stream client can call "GetReqID" with its session ID
	SessionID string

	AdditionalParams map[string]string
}

func GetLink(conf tasks.WorkflowConfig, req GetLinkRequest) string {
	out := url.URL{
		Scheme: "http",
		Host:   fmt.Sprintf("%s:%d", conf.Global.Streamer.Host, conf.Global.Streamer.Port),
	}
	params := make(url.Values)
	ip := "127.0.0.1"

	// NOTE acwrenn
	// Originally, we would check if we were in an NVCF specific environment
	// Since there are ONLY NVCF specific environments now,
	// No reason to check anymore.
	// The proxy DANTE is running will handle local/hybrid selection.
	// Use additionalParams when a workflow needs to pass explicit stream endpoints.
	if conf.Global.Proxy.Host != "0.0.0.0" && conf.Global.Proxy.Host != "" {
		ip = conf.Global.Proxy.Host
	}
	params.Set("signalingserver", ip)
	if conf.Global.Proxy.Port != 0 {
		params.Set("signalingport", fmt.Sprintf("%d", conf.Global.Proxy.Port))
	}
	useNVCF := conf.Global.Environment != tasks.EnvironmentGenericK8s &&
		conf.Global.Environment != tasks.EnvironmentMicrok8s
	params.Set("useNVCF", strconv.FormatBool(useNVCF))

	// Handle overrides last
	// Using set allows us to pass env specific items above
	if conf.Global.Streamer.MaxReconnectsOverride != 0 {
		params.Set("maxReconnects", fmt.Sprintf("%d", conf.Global.Streamer.MaxReconnectsOverride))
	} else {
		params.Set("maxReconnects", fmt.Sprintf("%d", req.MaxReconnects))
	}
	params.Set("showControls", strconv.FormatBool(conf.Global.Streamer.ShowControls))

	// Propagate desired stream resolution to web client
	if conf.Global.Streamer.Width != 0 {
		params.Set("width", fmt.Sprintf("%d", conf.Global.Streamer.Width))
	}
	if conf.Global.Streamer.Height != 0 {
		params.Set("height", fmt.Sprintf("%d", conf.Global.Streamer.Height))
	}
	if conf.Global.Streamer.MediaServerOverride != "" {
		params.Set("mediaserver", conf.Global.Streamer.MediaServerOverride)
	}
	if conf.Global.Streamer.MediaPortOverride != 0 {
		params.Set("mediaport", fmt.Sprintf("%d", conf.Global.Streamer.MediaPortOverride))
	}
	if req.SessionID != "" {
		params.Set("sessionId", req.SessionID)
	}

	if conf.Global.Streamer.SignalingPortOverride != 0 {
		params.Set("signalingport", fmt.Sprintf("%d", conf.Global.Streamer.SignalingPortOverride))
	}
	if conf.Global.Streamer.SignalingServerOverride != "" {
		params.Set("signalingserver", conf.Global.Streamer.SignalingServerOverride)
	}
	params.Set("forceWSS", strconv.FormatBool(conf.Global.Streamer.ForceWSS))

	// AdditionalParams LAST
	// This allows us to totally override any weird behavior above
	for key, value := range req.AdditionalParams {
		params.Set(key, value)
	}

	out.RawQuery = params.Encode()
	return out.String()
}
