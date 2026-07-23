// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package webrtc_connectivity_test

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/creasty/defaults"
	"github.com/gorilla/websocket"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/stats"
)

// Types

// TestResult represents the result of a connectivity test
type TestResult struct {
	Host       string
	ResolvedIP string
	Port       int
	Success    bool
	Error      string
	MediaTests []MediaTestResult
}

// MediaTestResult represents the result of a media connectivity test
type MediaTestResult struct {
	Host       string
	ResolvedIP string
	Port       int
	Success    bool
	Error      string
}

// WebSocketMessage represents the WebSocket message structure
type WebSocketMessage struct {
	Type    string          `json:"type,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
	AckID   int             `json:"ackid,omitempty"`
	PeerMsg *PeerMessage    `json:"peer_msg,omitempty"`
}

// PeerMessage represents a message from a peer
type PeerMessage struct {
	From int             `json:"from"`
	To   int             `json:"to"`
	Msg  json.RawMessage `json:"msg"`
}

// SDPMessage represents an SDP message
type SDPMessage struct {
	Type    string `json:"type"`
	Sdp     string `json:"sdp"`
	NvstSdp string `json:"nvstSdp,omitempty"`
}

// IceCredentials contains ICE username fragment and password
type iceCredentials struct {
	ufrag string
	pass  string
}

// SignalingServerInfo represents a WebSocket signaling server
type SignalingServerInfo struct {
	Address string
	Port    int
	Secure  bool // Whether to use WSS instead of WS
}

// MediaServerInfo represents a STUN/ICE media server
type MediaServerInfo struct {
	Address string
	Port    int
}

// RemoteCandidate represents a remote ICE candidate
type RemoteCandidate struct {
	Address       string
	Port          int
	Type          string
	Protocol      string
	FullCandidate string
}

// WebRTCConnectionInfo contains ICE credentials and remote candidates
type WebRTCConnectionInfo struct {
	Credentials      iceCredentials
	RemoteCandidates []RemoteCandidate
}

// Constants

// Constants for WebSocket connection
const (
	WebSocketRetryDelay      = 10 * time.Second
	WebSocketReadTimeout     = 2 * time.Second
	WebSocketPingTimeout     = 100 * time.Millisecond
	WebSocketResponseTimeout = 10 * time.Second
	WebSocketCloseTimeout    = 3 * time.Second
	PacketHeartbeat          = 2
	HeartbeatInterval        = 1 * time.Second
)

// Constants for WebRTC tests
const (
	WebRTCRetryDelay = 3 * time.Second
)

// Constants for STUN checks
const (
	MaxStunCheckAttempts = 4
	StunCheckRetryDelay  = 1 * time.Second
	StunReadTimeout      = 2 * time.Second
)

// Create template for the response with NVST SDP field
const answerTemplate = `{"peer_msg":{"from":%d,"to":%d,"msg":{"type":"answer","sdp":"v=0\r\no=- 1298788130719094372 2 IN IP4 127.0.0.1\r\ns=-\r\nt=0 0\r\na=group:BUNDLE 0 1 2\r\na=msid-semantic: WMS\r\nm=audio 9 UDP/TLS/RTP/SAVPF 111 63\r\nc=IN IP4 0.0.0.0\r\na=rtcp:9 IN IP4 0.0.0.0\r\na=ice-ufrag:xjEG\r\na=ice-pwd:AwkzoYIO3iJ6/doZ46HJz5Kv\r\n` +
	`a=ice-options:trickle\r\na=fingerprint:sha-256 3D:C3:53:04:9A:8B:F8:17:F0:80:DC:F0:0C:BA:EB:41:2E:DB:8A:61:16:7F:FD:0A:AE:4A:F4:B2:5A:F1:DE:0F\r\na=setup:active\r\na=mid:0\r\na=extmap:3 http://www.ietf.org/id/draft-holmer-rmcat-transport-wide-cc-extensions-01\r\n` +
	`a=recvonly\r\na=rtcp-mux\r\na=rtcp-rsize\r\na=rtpmap:111 opus/48000/2\r\na=rtcp-fb:111 transport-cc\r\na=fmtp:111 minptime=10;useinbandfec=1\r\na=rtpmap:63 red/48000/2\r\na=fmtp:63 111/111\r\nm=video 9 UDP/TLS/RTP/SAVPF 96 97 101 102 98\r\nc=IN IP4 0.0.0.0\r\na=rtcp:9 IN IP4 0.0.0.0\r\na=ice-ufrag:xjEG\r\n` +
	`a=ice-pwd:AwkzoYIO3iJ6/doZ46HJz5Kv\r\na=ice-options:trickle\r\na=fingerprint:sha-256 3D:C3:53:04:9A:8B:F8:17:F0:80:DC:F0:0C:BA:EB:41:2E:DB:8A:61:16:7F:FD:0A:AE:4A:F4:B2:5A:F1:DE:0F\r\na=setup:active\r\na=mid:1\r\na=extmap:2 http://www.webrtc.org/experiments/rtp-hdrext/abs-send-time\r\na=extmap:3 http://www.ietf.org/id/draft-holmer-rmcat-transport-wide-cc-extensions-01\r\na=extmap:12 http://www.webrtc.org/experiments/rtp-hdrext/playout-delay\r\na=extmap:7 http://www.webrtc.org/experiments/rtp-hdrext/video-timing\r\na=recvonly\r\n` +
	`a=rtcp-mux\r\na=rtcp-rsize\r\na=rtpmap:96 H264/90000\r\na=rtcp-fb:96 transport-cc\r\na=rtcp-fb:96 ccm fir\r\na=rtcp-fb:96 nack\r\na=rtcp-fb:96 nack pli\r\na=fmtp:96 level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42001f;sps-pps-idr-in-keyframe=1\r\n` +
	`a=rtpmap:97 rtx/90000\r\na=fmtp:97 apt=96;rtx-time=125\r\na=rtpmap:101 H264/90000\r\na=rtcp-fb:101 transport-cc\r\na=rtcp-fb:101 ccm fir\r\na=rtcp-fb:101 nack\r\na=rtcp-fb:101 nack pli\r\na=fmtp:101 level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f;sps-pps-idr-in-keyframe=1\r\na=rtpmap:102 rtx/90000\r\n` +
	`a=fmtp:102 apt=101;rtx-time=125\r\na=rtpmap:98 flexfec-03/90000\r\na=rtcp-fb:98 transport-cc\r\na=fmtp:98 repair-window=10000000\r\nm=application 9 UDP/DTLS/SCTP webrtc-datachannel\r\nc=IN IP4 0.0.0.0\r\na=ice-ufrag:xjEG\r\na=ice-pwd:AwkzoYIO3iJ6/doZ46HJz5Kv\r\na=ice-options:trickle\r\na=fingerprint:sha-256 3D:C3:53:04:9A:8B:F8:17:F0:80:DC:F0:0C:BA:EB:41:2E:DB:8A:61:16:7F:FD:0A:AE:4A:F4:B2:5A:F1:DE:0F\r\na=setup:active\r\na=mid:2\r\na=sctp-port:5000\r\na=max-message-size:262144\r\n","nvstSdp":"v=0\r\no=- 1298788130719094372 2 IN IP4 127.0.0.1\r\ns=-\r\nt=0 0\r\na=group:BUNDLE 0\r\na=msid-semantic: WMS\r\nm=video 9 UDP/TLS/RTP/SAVPF 96\r\nc=IN IP4 0.0.0.0\r\na=rtcp:9 IN IP4 0.0.0.0\r\na=ice-ufrag:xjEG\r\na=ice-pwd:AwkzoYIO3iJ6/doZ46HJz5Kv\r\na=ice-options:trickle\r\na=fingerprint:sha-256 3D:C3:53:04:9A:8B:F8:17:F0:80:DC:F0:0C:BA:EB:41:2E:DB:8A:61:16:7F:FD:0A:AE:4A:F4:B2:5A:F1:DE:0F\r\na=setup:active\r\na=mid:0\r\na=extmap:2 ` +
	`http://www.webrtc.org/experiments/rtp-hdrext/abs-send-time\r\na=recvonly\r\na=rtcp-mux\r\na=rtcp-rsize\r\na=rtpmap:96 H264/90000\r\na=rtcp-fb:96 ccm fir\r\na=rtcp-fb:96 nack\r\na=rtcp-fb:96 nack pli\r\na=fmtp:96 level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42001f\r\na=msid:nvst-stream nvst-video\r\na=ssrc:1234567890 cname:nvst-cname\r\na=ssrc:1234567890 msid:nvst-stream nvst-video\r\na=ssrc:1234567890 mslabel:nvst-stream\r\na=ssrc:1234567890 label:nvst-video\r\na=x-nvst-ts:1\r\na=x-nvst-si:0\r\n"}}}`

type ConnectivityTestConfig struct {
	SignalingServers []SignalingServerInfo
	MediaServers     []MediaServerInfo

	// How long should we pull media data before marking the test as a success?
	ConnectionDuration time.Duration `default:"10s"`

	MaxAttempts int `default:"1"`
}

type connectionTestVars struct {
	maxWebsocketAttempts int
	keepAlive            time.Duration
}

func PerformWebrtcConnectivityTest(req ConnectivityTestConfig) []TestResult {
	log.Debug("Running test", "duration", req.ConnectionDuration, "signaling servers", req.SignalingServers)
	defaults.Set(&req)
	var results []TestResult
	for _, sigServers := range req.SignalingServers {
		sigIPs, err := resolveDNS(sigServers.Address)
		if err != nil {
			log.Info("Failed to resolve DNS", "error", err)
			continue
		}
		for _, sigIP := range sigIPs {
			var success bool
			var mediaResults []MediaTestResult
			var lastError error

			for attempt := 1; attempt <= req.MaxAttempts; attempt++ {

				conn, connInfo, stopChan, err := testWebsocketConnection(sigIP, sigServers.Port, sigServers.Secure, connectionTestVars{
					keepAlive:            req.ConnectionDuration,
					maxWebsocketAttempts: req.MaxAttempts,
				})
				if err != nil {
					log.Warn("Failed to test websocket connection", "error", err)
					lastError = err
					break
				}

				// Create a combined list of media servers including remote ICE candidates
				allMediaServers := append([]MediaServerInfo{}, req.MediaServers...)

				for _, candidate := range connInfo.RemoteCandidates {
					// Skip private IP addresses (starting with 127 or 192)
					if strings.HasPrefix(candidate.Address, "127.") || strings.HasPrefix(candidate.Address, "192.") {
						log.Debug("Skipping private IP address", "address", candidate.Address)
						continue
					}

					allMediaServers = append(allMediaServers, MediaServerInfo{
						Address: candidate.Address,
						Port:    candidate.Port,
					})
				}

				log.Debug("Testing media servers", "servers", allMediaServers)
				mediaResults = testMediaServers(allMediaServers, connInfo.Credentials.ufrag, connInfo.Credentials.pass, req.ConnectionDuration)
				success = hasSuccessfulMediaTest(mediaResults)

				if success {
					closeWebsocketConnection(conn, stopChan)
					break
				}
				log.Warn("Failed to test media servers", "error", err)
				closeWebsocketConnection(conn, stopChan)
				time.Sleep(WebRTCRetryDelay)
			}

			// Create and append the result after all attempts
			var errorMsg string
			if lastError != nil {
				errorMsg = lastError.Error()
			}

			result := TestResult{
				Host:       sigServers.Address,
				ResolvedIP: sigIP,
				Port:       sigServers.Port,
				Success:    success,
				Error:      errorMsg,
				MediaTests: mediaResults,
			}
			results = append(results, result)
		}
	}
	return results
}

// closeWebsocketConnection closes the websocket connection gracefully.
func closeWebsocketConnection(conn *websocket.Conn, stopHeartBeatsChan chan struct{}) {
	if stopHeartBeatsChan != nil {
		select {
		case stopHeartBeatsChan <- struct{}{}:
			log.Debug("Sent stop signal to heartbeat goroutine")
		default:
		}
	}

	conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
	time.Sleep(WebSocketCloseTimeout)
}

func testWebsocketConnection(ip string, port int, secure bool, params connectionTestVars) (*websocket.Conn, WebRTCConnectionInfo, chan struct{}, error) {
	log.Debug("Testing signaling connection", "ip", ip, "port", port, "keepAlive", params.keepAlive)
	emptyInfo := WebRTCConnectionInfo{}

	ctx := stats.StartTrace("webrtc_connectivity_test_establish_websocket",
		stats.WithTraceUnit("ms"))

	conn, stopHeartBeatsChan, err := establishWebSocketConnection(ip, port, secure, params)
	if err != nil {
		return nil, emptyInfo, nil, err
	}
	stats.StopTrace(ctx)

	iceChan := make(chan struct{})
	credChan := make(chan iceCredentials, 1)
	candidateChan := make(chan RemoteCandidate, 10)

	ctx = stats.StartTrace("webrtc_connectivity_test_handle_websocket_messages",
		stats.WithTraceUnit("ms"))

	go handleWebSocketMessages(conn, iceChan, credChan, candidateChan)

	creds, candidates, err := extractIceCredentialsAndCandidates(iceChan, credChan, candidateChan)
	if err != nil {
		return nil, emptyInfo, stopHeartBeatsChan, err
	}
	stats.StopTrace(ctx)

	return conn, WebRTCConnectionInfo{
		Credentials:      creds,
		RemoteCandidates: candidates,
	}, stopHeartBeatsChan, nil
}

// sendWebSocketHeartbeats sends periodic heartbeat packets to keep the WebSocket connection alive
func sendWebSocketHeartbeats(conn *websocket.Conn, stopHeartBeatsChan chan struct{}) {
	ticker := time.NewTicker(HeartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			// Create heartbeat packet as requested
			packet := make([]byte, 10)
			packet[0] = PacketHeartbeat
			packet[1] = 0x00
			packet[2] = 0x00
			packet[3] = 0x00

			// Send the heartbeat packet
			if err := conn.WriteMessage(websocket.BinaryMessage, packet); err != nil {
				log.Info("Failed to send heartbeat", "error", err)
				return
			}

			log.Debug("Sent heartbeat packet")
		case <-stopHeartBeatsChan:
			log.Debug("Received stop signal for heartbeats")
			return
		}
	}
}

func establishWebSocketConnection(ip string, port int, secure bool, params connectionTestVars) (*websocket.Conn, chan struct{}, error) {
	dialer := websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true,
		},
	}

	scheme, originScheme := getConnectionSchemes(secure)
	headers := http.Header{}
	headers.Add("Origin", fmt.Sprintf("%s://%s:%d", originScheme, ip, port))
	url := fmt.Sprintf("%s://%s:%d/sign_in?peer_id=peer-9205783140&version=2", scheme, ip, port)

	log.Debug("Attempting WebSocket connection", "url", url)

	var conn *websocket.Conn
	var err error
	for attempt := 1; attempt <= params.maxWebsocketAttempts; attempt++ {
		log.Debug("WebSocket connection attempt", "url", url, "attempt", attempt)
		conn, _, err = dialer.Dial(url, headers)
		if err == nil {
			log.Debug("WebSocket connection successful", "url", url)

			// Initialize the stop channel
			stopHeartBeatsChan := make(chan struct{})
			go sendWebSocketHeartbeats(conn, stopHeartBeatsChan)

			return conn, stopHeartBeatsChan, nil
		}
		log.Warn("WebSocket connection failed", "error", err)
		if attempt < params.maxWebsocketAttempts {
			time.Sleep(WebSocketRetryDelay)
		}
	}

	return nil, nil, fmt.Errorf("websocket connection failed after %d attempts: %w",
		params.maxWebsocketAttempts, err)
}

func getConnectionSchemes(secure bool) (wsScheme, originScheme string) {
	if secure {
		return "wss", "https"
	}
	return "ws", "http"
}

func extractIceCredentialsAndCandidates(iceChan <-chan struct{},
	credChan <-chan iceCredentials, candidateChan <-chan RemoteCandidate) (iceCredentials, []RemoteCandidate, error) {
	emptyCreds := iceCredentials{}
	var candidates []RemoteCandidate

	// Create a timeout channel
	timeout := time.After(5 * time.Second)

	// Wait for ICE credentials
	var creds iceCredentials
	select {
	case <-iceChan:
		select {
		case creds = <-credChan:
			log.Debug("Received ICE credentials", "ufrag", creds.ufrag, "pass", creds.pass)
		default:
			log.Warn("No ICE credentials received")
		}
	case <-timeout:
		log.Warn("WebSocket timeout waiting for SDP exchange")
	}

	if creds.ufrag == "" || creds.pass == "" {
		return emptyCreds, nil, fmt.Errorf("invalid ICE credentials received")
	}

	// Collect remote ICE candidates for 5 seconds
	collectingCandidates := true
	for collectingCandidates {
		select {
		case candidate := <-candidateChan:
			candidates = append(candidates, candidate)
		case <-timeout:
			collectingCandidates = false
		}
	}

	log.Debug("Collected remote ICE candidates", "count", len(candidates))
	return creds, candidates, nil
}

func handleWebSocketMessages(conn *websocket.Conn, iceChan chan<- struct{},
	credChan chan<- iceCredentials, candidateChan chan<- RemoteCandidate) {
	log.Debug("handleWebSocketMessages started", "ip", conn.RemoteAddr())

	for {
		log.Debug("Waiting for message")
		_, rawMessage, err := conn.ReadMessage()
		if err != nil {
			log.Warn("WebSocket error", "error", err)
			return
		}
		iceUfrag, icePass, processed := processMessageForOffer(conn, rawMessage)
		if processed {
			credChan <- iceCredentials{ufrag: iceUfrag, pass: icePass}
			iceChan <- struct{}{}
			log.Debug("Processed offer, keeping websocket open")
		}
		processMessageForRemoteIce(rawMessage, candidateChan)
	}
}

func processMessageForRemoteIce(rawMessage []byte, candidateChan chan<- RemoteCandidate) {
	var msg WebSocketMessage
	if err := json.Unmarshal(rawMessage, &msg); err != nil {
		log.Warn("Failed to parse message for ICE candidate", "error", err)
		return
	}

	if msg.PeerMsg == nil {
		return
	}

	var msgStr string
	if err := json.Unmarshal(msg.PeerMsg.Msg, &msgStr); err != nil {
		log.Warn("Failed to parse peer message for ICE candidate", "error", err)
		return
	}

	var iceCandidate struct {
		SdpMLineIndex int    `json:"sdpMLineIndex"`
		SdpMid        string `json:"sdpMid"`
		Candidate     string `json:"candidate"`
	}

	if err := json.Unmarshal([]byte(msgStr), &iceCandidate); err != nil {
		// Not an ICE candidate message, just return
		return
	}

	log.Notice("OK: Received remote ICE candidate")
	log.Debug("ICE candidate",
		"candidate", iceCandidate.Candidate,
		"sdpMid", iceCandidate.SdpMid,
		"sdpMLineIndex", iceCandidate.SdpMLineIndex)

	parsedCandidate := parseIceCandidate(iceCandidate.Candidate)
	if parsedCandidate != nil {
		candidateChan <- *parsedCandidate
	}
}

func parseIceCandidate(candidateStr string) *RemoteCandidate {
	// Example candidate string: "candidate:1467124330 1 udp 2113811454 127.0.0.1 47998 typ host"
	parts := strings.Fields(candidateStr)
	if len(parts) < 8 {
		return nil
	}

	// Extract the relevant parts
	protocol := parts[2]
	address := parts[4]
	portStr := parts[5]
	candidateType := parts[7]

	port, err := strconv.Atoi(portStr)
	if err != nil {
		return nil
	}

	return &RemoteCandidate{
		Address:       address,
		Port:          port,
		Type:          candidateType,
		Protocol:      protocol,
		FullCandidate: candidateStr,
	}
}

func processMessageForOffer(conn *websocket.Conn, rawMessage []byte) (string, string, bool) {
	var msg WebSocketMessage
	if err := json.Unmarshal(rawMessage, &msg); err != nil {
		log.Warn("Failed to parse message", "error", err)
		return "", "", false
	}

	if msg.PeerMsg == nil {
		return "", "", false
	}

	var msgStr string
	if err := json.Unmarshal(msg.PeerMsg.Msg, &msgStr); err != nil {
		log.Warn("Failed to parse peer message", "error", err)
		return "", "", false
	}

	var sdpMsg SDPMessage
	if err := json.Unmarshal([]byte(msgStr), &sdpMsg); err != nil {
		log.Warn("Failed to parse SDP message", "error", err)
		return "", "", false
	}

	if sdpMsg.Type != "offer" {
		return "", "", false
	}

	log.Notice("OK: Received SDP offer")
	log.Debug("SDP offer", "sdp", sdpMsg.Sdp)
	iceUfrag := extractIceUfrag(sdpMsg.Sdp)
	icePass := extractIcePwd(sdpMsg.Sdp)

	answer := fmt.Sprintf(answerTemplate,
		msg.PeerMsg.To,   // Our From ID (was their To)
		msg.PeerMsg.From, // Our To ID (was their From)
	)

	if err := conn.WriteMessage(websocket.TextMessage, []byte(answer)); err != nil {
		log.Notice("Failed: Send SDP answer")
		log.Warn("Failed to send SDP answer", "error", err)
		return "", "", false
	}

	log.Notice("OK: Sent SDP answer")
	log.Debug("SDP answer", "answer", answer)
	return iceUfrag, icePass, true
}

func resolveDNS(host string) ([]string, error) {
	log.Debug("Resolving DNS entry", "name", host)
	ips, err := net.LookupHost(host)
	if err != nil {
		return nil, err
	}
	return ips, nil
}

func extractIceUfrag(sdp string) string {
	return extractSDPAttribute(sdp, "a=ice-ufrag:")
}

func extractIcePwd(sdp string) string {
	return extractSDPAttribute(sdp, "a=ice-pwd:")
}

func extractSDPAttribute(sdp, prefix string) string {
	lines := strings.Split(sdp, "\r\n")
	for _, line := range lines {
		if strings.HasPrefix(line, prefix) {
			return strings.TrimPrefix(line, prefix)
		}
	}
	return ""
}

func hasSuccessfulMediaTest(mediaResults []MediaTestResult) bool {
	for _, result := range mediaResults {
		if result.Success {
			return true
		}
	}
	return false
}

func testStunICE(ip string, port int, iceUfrag, icePass string, keepAlive time.Duration) error {
	addr := net.JoinHostPort(ip, fmt.Sprintf("%d", port))
	var earlyExit bool
	var stunSuccess bool
	stunSuccess = false
	if keepAlive == 0 {
		earlyExit = true
		keepAlive = MaxStunCheckAttempts * StunCheckRetryDelay
	}

	failures := 0
	attempt := 0

	// Create a connection for the test
	conn, err := net.Dial("udp", addr)
	if err != nil {
		return fmt.Errorf("UDP connection failed: %w", err)
	}
	defer conn.Close()

	log.Info(fmt.Sprintf("Holding connections alive for %s", keepAlive))
	a := time.NewTimer(keepAlive)
	defer a.Stop()
	ticker := time.NewTicker(StunCheckRetryDelay)
	defer ticker.Stop()

	start := time.Now()
Loop:
	for {
		log.Debug("Attempting STUN connection", "attempt", attempt, "addr", addr)
		ctx := stats.StartTrace("webrtc_connectivity_test_stun_binding_request",
			stats.WithTraceUnit("ms"))
		bindingReq := createStunBindingRequest(iceUfrag, icePass)

		log.Debug("Sending STUN binding request", "addr", addr, "attempt", attempt)
		if _, err := conn.Write(bindingReq); err != nil {
			log.Warn("Failed to send STUN request", "attempt", attempt, "error", err)
			continue
		}

		conn.SetReadDeadline(time.Now().Add(StunReadTimeout))
		resp := make([]byte, 1024)
		_, err := conn.Read(resp)
		if err == nil {
			//TODO:
			// This currently assumes any incoming packet is a response.
			// This is not the case for NVCF where there are incoming STUN requests. So we should check if the incoming packet is a STUN response and only then stop the trace.
			stats.StopTrace(ctx)
			log.Debug("Received STUN binding response")
			stunSuccess = true
			if earlyExit {
				return nil
			}
		} else {
			failures++
			if failures >= MaxStunCheckAttempts {
				return fmt.Errorf("STUN connection failed after %d attempts. Connection refused on %s",
					MaxStunCheckAttempts, addr)
			}
			log.Warn("STUN read failed", "attempt", attempt, "error", err)
		}

		log.Debug("Blocking until ticker or keep alive ends...", "runtime", time.Since(start))
		select {
		case <-a.C:
			log.Debug("Keep alive finished, exiting...")
			break Loop
		case <-ticker.C:
			attempt += 1
		}

		select {
		case <-a.C:
		default:
		}
	}

	if !stunSuccess {
		return fmt.Errorf("STUN connection failed after %d attempts. Connection refused on %s",
			MaxStunCheckAttempts, addr)
	}
	return nil
}

func createStunBindingRequest(iceUfrag, icePass string) []byte {
	// Construct base packet up to the USERNAME attribute header
	bindingReq := []byte{
		0x00, 0x01, 0x00, 0x50, // STUN Binding Request, placeholder length (will be ignored here)
		0x21, 0x12, 0xa4, 0x42, // Magic cookie
		0x6a, 0x71, 0x53, 0x4d, 0x33, 0x7a, 0x53, 0x56, // Transaction ID
		0x6a, 0x6f, 0x58, 0x51, // Transaction ID continued
		0x00, 0x06, // USERNAME attribute type
		0x00, 0x00, // Placeholder for username length (to be filled)
	}

	// Construct username (remoteUfrag:localUfrag)
	username := fmt.Sprintf("%s:xjEG", iceUfrag)
	usernameBytes := []byte(username)
	usernameLen := len(usernameBytes)

	// Update the USERNAME attribute length field
	bindingReq[22] = byte(usernameLen >> 8)
	bindingReq[23] = byte(usernameLen & 0xFF)

	// Append the username
	bindingReq = append(bindingReq, usernameBytes...)

	// Add padding for 32-bit alignment
	padding := (4 - (usernameLen % 4)) % 4
	log.Debug("padding", "padding", padding)
	for i := 0; i < padding; i++ {
		bindingReq = append(bindingReq, 0x00)
	}

	// Append the remaining fixed attributes (unchanged)
	bindingReq = append(bindingReq, []byte{
		0xc0, 0x57, 0x00, 0x04,
		0x00, 0x00, 0x03, 0xe7, 0x80, 0x2a, 0x00, 0x08,
		0xde, 0xf3, 0x0d, 0x64, 0x29, 0xc2, 0x22, 0x7b,
		0x00, 0x25, 0x00, 0x00, 0x00, 0x24, 0x00, 0x04,
		0x6e, 0x00, 0x1e, 0xff, 0x00, 0x08, 0x00, 0x14,
		0xe2, 0xfe, 0x80, 0x4f, 0xa2, 0xa8, 0x67, 0x7b,
		0x0d, 0xd1, 0xc4, 0x8f, 0x02, 0x4c, 0xff, 0xfa,
		0x55, 0x93, 0x16, 0x61, 0x80, 0x28, 0x00, 0x04,
		0xc8, 0xeb, 0x5b, 0xd6, // Original fingerprint
	}...)

	// Calculate message integrity
	bindingReq = updateStunMessageIntegrity(bindingReq, icePass)

	// Calculate fingerprint
	bindingReq = updateStunFingerprint(bindingReq)

	return bindingReq
}

func updateStunMessageIntegrity(bindingReq []byte, icePass string) []byte {
	messageToIntegrity := bindingReq[:len(bindingReq)-32]
	originalLen := binary.BigEndian.Uint16(messageToIntegrity[2:4])
	adjustedLen := originalLen - 8

	// Adjust length for integrity calculation
	binary.BigEndian.PutUint16(messageToIntegrity[2:4], adjustedLen)

	// Calculate message integrity
	mac := hmac.New(sha1.New, []byte(icePass))
	mac.Write(messageToIntegrity)
	calculatedIntegrity := mac.Sum(nil)

	// Restore original length
	binary.BigEndian.PutUint16(messageToIntegrity[2:4], originalLen)

	// Update the MESSAGE-INTEGRITY value in the packet
	copy(bindingReq[len(bindingReq)-28:len(bindingReq)-8], calculatedIntegrity)

	return bindingReq
}

func updateStunFingerprint(bindingReq []byte) []byte {
	// Calculate fingerprint
	packetWithoutFingerprint := bindingReq[:len(bindingReq)-8]
	calculatedCrc := crc32.ChecksumIEEE(packetWithoutFingerprint) ^ 0x5354554e

	// Update fingerprint in packet
	binary.BigEndian.PutUint32(bindingReq[len(bindingReq)-4:], calculatedCrc)

	return bindingReq
}

func testMediaServers(mediaServers []MediaServerInfo, iceUfrag, icePass string, keepAlive time.Duration) []MediaTestResult {
	var mediaResults []MediaTestResult

	if iceUfrag == "" || icePass == "" {
		log.Warn("No ICE credentials available to test media servers")
		return mediaResults
	}

	for _, mediaServer := range mediaServers {
		log.Debug("Testing media server", "server", mediaServer)
		serverResults := testSingleMediaServer(mediaServer, iceUfrag, icePass, keepAlive)
		mediaResults = append(mediaResults, serverResults...)
	}

	return mediaResults
}

func testSingleMediaServer(mediaServer MediaServerInfo, iceUfrag, icePass string, keepAlive time.Duration) []MediaTestResult {
	log.Debug("Testing media server", "address", mediaServer.Address)

	var results []MediaTestResult

	mediaIPs, err := resolveDNS(mediaServer.Address)
	if err != nil {
		results = append(results, createFailedMediaResult(mediaServer, "",
			fmt.Sprintf("DNS resolution failed: %v", err)))
		return results
	}

	for _, mediaIP := range mediaIPs {
		result := testMediaIP(mediaServer, mediaIP, iceUfrag, icePass, keepAlive)
		results = append(results, result)
	}

	return results
}

func createFailedMediaResult(server MediaServerInfo, ip string, errMsg string) MediaTestResult {
	return MediaTestResult{
		Host:       server.Address,
		ResolvedIP: ip,
		Port:       server.Port,
		Error:      errMsg,
		Success:    false,
	}
}

func testMediaIP(server MediaServerInfo, ip string, iceUfrag, icePass string, keepAlive time.Duration) MediaTestResult {
	result := MediaTestResult{
		Host:       server.Address,
		ResolvedIP: ip,
		Port:       server.Port,
	}

	if err := testStunICE(ip, server.Port, iceUfrag, icePass, keepAlive); err != nil {
		result.Error = err.Error()
		result.Success = false
	} else {
		result.Success = true
	}
	return result
}
