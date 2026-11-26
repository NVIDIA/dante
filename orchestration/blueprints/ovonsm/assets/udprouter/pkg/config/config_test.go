// SPDX-FileCopyrightText: Copyright (c) 2025 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"os"
	"testing"
)

func TestLoadFromEnv(t *testing.T) {
	// Set environment variables
	os.Setenv("UDPROUTER_UDP_LISTEN_PORT", "5004")
	os.Setenv("UDPROUTER_UDP_LISTEN_ADDR", "0.0.0.0")
	os.Setenv("UDPROUTER_UDP_PUBLIC_ADDR", "1.2.3.4")
	os.Setenv("UDPROUTER_HTTP_LISTEN_ADDR", "0.0.0.0")
	os.Setenv("UDPROUTER_HTTP_LISTEN_PORT", "8000")
	os.Setenv("UDPROUTER_AUTH_DISABLE_AUTH", "true")
	os.Setenv("UDPROUTER_AUTH_JWKS_URL", "http://notary.example.com/.well-known/jwks.json")
	os.Setenv("UDPROUTER_BINDING_BACKEND", "memory")
	os.Setenv("UDPROUTER_LOGGING_LEVEL", "debug")
	os.Setenv("UDPROUTER_LOGGING_FORMAT", "json")
	defer func() {
		os.Unsetenv("UDPROUTER_UDP_LISTEN_PORT")
		os.Unsetenv("UDPROUTER_UDP_LISTEN_ADDR")
		os.Unsetenv("UDPROUTER_UDP_PUBLIC_ADDR")
		os.Unsetenv("UDPROUTER_HTTP_LISTEN_ADDR")
		os.Unsetenv("UDPROUTER_HTTP_LISTEN_PORT")
		os.Unsetenv("UDPROUTER_AUTH_DISABLE_AUTH")
		os.Unsetenv("UDPROUTER_AUTH_JWKS_URL")
		os.Unsetenv("UDPROUTER_BINDING_BACKEND")
		os.Unsetenv("UDPROUTER_LOGGING_LEVEL")
		os.Unsetenv("UDPROUTER_LOGGING_FORMAT")
	}()

	cfg, err := LoadFromEnv()
	if err != nil {
		t.Fatalf("LoadFromEnv failed: %v", err)
	}

	// Verify UDP config
	if cfg.UDP.ListenPort != 5004 {
		t.Errorf("UDP.ListenPort = %d, want 5004", cfg.UDP.ListenPort)
	}
	if cfg.UDP.PublicAddr != "1.2.3.4" {
		t.Errorf("UDP.PublicAddr = %s, want 1.2.3.4", cfg.UDP.PublicAddr)
	}

	// Verify HTTP config
	if cfg.HTTP.ListenAddr != "0.0.0.0" {
		t.Errorf("HTTP.ListenAddr = %s, want 0.0.0.0", cfg.HTTP.ListenAddr)
	}
	if cfg.HTTP.ListenPort != 8000 {
		t.Errorf("HTTP.ListenPort = %d, want 8000", cfg.HTTP.ListenPort)
	}

	// Verify Auth config
	if !cfg.Auth.DisableAuth {
		t.Errorf("Auth.DisableAuth = %v, want true", cfg.Auth.DisableAuth)
	}
	if cfg.Auth.JWKSUrl != "http://notary.example.com/.well-known/jwks.json" {
		t.Errorf("Auth.JWKSUrl = %s, want http://notary.example.com/.well-known/jwks.json", cfg.Auth.JWKSUrl)
	}

	// Verify Binding config
	if cfg.Binding.Backend != "memory" {
		t.Errorf("Binding.Backend = %s, want memory", cfg.Binding.Backend)
	}

	// Verify Logging config
	if cfg.Logging.Level != "debug" {
		t.Errorf("Logging.Level = %s, want debug", cfg.Logging.Level)
	}
	if cfg.Logging.Format != "json" {
		t.Errorf("Logging.Format = %s, want json", cfg.Logging.Format)
	}
}

func TestLoadFromEnvDefaults(t *testing.T) {
	// Clear any existing env vars that might interfere
	os.Unsetenv("UDPROUTER_UDP_LISTEN_PORT")
	os.Unsetenv("UDPROUTER_UDP_LISTEN_ADDR")

	cfg, err := LoadFromEnv()
	if err != nil {
		t.Fatalf("LoadFromEnv failed: %v", err)
	}

	// Verify defaults are applied
	if cfg.UDP.ListenPort != 3478 {
		t.Errorf("UDP.ListenPort = %d, want default 3478", cfg.UDP.ListenPort)
	}
	if cfg.HTTP.ListenAddr != "127.0.0.1" {
		t.Errorf("HTTP.ListenAddr = %s, want default 127.0.0.1", cfg.HTTP.ListenAddr)
	}
	if cfg.HTTP.ListenPort != 8000 {
		t.Errorf("HTTP.ListenPort = %d, want default 8000", cfg.HTTP.ListenPort)
	}
}
