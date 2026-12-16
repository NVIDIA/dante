// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package ssh provides SSH client functionality for connecting to remote hosts.
// It supports both key-based and password-based authentication.
package ssh

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	types "github.com/nvidia/dante/src/dante/pkg/ssh/types"
)

// Client is the SSH connection contract used by DANTE. Implementations may
// replace their underlying transport while preserving this logical client.
type Client interface {
	NewSession() (*ssh.Session, error)
	Dial(network, address string) (net.Conn, error)
	SendRequest(name string, wantReply bool, payload []byte) (bool, []byte, error)
	RemoteAddr() net.Addr
	Wait() error
	Close() error
}

const (
	defaultSSHConnectTimeout      = 30 * time.Second
	defaultSSHHandshakeTimeout    = 30 * time.Second
	defaultSSHTCPKeepAlive        = 30 * time.Second
	defaultSSHKeepAliveInterval   = 30 * time.Second
	defaultSSHCommandTimeout      = 60 * time.Second
	sshKeepAliveGlobalRequestName = "keepalive@openssh.com"
)

func RequireClient(client Client) error {
	if client == nil && dante_exec.DefaultExecMode != "dry-run" {
		return fmt.Errorf("nil SSH client")
	}
	return nil
}

func CloseClient(client Client) {
	if client != nil {
		_ = client.Close()
	}
}

// Connect builds a reusable SSH client from config so callers can execute more
// than one remote operation over a single authenticated connection.
func Connect(conf types.Config) (Client, error) {
	client, err := connectOnce(conf)
	if err != nil {
		return nil, err
	}
	dialAddress, err := resolveDialAddress(conf)
	if err != nil {
		_ = client.Close()
		return nil, err
	}
	return newReconnectingClient(client, func() (Client, error) {
		return connectOnce(conf)
	}, reconnectingClientConfig{description: dialAddress}), nil
}

func connectOnce(conf types.Config) (Client, error) {
	var hkc ssh.HostKeyCallback
	var hostKeyAlgorithms []string
	if conf.Fingerprint == "" {
		hkc = ssh.InsecureIgnoreHostKey()
	} else {
		log.Notice("Trying to register ssh server fingerprint from fingerprint file")
		fp, err := os.ReadFile(conf.Fingerprint)
		if err != nil {
			return nil, fmt.Errorf("failed to read fingerprint file: %w", err)
		}
		_, _, p, _, _, err := ssh.ParseKnownHosts(fp) // (marker string, hosts []string, pubKey PublicKey, comment string, rest []byte, err error)
		if err != nil {
			return nil, fmt.Errorf("failed to parse fingerprint file: %w", err)
		}
		hkc = ssh.FixedHostKey(p)
		// A host can advertise several keys. Negotiate the pinned Ed25519
		// key so a different advertised key cannot fail strict verification.
		if p.Type() == ssh.KeyAlgoED25519 {
			hostKeyAlgorithms = []string{ssh.KeyAlgoED25519}
		}
	}

	authMethods := make([]ssh.AuthMethod, 0)
	if conf.SSHKeyPath != "" {
		log.Notice("Trying to register ssh private key auth method")
		sshKeyPath, err := expandPath(conf.SSHKeyPath)
		if err != nil {
			return nil, fmt.Errorf("failed to expand private key file path: %w", err)
		}
		key, err := os.ReadFile(sshKeyPath)
		if err != nil {
			return nil, fmt.Errorf("failed to read private key file: %w", err)
		}
		signer, err := ssh.ParsePrivateKey(key)
		if err != nil {
			return nil, fmt.Errorf("failed to parse private key file: %w", err)
		}
		authMethods = append(authMethods, ssh.PublicKeys(signer))
	}
	if conf.Password != "" {
		log.Notice("Trying to register ssh password auth method")
		authMethods = append(authMethods, ssh.Password(conf.Password))
	}

	config := &ssh.ClientConfig{
		User:              conf.User,
		Auth:              authMethods,
		HostKeyCallback:   hkc,
		HostKeyAlgorithms: hostKeyAlgorithms,
		Timeout:           defaultSSHConnectTimeout,
	}
	dialAddress, err := resolveDialAddress(conf)
	if err != nil {
		return nil, err
	}
	dialer := net.Dialer{
		Timeout:   defaultSSHConnectTimeout,
		KeepAlive: defaultSSHTCPKeepAlive,
	}
	conn, err := dialer.Dial("tcp", dialAddress)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to remote instance: %w", err)
	}
	// Bound the SSH banner exchange + handshake. config.Timeout only covers the
	// TCP dial above; ssh.NewClientConn itself has no deadline and will block
	// indefinitely if the underlying transport (e.g. a half-open SSM port
	// forward) accepts the TCP connection but never delivers the server banner.
	// Without this, a stale tunnel can wedge a reconnect for hours instead of
	// failing fast so callers can retry.
	if err := conn.SetDeadline(time.Now().Add(defaultSSHHandshakeTimeout)); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("failed to set ssh handshake deadline: %w", err)
	}
	sshConn, chans, reqs, err := ssh.NewClientConn(conn, dialAddress, config)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("failed to connect to remote instance: %w", err)
	}
	// Clear the handshake deadline so it does not abort long-running command
	// I/O over the established connection.
	if err := conn.SetDeadline(time.Time{}); err != nil {
		_ = sshConn.Close()
		return nil, fmt.Errorf("failed to clear ssh handshake deadline: %w", err)
	}
	client := ssh.NewClient(sshConn, chans, reqs)
	startSSHKeepAlive(client, dialAddress)
	return client, nil
}

func startSSHKeepAlive(client Client, dialAddress string) {
	if client == nil {
		return
	}
	go func() {
		ticker := time.NewTicker(defaultSSHKeepAliveInterval)
		defer ticker.Stop()
		for range ticker.C {
			// This OpenSSH-compatible global request keeps long-running task
			// connections active over NAT, VPN, and SSM port-forward transports.
			// The request is fire-and-forget because TCP keepalive handles dead
			// peer detection and not every server sends a reply for this request.
			_, _, err := client.SendRequest(sshKeepAliveGlobalRequestName, false, nil)
			if err != nil {
				log.Debug("SSH keepalive failed; connection is likely closed", "address", dialAddress, "error", err)
				return
			}
		}
	}()
}

func resolveDialAddress(conf types.Config) (string, error) {
	host := strings.TrimSpace(conf.IPAddress)
	if host == "" {
		return "", fmt.Errorf("ssh ip_address is required")
	}
	port := conf.Port
	if port <= 0 {
		port = 22
	}

	if parsedHost, parsedPort, ok := splitHostPort(host); ok {
		host = parsedHost
		port = parsedPort
	} else if isEmptyHostPortLiteral(host) {
		return "", fmt.Errorf("ssh ip_address host is required when using host:port form")
	}
	if port <= 0 || port > 65535 {
		return "", fmt.Errorf("ssh port must be between 1 and 65535")
	}
	return net.JoinHostPort(host, strconv.Itoa(port)), nil
}

func splitHostPort(endpoint string) (string, int, bool) {
	host, portText, err := net.SplitHostPort(strings.TrimSpace(endpoint))
	if err != nil {
		return "", 0, false
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port <= 0 || port > 65535 {
		return "", 0, false
	}
	if strings.TrimSpace(host) == "" {
		return "", 0, false
	}
	return host, port, true
}

func isEmptyHostPortLiteral(endpoint string) bool {
	if !strings.HasPrefix(endpoint, ":") {
		return false
	}
	_, err := strconv.Atoi(strings.TrimPrefix(endpoint, ":"))
	return err == nil
}

// expandPath resolves home-relative key paths before they are opened by the
// SSH client setup.
func expandPath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", nil
	}
	path = os.ExpandEnv(path)
	if path == "~" || strings.HasPrefix(path, "~/") {
		homeDir, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("failed to resolve home directory: %w", err)
		}
		if path == "~" {
			return homeDir, nil
		}
		return filepath.Join(homeDir, strings.TrimPrefix(path, "~/")), nil
	}
	return path, nil
}

// CombinedOutput runs a single remote command and returns one buffer that
// preserves both stdout and stderr for logging and error reporting.
func CombinedOutput(client Client, command string) ([]byte, error) {
	if dante_exec.DefaultExecMode == "dry-run" {
		if err := dante_exec.RecordActionEvent("ssh command", map[string]interface{}{
			"command_bytes":  len(command),
			"command_sha256": scriptSHA256(command),
		}); err != nil {
			return nil, err
		}
		log.Info("dry-run: would run SSH command", "command_sha256", scriptSHA256(command), "command_bytes", len(command))
		return nil, nil
	}
	session, err := client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("failed to create SSH session: %w", err)
	}
	defer session.Close()

	output, err := session.CombinedOutput(command)
	if err != nil {
		return output, fmt.Errorf("ssh command failed: %w", err)
	}
	return output, nil
}

// syncBuffer is a goroutine-safe sink for a session's combined stdout/stderr.
// The SSH library writes the two streams from independent goroutines, so the
// buffer must serialize writes to avoid a data race.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *syncBuffer) Bytes() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]byte(nil), s.buf.Bytes()...)
}

// CombinedOutputTimeout runs a single remote command but abandons it after the
// given timeout. The go-ssh session has no native I/O deadline, so a half-open
// transport (for example an AWS SSM port-forward that the remote side has
// silently dropped) would otherwise block session.Wait forever and wedge any
// long-running poll loop. On timeout the current transport is invalidated so
// the blocked session unwinds and the logical client can replace it.
func CombinedOutputTimeout(client Client, command string, timeout time.Duration) ([]byte, error) {
	if dante_exec.DefaultExecMode == "dry-run" {
		return CombinedOutput(client, command)
	}
	if timeout <= 0 {
		timeout = defaultSSHCommandTimeout
	}

	type result struct {
		out []byte
		err error
	}
	// Buffered so the worker can always send and exit even after we time out.
	resCh := make(chan result, 1)
	go func() {
		session, err := client.NewSession()
		if err != nil {
			resCh <- result{nil, fmt.Errorf("failed to create SSH session: %w", err)}
			return
		}
		defer session.Close()
		var buf syncBuffer
		session.Stdout = &buf
		session.Stderr = &buf
		if runErr := session.Run(command); runErr != nil {
			resCh <- result{buf.Bytes(), fmt.Errorf("ssh command failed: %w", runErr)}
			return
		}
		resCh <- result{buf.Bytes(), nil}
	}()

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case r := <-resCh:
		return r.out, r.err
	case <-timer.C:
		// Invalidating the current transport aborts a session blocked in
		// NewSession or Wait so the worker goroutine unwinds instead of leaking.
		// The logical client reconnects before it accepts another operation.
		invalidateTransport(client)
		return nil, fmt.Errorf("ssh command timed out after %s", timeout)
	}
}

// RunScript streams a full shell script over an existing SSH session so
// callers can execute multi-step remote workflows without creating temp files.
func RunScript(client Client, script string) ([]byte, error) {
	return runScript(client, script, false)
}

// RunScriptStreaming runs a remote shell script and records stdout/stderr lines
// into Dante's live task report while preserving the combined output buffer.
// It must remain behaviorally equivalent to RunScript from the remote command's
// point of view: same stdin script, same shell, same returned combined output.
func RunScriptStreaming(client Client, script string) ([]byte, error) {
	return runScriptWithEnv(client, script, true, nil)
}

func runScript(client Client, script string, streamToTaskLog bool) ([]byte, error) {
	return runScriptWithEnv(client, script, streamToTaskLog, nil)
}

// RunScriptStreamingWithEnv streams secret or runtime-only values to the
// remote shell on stdin before the script body, avoiding plaintext assignment
// lines in generated scripts and process arguments.
func RunScriptStreamingWithEnv(client Client, script string, env map[string]string) ([]byte, error) {
	return runScriptWithEnv(client, script, true, env)
}

// RunScriptCaptureWithEnv runs a remote script with runtime-only environment
// values and returns its output without mirroring it to the terminal or task
// report. Use this only for credential-bearing output that the caller will
// validate and store securely.
func RunScriptCaptureWithEnv(client Client, script string, env map[string]string) ([]byte, error) {
	return runScriptWithEnvOptions(client, script, false, true, env)
}

// RunCommandStreamingInput executes one remote command while streaming an
// opaque byte payload over stdin. This is intended for clients that need to
// stage archives or executables without embedding their contents in a shell
// command, process environment, or action log.
func RunCommandStreamingInput(client Client, command string, input []byte) ([]byte, error) {
	if strings.TrimSpace(command) == "" {
		return nil, fmt.Errorf("remote command is required")
	}
	inputSum := sha256.Sum256(input)
	if dante_exec.DefaultExecMode == "dry-run" {
		if err := dante_exec.RecordActionEvent("ssh stream input", map[string]interface{}{
			"command_sha256": scriptSHA256(command),
			"command_bytes":  len(command),
			"input_sha256":   hex.EncodeToString(inputSum[:]),
			"input_bytes":    len(input),
		}); err != nil {
			return nil, err
		}
		log.Info("dry-run: would stream input to SSH command",
			"command_sha256", scriptSHA256(command), "command_bytes", len(command),
			"input_sha256", hex.EncodeToString(inputSum[:]), "input_bytes", len(input))
		return nil, nil
	}
	if err := RequireClient(client); err != nil {
		return nil, err
	}
	session, err := client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("failed to create SSH session: %w", err)
	}
	defer session.Close()

	var output bytes.Buffer
	var mu sync.Mutex
	stdout := newRemoteOutputRecorder(&mu, &output, os.Stdout, "Remote stdout")
	stderr := newRemoteOutputRecorder(&mu, &output, os.Stderr, "Remote stderr")
	defer stdout.Flush()
	defer stderr.Flush()
	session.Stdout = stdout
	session.Stderr = stderr
	session.Stdin = bytes.NewReader(input)
	if err := session.Run(command); err != nil {
		wrappedErr := fmt.Errorf("ssh input command failed: %w", err)
		log.ErrorReason(wrappedErr, output.Bytes())
		return output.Bytes(), wrappedErr
	}
	return output.Bytes(), nil
}

// RunCommandStreamingReader sends a large payload without buffering it in memory.
// The caller retains ownership of input and must close it when appropriate.
func RunCommandStreamingReader(client Client, command string, input io.Reader) ([]byte, error) {
	if strings.TrimSpace(command) == "" || input == nil {
		return nil, fmt.Errorf("remote command and input are required")
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		if err := dante_exec.RecordActionEvent("ssh stream reader", map[string]interface{}{
			"command_sha256": scriptSHA256(command),
			"command_bytes":  len(command),
		}); err != nil {
			return nil, err
		}
		return nil, nil
	}
	if err := RequireClient(client); err != nil {
		return nil, err
	}
	session, err := client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("failed to create SSH session: %w", err)
	}
	defer session.Close()

	var output bytes.Buffer
	var mu sync.Mutex
	stdout := newRemoteOutputRecorder(&mu, &output, os.Stdout, "Remote stdout")
	stderr := newRemoteOutputRecorder(&mu, &output, os.Stderr, "Remote stderr")
	defer stdout.Flush()
	defer stderr.Flush()
	session.Stdout = stdout
	session.Stderr = stderr
	session.Stdin = input
	if err := session.Run(command); err != nil {
		return output.Bytes(), fmt.Errorf("ssh input command failed: %w", err)
	}
	return output.Bytes(), nil
}

func runScriptWithEnv(client Client, script string, streamToTaskLog bool, env map[string]string) ([]byte, error) {
	return runScriptWithEnvOptions(client, script, streamToTaskLog, false, env)
}

func runScriptWithEnvOptions(client Client, script string, streamToTaskLog bool, captureOnly bool, env map[string]string) ([]byte, error) {
	envNames, err := sortedShellEnvNames(env)
	if err != nil {
		return nil, err
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		if err := dante_exec.RecordActionEvent("ssh run script", dryRunScriptPayload(script, envNames)); err != nil {
			return nil, err
		}
		log.Info("dry-run: would run SSH script", "script_sha256", scriptSHA256(script), "script_bytes", len(script), "env", envNames)
		return nil, nil
	}
	session, err := client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("failed to create SSH session: %w", err)
	}
	defer session.Close()

	var output bytes.Buffer
	var capturedOutput syncBuffer
	if streamToTaskLog {
		// stdout and stderr may be written concurrently by the SSH package. A
		// shared mutex keeps the combined buffer and line recorder consistent so
		// report logs do not interleave partial bytes from separate streams.
		var mu sync.Mutex
		stdout := newRemoteOutputRecorder(&mu, &output, os.Stdout, "Remote stdout")
		stderr := newRemoteOutputRecorder(&mu, &output, os.Stderr, "Remote stderr")
		defer stdout.Flush()
		defer stderr.Flush()
		session.Stdout = stdout
		session.Stderr = stderr
	} else if captureOnly {
		session.Stdout = &capturedOutput
		session.Stderr = &capturedOutput
	} else {
		session.Stdout = io.MultiWriter(os.Stdout, &output)
		session.Stderr = io.MultiWriter(os.Stderr, &output)
	}
	command := "bash -s"
	stdin := script
	if len(env) > 0 {
		var input strings.Builder
		for _, name := range envNames {
			input.WriteString(env[name])
			input.WriteByte(0)
		}
		input.WriteString(script)
		stdin = input.String()
		command = bashEnvBootstrapCommand(envNames)
	}
	session.Stdin = strings.NewReader(stdin)
	err = session.Run(command)
	if captureOnly {
		output.Write(capturedOutput.Bytes())
	}
	if err != nil {
		wrappedErr := fmt.Errorf("ssh script failed: %w", err)
		if !captureOnly {
			log.ErrorReason(wrappedErr, output.Bytes())
		}
		return output.Bytes(), wrappedErr
	}
	return output.Bytes(), nil
}

func dryRunScriptPayload(script string, envNames []string) map[string]interface{} {
	payload := map[string]interface{}{
		"command":       "bash -s",
		"script_sha256": scriptSHA256(script),
		"script_bytes":  len(script),
	}
	if len(envNames) > 0 {
		payload["env"] = envNames
	}
	return payload
}

func scriptSHA256(script string) string {
	sum := sha256.Sum256([]byte(script))
	return hex.EncodeToString(sum[:])
}

func sortedShellEnvNames(env map[string]string) ([]string, error) {
	names := make([]string, 0, len(env))
	for name := range env {
		if !isShellIdentifier(name) {
			return nil, fmt.Errorf("invalid shell environment variable name %q", name)
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

func isShellIdentifier(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		if i == 0 {
			if (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') && r != '_' {
				return false
			}
			continue
		}
		if (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' {
			return false
		}
	}
	return true
}

func bashEnvBootstrapCommand(envNames []string) string {
	var bootstrap strings.Builder
	bootstrap.WriteString("set -euo pipefail\n")
	for _, name := range envNames {
		bootstrap.WriteString("IFS= read -r -d '' ")
		bootstrap.WriteString(name)
		bootstrap.WriteString(" || true\n")
		bootstrap.WriteString("export ")
		bootstrap.WriteString(name)
		bootstrap.WriteByte('\n')
	}
	bootstrap.WriteString("exec bash -s\n")
	return "bash -c " + shellSingleQuote(bootstrap.String())
}

func shellSingleQuote(value string) string {
	if value == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

type remoteOutputRecorder struct {
	mu     *sync.Mutex
	output *bytes.Buffer
	base   io.Writer
	label  string
	line   strings.Builder
}

// remoteOutputRecorder mirrors bytes to the caller's combined output and to the
// original terminal stream, then records complete remote lines to the action log.
// The line-oriented log is intentionally diagnostic-only; callers should keep
// using the returned []byte for programmatic parsing.
func newRemoteOutputRecorder(mu *sync.Mutex, output *bytes.Buffer, base io.Writer, label string) *remoteOutputRecorder {
	return &remoteOutputRecorder{
		mu:     mu,
		output: output,
		base:   base,
		label:  label,
	}
}

func (r *remoteOutputRecorder) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, err := r.output.Write(p); err != nil {
		return 0, err
	}
	if r.base != nil {
		if _, err := r.base.Write(p); err != nil {
			return 0, err
		}
	}
	for _, b := range p {
		switch b {
		case '\n', '\r':
			// Remote tools often use carriage returns for progress bars. Treat
			// both CR and LF as line boundaries so live reports update without
			// waiting for a final newline.
			r.flushLocked()
		default:
			_ = r.line.WriteByte(b)
		}
	}
	return len(p), nil
}

func (r *remoteOutputRecorder) Flush() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.flushLocked()
}

func (r *remoteOutputRecorder) flushLocked() {
	if r.line.Len() == 0 {
		return
	}
	line := strings.ToValidUTF8(r.line.String(), "")
	r.line.Reset()
	if strings.TrimSpace(line) == "" {
		return
	}
	log.DebugStream(r.label, "content", line)
}
