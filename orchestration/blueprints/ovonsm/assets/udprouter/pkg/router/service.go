// SPDX-FileCopyrightText: Copyright (c) 2025 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package router

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"time"

	"github.com/nvidia/dante/src/udprouter/pkg/binding"
	"github.com/nvidia/dante/src/udprouter/pkg/config"
	"github.com/nvidia/dante/src/udprouter/pkg/http"
	"github.com/nvidia/dante/src/udprouter/pkg/log"
)

// ServiceConfig holds the configuration for running the router service.
type ServiceConfig struct {
	ConfigPath       string        `helptext:"Path to configuration file"`
	DisableAuth      bool          `helptext:"Disable authentication (for development/testing)"`
	PublicAddr       string        `helptext:"Public IP address for STUN responses (overrides config)"`
	PublicAddrV6     string        `helptext:"IPv6 public address for STUN responses (dual-stack mode)"`
	ListenAddr       string        `helptext:"UDP IPv4 listen address (overrides config)"`
	ListenAddrV6     string        `helptext:"UDP IPv6 listen address (overrides config)"`
	HTTPListenAddr   string        `helptext:"HTTP listen address (overrides config)"`
	NoTrafficTimeout time.Duration `helptext:"Override idle timeout for testing (0 uses config default)"`
}

// Service holds the running router components.
type Service struct {
	Router     *Router
	HTTPServer *http.Server
	Store      binding.Store
	Config     *config.Config
	logger     *slog.Logger
	cancel     context.CancelFunc
}

// StartService starts the router service and returns a Service for control.
func StartService(cfg ServiceConfig) (*Service, error) {
	// Load configuration
	var appCfg *config.Config
	var err error

	if cfg.ConfigPath != "" {
		appCfg, err = config.LoadWithOverrides(cfg.ConfigPath)
		if err != nil {
			return nil, fmt.Errorf("error loading config: %w", err)
		}
	} else {
		// No config file - load from environment variables
		appCfg, err = config.LoadFromEnv()
		if err != nil {
			return nil, fmt.Errorf("error loading config from environment: %w", err)
		}
	}

	// Apply overrides
	if cfg.DisableAuth {
		appCfg.Auth.DisableAuth = true
	}
	if cfg.PublicAddr != "" {
		appCfg.UDP.PublicAddr = cfg.PublicAddr
	}
	if cfg.PublicAddrV6 != "" {
		appCfg.UDP.PublicAddrV6 = cfg.PublicAddrV6
	}
	if cfg.ListenAddr != "" {
		appCfg.UDP.ListenAddr = cfg.ListenAddr
	}
	if cfg.ListenAddrV6 != "" {
		appCfg.UDP.ListenAddrV6 = cfg.ListenAddrV6
	}
	if cfg.HTTPListenAddr != "" {
		appCfg.HTTP.ListenAddr = cfg.HTTPListenAddr
	}
	if cfg.NoTrafficTimeout != 0 {
		appCfg.Binding.NoTrafficTimeout = cfg.NoTrafficTimeout
	}

	if err := appCfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid configuration: %w", err)
	}

	// Initialize logging
	log.Init(log.Config{
		Level:  appCfg.Logging.Level,
		Format: appCfg.Logging.Format,
	})

	logger := log.Logger()

	logger.Info("starting UDP router",
		"udpAddr", net.JoinHostPort(appCfg.UDP.ListenAddr, strconv.Itoa(appCfg.UDP.ListenPort)),
		"httpApiAddr", net.JoinHostPort(appCfg.HTTP.ListenAddr, strconv.Itoa(appCfg.HTTP.ListenPort)),
		"httpMetricsAddr", net.JoinHostPort(appCfg.HTTP.ListenAddr, strconv.Itoa(appCfg.HTTP.MetricsPort)),
		"listeners", appCfg.UDP.NumListenerThreads)

	store := createBindingStore(appCfg)

	udpRouter, err := New(*appCfg, store)
	if err != nil {
		store.Close()
		return nil, fmt.Errorf("failed to create UDP router: %w", err)
	}

	httpServer := http.NewServer(http.ServerConfig{
		ListenAddr:  appCfg.HTTP.ListenAddr,
		ListenPort:  appCfg.HTTP.ListenPort,
		MetricsPort: appCfg.HTTP.MetricsPort,
		AuthConfig:  appCfg.Auth,
		PrivateDns:  appCfg.HTTP.PrivateDns,
	}, store)

	go func() {
		if err := udpRouter.Start(); err != nil {
			logger.Error("UDP router error", "error", err)
		}
	}()

	go func() {
		if err := httpServer.Start(); err != nil {
			logger.Error("HTTP server error", "error", err)
		}
	}()

	_, cancel := context.WithCancel(context.Background())

	return &Service{
		Router:     udpRouter,
		HTTPServer: httpServer,
		Store:      store,
		Config:     appCfg,
		logger:     logger,
		cancel:     cancel,
	}, nil
}

// PoolStats returns pool statistics (gets, puts, blocks) from the router's pools.
func (s *Service) PoolStats() (gets, puts, blocks uint64) {
	return s.Router.PoolStats()
}

// Stop gracefully shuts down the router service.
func (s *Service) Stop() error {
	s.cancel()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	s.logger.Info("shutting down services")

	if err := s.HTTPServer.Shutdown(ctx); err != nil {
		s.logger.Error("HTTP server shutdown error", "error", err)
	}

	if err := s.Router.Stop(); err != nil {
		s.logger.Error("UDP router stop error", "error", err)
	}

	s.Store.Close()
	s.logger.Info("shutdown complete")
	return nil
}

// GetHTTPAddr returns the HTTP API address.
func (s *Service) GetHTTPAddr() string {
	return "http://" + net.JoinHostPort(s.Config.HTTP.ListenAddr, strconv.Itoa(s.Config.HTTP.ListenPort))
}

// GetUDPAddr returns the UDP router address.
func (s *Service) GetUDPAddr() string {
	return net.JoinHostPort(s.Config.UDP.ListenAddr, strconv.Itoa(s.Config.UDP.ListenPort))
}

func createBindingStore(cfg *config.Config) binding.Store {
	// Use PublicAddr for STUN candidates if configured, otherwise fall back to ListenAddr
	publicAddr := cfg.UDP.PublicAddr
	if publicAddr == "" {
		publicAddr = cfg.UDP.ListenAddr
	}

	// Use PrivateStunAddr for Kit to connect to (internal DNS), otherwise fall back to publicAddr
	stunServerAddr := cfg.HTTP.PrivateStunAddr
	if stunServerAddr == "" {
		stunServerAddr = publicAddr
	}

	return binding.NewMemoryStore(binding.MemoryStoreConfig{
		PublicAddr:              publicAddr,
		StunPort:                cfg.UDP.ListenPort,
		StunServerAddr:          stunServerAddr, // Internal DNS for Kit to do STUN
		DefaultMaxSessionLength: cfg.Binding.DefaultMaxSessionLength,
		PreAllocatedSessions:    cfg.Binding.PreAllocatedSessions,
		NoTrafficTimeout:        cfg.Binding.NoTrafficTimeout,
	})
}
