// SPDX-FileCopyrightText: Copyright (c) 2025 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package http provides the internal HTTP API server for the UDP router.
// It handles binding allocation/deallocation requests with JWT authentication.
package http

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/pprof"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/goccy/go-json"
	"github.com/golang-jwt/jwt/v5"
	"github.com/lestrrat-go/jwx/v2/jwk"

	"github.com/nvidia/dante/src/udprouter/pkg/binding"
	"github.com/nvidia/dante/src/udprouter/pkg/config"
	"github.com/nvidia/dante/src/udprouter/pkg/log"
	"github.com/nvidia/dante/src/udprouter/pkg/stats"
)

// Errors
var (
	ErrUnauthorized  = errors.New("unauthorized")
	ErrForbidden     = errors.New("forbidden")
	ErrBadRequest    = errors.New("bad request")
	ErrInternalError = errors.New("internal server error")
)

// Server is the HTTP API server for managing bindings.
type Server struct {
	apiServer     *http.Server // API server for binding management
	metricsServer *http.Server // Metrics server for Prometheus and pprof
	store         binding.Store
	authConfig    config.AuthConfig
	logger        *slog.Logger
	privateDns    string

	// JWKS cache for validating JWTs with public keys
	jwksCache     jwk.Set
	jwksCacheMu   sync.RWMutex
	jwksLastFetch time.Time
}

// ServerConfig configures the HTTP server.
type ServerConfig struct {
	ListenAddr  string            `helptext:"Address to listen on for API"`
	ListenPort  int               `helptext:"Port to listen on for API (binding allocate/deallocate)"`
	MetricsPort int               `helptext:"Port to listen on for metrics (Prometheus) and pprof"`
	AuthConfig  config.AuthConfig `helptext:"Authentication configuration"`
	PrivateDns  string            `helptext:"Private DNS name returned in allocate responses"`
}

// NewServer creates a new HTTP API server with separate ports for API and metrics.
func NewServer(cfg ServerConfig, store binding.Store) *Server {
	logger := log.Logger()

	logger.Debug("creating HTTP servers",
		"listenAddr", cfg.ListenAddr,
		"apiPort", cfg.ListenPort,
		"metricsPort", cfg.MetricsPort,
		"authDisabled", cfg.AuthConfig.DisableAuth,
		"hasJWTSecret", cfg.AuthConfig.JWTSecret != "")

	s := &Server{
		store:      store,
		authConfig: cfg.AuthConfig,
		logger:     logger,
		privateDns: cfg.PrivateDns,
	}

	// API mux - binding management endpoints
	apiMux := http.NewServeMux()
	apiMux.HandleFunc("GET /v1/health", s.handleHealth)
	apiMux.HandleFunc("GET /v1/ready", s.handleReady)
	apiMux.Handle("PUT /v1/binding", s.withLogging(http.HandlerFunc(s.withAuth(s.handleAllocate))))
	apiMux.Handle("DELETE /v1/binding", s.withLogging(http.HandlerFunc(s.withAuth(s.handleDeallocate))))
	apiMux.Handle("GET /v1/binding/{sessionId}", s.withLogging(http.HandlerFunc(s.withAuth(s.handleGetBinding))))

	// Metrics mux - Prometheus metrics and pprof endpoints
	metricsMux := http.NewServeMux()
	metricsMux.HandleFunc("GET /metrics", s.handleMetrics)
	metricsMux.HandleFunc("GET /debug/stats", s.handleDebugStats)
	metricsMux.HandleFunc("GET /debug/pprof/", pprof.Index)
	metricsMux.HandleFunc("GET /debug/pprof/cmdline", pprof.Cmdline)
	metricsMux.HandleFunc("GET /debug/pprof/profile", pprof.Profile)
	metricsMux.HandleFunc("GET /debug/pprof/symbol", pprof.Symbol)
	metricsMux.HandleFunc("POST /debug/pprof/symbol", pprof.Symbol)
	metricsMux.HandleFunc("GET /debug/pprof/trace", pprof.Trace)
	metricsMux.HandleFunc("GET /debug/pprof/heap", pprof.Handler("heap").ServeHTTP)
	metricsMux.HandleFunc("GET /debug/pprof/goroutine", pprof.Handler("goroutine").ServeHTTP)
	metricsMux.HandleFunc("GET /debug/pprof/allocs", pprof.Handler("allocs").ServeHTTP)
	metricsMux.HandleFunc("GET /debug/pprof/block", pprof.Handler("block").ServeHTTP)
	metricsMux.HandleFunc("GET /debug/pprof/mutex", pprof.Handler("mutex").ServeHTTP)
	metricsMux.HandleFunc("GET /debug/pprof/threadcreate", pprof.Handler("threadcreate").ServeHTTP)
	// Also add health check to metrics port for convenience
	metricsMux.HandleFunc("GET /health", s.handleHealth)

	s.apiServer = &http.Server{
		Addr:              net.JoinHostPort(cfg.ListenAddr, strconv.Itoa(cfg.ListenPort)),
		Handler:           apiMux,
		ReadTimeout:       10 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	s.metricsServer = &http.Server{
		Addr:              net.JoinHostPort(cfg.ListenAddr, strconv.Itoa(cfg.MetricsPort)),
		Handler:           metricsMux,
		ReadTimeout:       10 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      60 * time.Second, // Longer for pprof profile
		IdleTimeout:       60 * time.Second,
	}

	logger.Debug("HTTP servers created",
		"apiAddr", s.apiServer.Addr,
		"metricsAddr", s.metricsServer.Addr)

	return s
}

// withLogging wraps a handler with request logging.
func (s *Server) withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		s.logger.Debug("HTTP request started",
			"method", r.Method,
			"path", r.URL.Path,
			"remoteAddr", r.RemoteAddr,
			"userAgent", r.UserAgent(),
			"contentLength", r.ContentLength)

		// Wrap response writer to capture status code
		wrapped := &responseWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(wrapped, r)

		s.logger.Debug("HTTP request completed",
			"method", r.Method,
			"path", r.URL.Path,
			"status", wrapped.status,
			"duration", time.Since(start),
			"bytesWritten", wrapped.bytesWritten)
	})
}

// responseWriter wraps http.ResponseWriter to capture the status code.
type responseWriter struct {
	http.ResponseWriter
	status       int
	bytesWritten int
}

func (rw *responseWriter) WriteHeader(code int) {
	rw.status = code
	rw.ResponseWriter.WriteHeader(code)
}

func (rw *responseWriter) Write(b []byte) (int, error) {
	n, err := rw.ResponseWriter.Write(b)
	rw.bytesWritten += n
	return n, err
}

// Start starts both HTTP servers (API and metrics).
func (s *Server) Start() error {
	errCh := make(chan error, 2)

	// Start API server
	go func() {
		s.logger.Debug("starting API HTTP server", "addr", s.apiServer.Addr)
		listener, err := net.Listen("tcp", s.apiServer.Addr)
		if err != nil {
			s.logger.Error("failed to create API listener",
				"addr", s.apiServer.Addr,
				"error", err)
			errCh <- fmt.Errorf("failed to listen on %s: %w", s.apiServer.Addr, err)
			return
		}
		s.logger.Info("HTTP API server starting", "addr", s.apiServer.Addr)
		errCh <- s.apiServer.Serve(listener)
	}()

	// Start metrics server
	go func() {
		s.logger.Debug("starting metrics HTTP server", "addr", s.metricsServer.Addr)
		listener, err := net.Listen("tcp", s.metricsServer.Addr)
		if err != nil {
			s.logger.Error("failed to create metrics listener",
				"addr", s.metricsServer.Addr,
				"error", err)
			errCh <- fmt.Errorf("failed to listen on %s: %w", s.metricsServer.Addr, err)
			return
		}
		s.logger.Info("HTTP metrics server starting", "addr", s.metricsServer.Addr)
		errCh <- s.metricsServer.Serve(listener)
	}()

	// Wait for either server to exit with error
	return <-errCh
}

// Shutdown gracefully shuts down both servers.
func (s *Server) Shutdown(ctx context.Context) error {
	s.logger.Debug("shutting down HTTP servers")

	var apiErr, metricsErr error

	// Shutdown both servers concurrently
	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		apiErr = s.apiServer.Shutdown(ctx)
		if apiErr != nil {
			s.logger.Debug("API server shutdown error", "error", apiErr)
		}
	}()

	go func() {
		defer wg.Done()
		metricsErr = s.metricsServer.Shutdown(ctx)
		if metricsErr != nil {
			s.logger.Debug("metrics server shutdown error", "error", metricsErr)
		}
	}()

	wg.Wait()

	if apiErr != nil {
		return apiErr
	}
	if metricsErr != nil {
		return metricsErr
	}

	s.logger.Debug("HTTP servers shutdown complete")
	return nil
}

// withAuth wraps a handler with JWT authentication.
func (s *Server) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Skip auth if disabled (for testing)
		if s.authConfig.DisableAuth {
			s.logger.Debug("auth disabled, skipping authentication",
				"path", r.URL.Path,
				"remoteAddr", r.RemoteAddr)
			next(w, r)
			return
		}

		// Extract Bearer token
		authHeader := r.Header.Get("Authorization")
		if authHeader == "" {
			s.logger.Debug("missing Authorization header",
				"path", r.URL.Path,
				"remoteAddr", r.RemoteAddr)
			s.writeError(w, http.StatusUnauthorized, "missing Authorization header")
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			s.logger.Debug("invalid Authorization header format",
				"path", r.URL.Path,
				"remoteAddr", r.RemoteAddr,
				"headerPrefix", parts[0])
			s.writeError(w, http.StatusUnauthorized, "invalid Authorization header format")
			return
		}

		tokenString := parts[1]

		s.logger.Debug("validating JWT token",
			"path", r.URL.Path,
			"remoteAddr", r.RemoteAddr,
			"tokenLen", len(tokenString))

		// Validate JWT
		if err := s.validateToken(tokenString); err != nil {
			s.logger.Debug("JWT validation failed",
				"path", r.URL.Path,
				"remoteAddr", r.RemoteAddr,
				"error", err)
			s.writeError(w, http.StatusUnauthorized, "invalid token")
			return
		}

		s.logger.Debug("JWT validation successful",
			"path", r.URL.Path,
			"remoteAddr", r.RemoteAddr)

		next(w, r)
	}
}

// validateToken validates a JWT token against the configured settings.
// Supports both JWKS URL (for RSA/EC public keys) and static secret (for HMAC).
func (s *Server) validateToken(tokenString string) error {
	// Skip validation if auth is disabled
	if s.authConfig.DisableAuth {
		s.logger.Debug("auth disabled, skipping token validation")
		return nil
	}

	// Auth is enabled but no credentials configured - this is a misconfiguration
	if s.authConfig.JWTSecret == "" && s.authConfig.JWKSUrl == "" {
		s.logger.Error("auth is enabled but neither JWTSecret nor JWKSUrl is configured - this is a misconfiguration")
		return errors.New("server misconfiguration: authentication enabled but no JWT credentials configured")
	}

	s.logger.Debug("parsing JWT token")

	var token *jwt.Token
	var err error

	if s.authConfig.JWKSUrl != "" {
		// Use JWKS for validation (RSA/EC public keys)
		token, err = jwt.Parse(tokenString, s.jwksKeyFunc)
	} else {
		// Use static secret for validation (HMAC)
		token, err = jwt.Parse(tokenString, func(token *jwt.Token) (any, error) {
			// Validate signing method
			if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
				return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
			}
			return []byte(s.authConfig.JWTSecret), nil
		})
	}

	if err != nil {
		s.logger.Debug("failed to parse JWT token", "error", err)
		return fmt.Errorf("failed to parse token: %w", err)
	}

	if !token.Valid {
		s.logger.Debug("JWT token is not valid")
		return errors.New("token is not valid")
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		s.logger.Debug("invalid JWT claims format")
		return errors.New("invalid claims format")
	}

	s.logger.Debug("JWT token parsed successfully",
		"hasIssuer", claims["iss"] != nil,
		"hasAudience", claims["aud"] != nil,
		"hasExpiry", claims["exp"] != nil)

	// Validate issuer if configured
	if s.authConfig.JWTIssuer != "" {
		iss, _ := claims.GetIssuer()
		s.logger.Debug("validating JWT issuer",
			"expected", s.authConfig.JWTIssuer,
			"actual", iss)

		if iss != s.authConfig.JWTIssuer {
			// Check allowed issuers
			allowed := false
			for _, allowedIss := range s.authConfig.AllowedIssuers {
				if iss == allowedIss {
					allowed = true
					break
				}
			}
			if !allowed {
				s.logger.Debug("JWT issuer not allowed",
					"issuer", iss,
					"allowedIssuers", s.authConfig.AllowedIssuers)
				return fmt.Errorf("invalid issuer: %s", iss)
			}
		}
	}

	// Validate audience if configured
	if len(s.authConfig.JWTAudience) > 0 {
		aud, _ := claims.GetAudience()
		s.logger.Debug("validating JWT audience",
			"expected", s.authConfig.JWTAudience,
			"actual", aud)

		found := false
		for _, a := range aud {
			for _, expected := range s.authConfig.JWTAudience {
				if a == expected {
					found = true
					break
				}
			}
			if found {
				break
			}
		}
		if !found {
			s.logger.Debug("JWT audience not found",
				"audience", aud,
				"expectedAudiences", s.authConfig.JWTAudience)
			return errors.New("invalid audience")
		}
	}

	return nil
}

// jwksKeyFunc returns the public key for validating JWTs using JWKS.
func (s *Server) jwksKeyFunc(token *jwt.Token) (any, error) {
	// Validate signing method (RSA or EC for JWKS)
	switch token.Method.(type) {
	case *jwt.SigningMethodRSA, *jwt.SigningMethodECDSA:
		// OK
	default:
		return nil, fmt.Errorf("unexpected signing method for JWKS: %v", token.Header["alg"])
	}

	// Get the key ID from the token header
	kid, ok := token.Header["kid"].(string)
	if !ok {
		return nil, errors.New("token missing kid header")
	}

	// Fetch or use cached JWKS
	keySet, err := s.getJWKS()
	if err != nil {
		return nil, fmt.Errorf("failed to get JWKS: %w", err)
	}

	// Look up the key by ID
	key, found := keySet.LookupKeyID(kid)
	if !found {
		// Refresh the cache and try again
		s.logger.Debug("key not found in cache, refreshing JWKS", "kid", kid)
		keySet, err = s.refreshJWKS()
		if err != nil {
			return nil, fmt.Errorf("failed to refresh JWKS: %w", err)
		}
		key, found = keySet.LookupKeyID(kid)
		if !found {
			return nil, fmt.Errorf("key %s not found in JWKS", kid)
		}
	}

	// Convert to raw key for jwt-go
	var rawKey any
	if err := key.Raw(&rawKey); err != nil {
		return nil, fmt.Errorf("failed to extract raw key: %w", err)
	}

	return rawKey, nil
}

// getJWKS returns the cached JWKS or fetches it if not cached/expired.
func (s *Server) getJWKS() (jwk.Set, error) {
	s.jwksCacheMu.RLock()
	if s.jwksCache != nil && time.Since(s.jwksLastFetch) < 5*time.Minute {
		defer s.jwksCacheMu.RUnlock()
		return s.jwksCache, nil
	}
	s.jwksCacheMu.RUnlock()

	return s.refreshJWKS()
}

// refreshJWKS fetches the JWKS from the configured URL.
func (s *Server) refreshJWKS() (jwk.Set, error) {
	s.jwksCacheMu.Lock()
	defer s.jwksCacheMu.Unlock()

	// Double-check after acquiring write lock
	if s.jwksCache != nil && time.Since(s.jwksLastFetch) < 5*time.Minute {
		return s.jwksCache, nil
	}

	s.logger.Debug("fetching JWKS", "url", s.authConfig.JWKSUrl)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	keySet, err := jwk.Fetch(ctx, s.authConfig.JWKSUrl)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch JWKS from %s: %w", s.authConfig.JWKSUrl, err)
	}

	s.jwksCache = keySet
	s.jwksLastFetch = time.Now()

	s.logger.Debug("JWKS fetched and cached", "keyCount", keySet.Len())

	return keySet, nil
}

// handleHealth handles health check requests.
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	// No logging for health checks to reduce noise
	s.writeJSON(w, http.StatusOK, map[string]string{"status": "healthy"})
}

// handleReady handles readiness check requests.
func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	// Simple readiness check - if HTTP is responding, we're ready
	// UDP readiness is validated by the NLB health check
	s.writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

// handleAllocate handles PUT /v1/binding requests.
func (s *Server) handleAllocate(w http.ResponseWriter, r *http.Request) {
	s.logger.Debug("allocate binding request received", "remoteAddr", r.RemoteAddr)

	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20)) // 1MB limit
	if err != nil {
		s.logger.Debug("failed to read request body", "error", err)
		s.writeError(w, http.StatusBadRequest, "failed to read request body")
		return
	}
	defer r.Body.Close()

	s.logger.Debug("request body read", "bodyLen", len(body))
	s.logger.Debug("binding request body", "json", string(body))

	var req binding.AllocateRequest
	if err := json.Unmarshal(body, &req); err != nil {
		s.logger.Debug("failed to parse JSON", "error", err, "body", string(body))
		s.writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}

	s.logger.Debug("parsed allocate request",
		"sessionId", req.SessionID,
		"destinationAddr", req.DestinationAddr,
		"maxDuration", req.MaxDuration)

	// Validate request
	if req.SessionID == "" {
		s.logger.Debug("sessionId is empty")
		s.writeError(w, http.StatusBadRequest, "sessionId is required")
		return
	}
	if req.DestinationAddr == "" {
		s.logger.Debug("destinationAddr is empty")
		s.writeError(w, http.StatusBadRequest, "sessionDestinationAddress is required")
		return
	}

	// Allocate binding
	s.logger.Debug("calling store.Allocate",
		"sessionId", req.SessionID,
		"destinationAddr", req.DestinationAddr)

	resp, err := s.store.Allocate(r.Context(), &req)
	if err != nil {
		if errors.Is(err, binding.ErrSessionExists) {
			s.logger.Debug("session already exists", "sessionId", req.SessionID)
			s.writeError(w, http.StatusConflict, "session already exists")
			return
		}
		if errors.Is(err, binding.ErrInvalidDest) {
			s.logger.Debug("invalid destination address",
				"sessionId", req.SessionID,
				"destinationAddr", req.DestinationAddr,
				"error", err)
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if errors.Is(err, binding.ErrCredentialGenFailed) {
			s.logger.Error("credential generation failed - check system entropy",
				"sessionId", req.SessionID,
				"error", err)
			s.writeError(w, http.StatusInternalServerError, "internal error: plesae contact an administrator")
			return
		}
		s.logger.Error("failed to allocate binding",
			"sessionId", req.SessionID,
			"error", err)
		s.writeError(w, http.StatusInternalServerError, "failed to allocate binding")
		return
	}

	// Update stats
	stats.Global.ActiveBindings.Inc()

	// Set static config values in response
	resp.PrivateDNS = s.privateDns

	s.logger.Info("allocated binding",
		"sessionId", req.SessionID,
		"destination", req.DestinationAddr,
		"username", resp.Username)

	s.logger.Info("sending allocate response",
		"sessionId", req.SessionID,
		"sessionPublicAddress", resp.SessionPublicAddr,
		"username", resp.Username,
		"stunPort", resp.StunPort,
		"stunServerAddr", resp.StunServerAddr,
		"privateSharedPort", resp.PrivateSharedPort,
		"privateDns", resp.PrivateDNS)

	s.writeJSON(w, http.StatusOK, resp)
}

// handleDeallocate handles DELETE /v1/binding requests.
func (s *Server) handleDeallocate(w http.ResponseWriter, r *http.Request) {
	s.logger.Debug("deallocate binding request received", "remoteAddr", r.RemoteAddr)

	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		s.logger.Debug("failed to read request body", "error", err)
		s.writeError(w, http.StatusBadRequest, "failed to read request body")
		return
	}
	defer r.Body.Close()

	s.logger.Debug("request body read", "bodyLen", len(body))

	var req binding.DeallocateRequest
	if err := json.Unmarshal(body, &req); err != nil {
		s.logger.Debug("failed to parse JSON", "error", err, "body", string(body))
		s.writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}

	s.logger.Debug("parsed deallocate request", "sessionId", req.SessionID)

	if req.SessionID == "" {
		s.logger.Debug("sessionId is empty")
		s.writeError(w, http.StatusBadRequest, "sessionId is required")
		return
	}

	s.logger.Debug("calling store.Deallocate", "sessionId", req.SessionID)

	if err := s.store.Deallocate(r.Context(), req.SessionID); err != nil {
		if errors.Is(err, binding.ErrSessionNotFound) {
			s.logger.Debug("session not found for deallocate", "sessionId", req.SessionID)
			s.writeError(w, http.StatusNotFound, "session not found")
			return
		}
		s.logger.Error("failed to deallocate binding",
			"sessionId", req.SessionID,
			"error", err)
		s.writeError(w, http.StatusInternalServerError, "failed to deallocate binding")
		return
	}

	// Update stats
	stats.Global.ActiveBindings.Dec()
	stats.Global.ActiveClients.Dec()

	s.logger.Info("deallocated binding", "sessionId", req.SessionID)
	s.writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleGetBinding handles GET /v1/binding/{sessionId} requests.
func (s *Server) handleGetBinding(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("sessionId")

	s.logger.Debug("get binding request received",
		"sessionId", sessionID,
		"remoteAddr", r.RemoteAddr)

	if sessionID == "" {
		s.logger.Debug("sessionId is empty")
		s.writeError(w, http.StatusBadRequest, "sessionId is required")
		return
	}

	s.logger.Debug("calling store.Get", "sessionId", sessionID)

	b, err := s.store.Get(r.Context(), sessionID)
	if err != nil {
		if errors.Is(err, binding.ErrSessionNotFound) {
			s.logger.Debug("session not found", "sessionId", sessionID)
			s.writeError(w, http.StatusNotFound, "session not found")
			return
		}
		s.logger.Error("failed to get binding",
			"sessionId", sessionID,
			"error", err)
		s.writeError(w, http.StatusInternalServerError, "failed to get binding")
		return
	}

	s.logger.Debug("binding found",
		"sessionId", sessionID,
		"state", b.State,
		"hasClientAddr", b.ClientAddr != nil,
		"hasServerAddr", b.ServerAddr != nil)

	s.writeJSON(w, http.StatusOK, b)
}

// handleMetrics handles GET /metrics requests.
func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	s.logger.Debug("metrics requested", "remoteAddr", r.RemoteAddr)

	snap := stats.Global.Snapshot()
	s.logger.Debug("current stats",
		"packetsReceived", snap.PacketsReceived,
		"packetsForwarded", snap.PacketsForwarded,
		"packetsDropped", snap.PacketsDropped,
		"stunRequests", snap.STUNRequests,
		"stunValidated", snap.STUNValidated,
		"stunRejected", snap.STUNRejected,
		"activeClients", snap.ActiveClients,
		"activeBindings", snap.ActiveBindings)

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(stats.Global.PrometheusFormat()))
}

// DebugStatsResponse holds both router and runtime stats.
type DebugStatsResponse struct {
	Router           stats.Snapshot                   `json:"router"`
	Runtime          stats.RuntimeStats               `json:"runtime"`
	ReceivedLengths  stats.PacketLenHistogramSnapshot `json:"receivedLengths"`
	ForwardedLengths stats.PacketLenHistogramSnapshot `json:"forwardedLengths"`
}

// handleDebugStats handles GET /debug/stats requests.
func (s *Server) handleDebugStats(w http.ResponseWriter, r *http.Request) {
	s.logger.Debug("debug stats requested", "remoteAddr", r.RemoteAddr)

	resp := DebugStatsResponse{
		Router:           stats.Global.Snapshot(),
		Runtime:          stats.GetRuntimeStats(),
		ReceivedLengths:  stats.Global.ReceivedLengths.Snapshot(),
		ForwardedLengths: stats.Global.ForwardedLengths.Snapshot(),
	}

	s.writeJSON(w, http.StatusOK, resp)
}

// writeJSON writes a JSON response.
func (s *Server) writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)

	data, err := json.Marshal(v)
	if err != nil {
		s.logger.Error("failed to marshal JSON response", "error", err)
		return
	}

	_, _ = w.Write(data)
}

// writeError writes a JSON error response.
func (s *Server) writeError(w http.ResponseWriter, status int, message string) {
	s.logger.Debug("sending error response",
		"status", status,
		"message", message)
	s.writeJSON(w, status, map[string]string{"error": message})
}
