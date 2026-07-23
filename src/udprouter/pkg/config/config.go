// SPDX-FileCopyrightText: Copyright (c) 2025 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/kelseyhightower/envconfig"
)

// Config is the root configuration for the UDP router.
// It can be loaded from a JSON file and optionally overridden by environment variables.
// All fields can be set via environment variables with the UDPROUTER_ prefix.
type Config struct {
	UDP     UDPConfig     `json:"udp" envconfig:"UDP"`
	HTTP    HTTPConfig    `json:"http" envconfig:"HTTP"`
	Auth    AuthConfig    `json:"auth" envconfig:"AUTH"`
	Binding BindingConfig `json:"binding" envconfig:"BINDING"`
	Logging LoggingConfig `json:"logging" envconfig:"LOGGING"`
	Tuning  TuningConfig  `json:"tuning" envconfig:"TUNING"`
}

// UDPConfig configures the UDP listener.
// Addressing modes:
//   - Both ListenAddr and ListenAddrV6 set → dual-stack (IPv4 + IPv6)
//   - Only ListenAddr set → IPv4 only
//   - Only ListenAddrV6 set → IPv6 only
//   - Neither set → IPv4 only on 0.0.0.0
type UDPConfig struct {
	ListenAddr         string `json:"listenAddr" envconfig:"LISTEN_ADDR"`                // IPv4 listen address (empty = no IPv4 unless ListenAddrV6 also empty)
	ListenAddrV6       string `json:"listenAddrV6" envconfig:"LISTEN_ADDR_V6"`           // IPv6 listen address (empty = no IPv6)
	ListenPort         int    `json:"listenPort" envconfig:"LISTEN_PORT" default:"3478"` // UDP port (shared by IPv4 and IPv6)
	PublicAddr         string `json:"publicAddr" envconfig:"PUBLIC_ADDR"`                // Public IPv4 address advertised to clients
	PublicAddrV6       string `json:"publicAddrV6" envconfig:"PUBLIC_ADDR_V6"`           // Public IPv6 address advertised to clients
	NumListenerThreads int    `json:"numListenerThreads" envconfig:"NUM_LISTENER_THREADS" default:"4"`
}

// HTTPConfig configures the internal HTTP API server.
type HTTPConfig struct {
	ListenAddr      string `json:"listenAddr" envconfig:"LISTEN_ADDR" default:"127.0.0.1"`
	ListenPort      int    `json:"listenPort" envconfig:"LISTEN_PORT" default:"8000"`
	MetricsPort     int    `json:"metricsPort" envconfig:"METRICS_PORT" default:"9090"`                                              // Prometheus metrics and pprof port
	PrivateDns      string `json:"privateDns" envconfig:"PRIVATE_DNS" default:"http://nvcf-sbs.nvcf-backend.svc.cluster.local:8000"` // Full URL for NICLLS to reach this instance
	PrivateStunAddr string `json:"privateStunAddr" envconfig:"PRIVATE_STUN_ADDR" default:"nvcf-sbs.nvcf-backend.svc.cluster.local"`  // Internal STUN address for Kit (no port - UDP port is appended)
}

// AuthConfig configures authentication for the HTTP API.
type AuthConfig struct {
	DisableAuth    bool     `json:"disableAuth" envconfig:"DISABLE_AUTH" default:"false"`
	JWTSecret      string   `json:"jwtSecret" envconfig:"JWT_SECRET"`
	JWKSUrl        string   `json:"jwksUrl" envconfig:"JWKS_URL"`
	JWTIssuer      string   `json:"jwtIssuer" envconfig:"JWT_ISSUER"`
	JWTAudience    []string `json:"jwtAudience" envconfig:"JWT_AUDIENCE"`
	AllowedIssuers []string `json:"allowedIssuers" envconfig:"ALLOWED_ISSUERS"`
}

// BindingConfig configures the binding storage backend.
type BindingConfig struct {
	Backend                 string        `json:"backend" envconfig:"BACKEND" default:"memory"`
	RedisAddr               string        `json:"redisAddr" envconfig:"REDIS_ADDR"`
	RedisPassword           string        `json:"redisPassword" envconfig:"REDIS_PASSWORD"`
	RedisDB                 int           `json:"redisDb" envconfig:"REDIS_DB" default:"0"`
	DefaultMaxSessionLength time.Duration `json:"defaultMaxSessionLength" envconfig:"DEFAULT_MAX_SESSION_LENGTH" default:"24h" helptext:"Default maximum session length"`
	PreAllocatedSessions    int           `json:"preAllocatedSessions" envconfig:"PRE_ALLOCATED_SESSIONS" default:"100"`
	NoTrafficTimeout        time.Duration `json:"noTrafficTimeout" envconfig:"NO_TRAFFIC_TIMEOUT" default:"30m" helptext:"Terminate binding if no traffic is seen for this duration"`
}

// LoggingConfig configures logging behavior.
type LoggingConfig struct {
	Level  string `json:"level" envconfig:"LEVEL" default:"info"`
	Format string `json:"format" envconfig:"FORMAT" default:"json"`
}

// TuningConfig contains performance tuning parameters.
type TuningConfig struct {
	BufferPoolSize int `json:"bufferPoolSize" envconfig:"BUFFER_POOL_SIZE" default:"1024" helptext:"Number of pre-allocated packet buffers per listener"`
	RecvBufferSize int `json:"recvBufferSize" envconfig:"RECV_BUFFER_SIZE" default:"4194304" helptext:"Socket receive buffer size in bytes"`
	SendBufferSize int `json:"sendBufferSize" envconfig:"SEND_BUFFER_SIZE" default:"4194304" helptext:"Socket send buffer size in bytes"`
}

// MaxPacketSize is the maximum UDP packet size (standard MTU).
const MaxPacketSize = 65535

// DefaultConfig returns a configuration with sensible defaults.
// Note: ListenAddr and ListenAddrV6 are left empty by default.
// The router uses the following logic:
//   - Both set → dual-stack
//   - Only ListenAddr set → IPv4 only
//   - Only ListenAddrV6 set → IPv6 only
//   - Neither set → IPv4 only on 0.0.0.0 (default behavior)
func DefaultConfig() *Config {
	return &Config{
		UDP: UDPConfig{
			// ListenAddr and ListenAddrV6 intentionally left empty
			// Router defaults to IPv4 on 0.0.0.0 when neither is set
			ListenPort:         3478,
			NumListenerThreads: 4,
		},
		HTTP: HTTPConfig{
			ListenAddr:  "127.0.0.1",
			ListenPort:  8000,
			MetricsPort: 9090,
		},
		Auth: AuthConfig{
			JWTSecret:      "",
			JWTIssuer:      "",
			JWTAudience:    []string{},
			AllowedIssuers: []string{},
		},
		Binding: BindingConfig{
			Backend:                 "memory",
			DefaultMaxSessionLength: 24 * time.Hour,
			PreAllocatedSessions:    100,
			NoTrafficTimeout:        30 * time.Minute,
		},
		Logging: LoggingConfig{
			Level:  "info",
			Format: "json",
		},
		Tuning: TuningConfig{
			BufferPoolSize: 1024,
			RecvBufferSize: 4 * 1024 * 1024,
			SendBufferSize: 4 * 1024 * 1024,
		},
	}
}

// LoadFromFile loads configuration from a JSON file.
func LoadFromFile(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	cfg := DefaultConfig()
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("failed to parse config file: %w", err)
	}

	return cfg, nil
}

// LoadWithOverrides loads config from a file and applies environment overrides.
// This supports backward compatibility with multiple config sources.
func LoadWithOverrides(path string, overridePaths ...string) (*Config, error) {
	cfg, err := LoadFromFile(path)
	if err != nil {
		return nil, err
	}

	// Apply override files in order
	for _, overridePath := range overridePaths {
		if _, err := os.Stat(overridePath); os.IsNotExist(err) {
			continue // Skip missing override files
		}

		overrideData, err := os.ReadFile(overridePath)
		if err != nil {
			return nil, fmt.Errorf("failed to read override file %s: %w", overridePath, err)
		}

		if err := json.Unmarshal(overrideData, cfg); err != nil {
			return nil, fmt.Errorf("failed to parse override file %s: %w", overridePath, err)
		}
	}

	// Apply environment variable overrides using envconfig
	if err := cfg.ApplyEnvOverrides(); err != nil {
		return nil, fmt.Errorf("failed to apply environment overrides: %w", err)
	}

	return cfg, nil
}

// LoadFromEnv loads configuration purely from environment variables with defaults.
func LoadFromEnv() (*Config, error) {
	cfg := DefaultConfig()
	if err := cfg.ApplyEnvOverrides(); err != nil {
		return nil, fmt.Errorf("failed to load config from environment: %w", err)
	}
	return cfg, nil
}

// ApplyEnvOverrides applies environment variable overrides to the config.
// Environment variables use the UDPROUTER_ prefix with nested prefixes for sub-configs.
// Examples:
//   - UDPROUTER_UDP_LISTEN_ADDR=0.0.0.0
//   - UDPROUTER_UDP_LISTEN_PORT=3478
//   - UDPROUTER_HTTP_LISTEN_PORT=8000
//   - UDPROUTER_AUTH_JWT_SECRET=mysecret
//   - UDPROUTER_BINDING_BACKEND=redis
//   - UDPROUTER_BINDING_REDIS_ADDR=localhost:6379
//   - UDPROUTER_LOGGING_LEVEL=debug
//   - UDPROUTER_TUNING_BUFFER_POOL_SIZE=2048
func (c *Config) ApplyEnvOverrides() error {
	return envconfig.Process("UDPROUTER", c)
}

// Validate checks that the configuration is valid.
func (c *Config) Validate() error {
	if c.UDP.ListenPort <= 0 || c.UDP.ListenPort > 65535 {
		return fmt.Errorf("invalid UDP listen port: %d", c.UDP.ListenPort)
	}
	if c.HTTP.ListenPort <= 0 || c.HTTP.ListenPort > 65535 {
		return fmt.Errorf("invalid HTTP listen port: %d", c.HTTP.ListenPort)
	}
	if c.HTTP.MetricsPort <= 0 || c.HTTP.MetricsPort > 65535 {
		return fmt.Errorf("invalid HTTP metrics port: %d", c.HTTP.MetricsPort)
	}
	if c.HTTP.MetricsPort == c.HTTP.ListenPort {
		return fmt.Errorf("HTTP metrics port cannot be the same as API port: %d", c.HTTP.MetricsPort)
	}
	if c.UDP.NumListenerThreads <= 0 {
		return fmt.Errorf("numListenerThreads must be > 0")
	}
	if c.Tuning.BufferPoolSize <= 0 {
		return fmt.Errorf("bufferPoolSize must be > 0")
	}
	if c.Binding.Backend != "memory" && c.Binding.Backend != "redis" && c.Binding.Backend != "kubernetes" {
		return fmt.Errorf("invalid binding backend: %s", c.Binding.Backend)
	}
	return nil
}
