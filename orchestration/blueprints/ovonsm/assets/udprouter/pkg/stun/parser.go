// SPDX-FileCopyrightText: Copyright (c) 2025 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package stun provides STUN packet parsing and validation for the UDP router.
// It extracts USERNAME and MESSAGE-INTEGRITY attributes for authentication.
package stun

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"fmt"
)

// STUN message types
const (
	MessageTypeBindingRequest       = 0x0001
	MessageTypeBindingResponse      = 0x0101
	MessageTypeBindingErrorResponse = 0x0111
	MessageTypeBindingIndication    = 0x0011
)

// STUN attribute types
const (
	AttrMappedAddress     = 0x0001
	AttrUsername          = 0x0006
	AttrMessageIntegrity  = 0x0008
	AttrErrorCode         = 0x0009
	AttrUnknownAttributes = 0x000A
	AttrRealm             = 0x0014
	AttrNonce             = 0x0015
	AttrXorMappedAddress  = 0x0020
	AttrSoftware          = 0x8022
	AttrFingerprint       = 0x8028
	AttrPriority          = 0x0024
	AttrUseCandidate      = 0x0025
	AttrIceControlled     = 0x8029
	AttrIceControlling    = 0x802A
)

// STUN magic cookie (RFC 5389)
const MagicCookie = 0x2112A442

// MagicCookieBytes is the magic cookie as a byte array for XOR operations.
// MagicCookie = 0x2112A442 = {0x21, 0x12, 0xA4, 0x42}
var MagicCookieBytes = [4]byte{0x21, 0x12, 0xA4, 0x42}

// Message header size
const HeaderSize = 20

// Errors
var (
	ErrTooShort           = errors.New("packet too short for STUN")
	ErrInvalidMagic       = errors.New("invalid STUN magic cookie")
	ErrInvalidLength      = errors.New("invalid STUN message length")
	ErrNoUsername         = errors.New("no USERNAME attribute found")
	ErrNoMessageIntegrity = errors.New("no MESSAGE-INTEGRITY attribute found")
	ErrInvalidIntegrity   = errors.New("MESSAGE-INTEGRITY validation failed")
	ErrMalformedUsername  = errors.New("malformed USERNAME attribute (expected ufrag:ufrag format)")
)

// Message represents a parsed STUN message.
// Designed to avoid allocations by using fixed-size arrays.
type Message struct {
	Type           uint16    // Message type
	Length         uint16    // Message length (excluding header)
	TransactionID  [12]byte  // Transaction ID
	Username       [256]byte // USERNAME attribute value
	UsernameLen    int       // Actual username length
	LocalUfrag     [128]byte // Local ufrag (before colon)
	LocalUfragLen  int       // Local ufrag length
	RemoteUfrag    [128]byte // Remote ufrag (after colon)
	RemoteUfragLen int       // Remote ufrag length
	HasIntegrity   bool      // True if MESSAGE-INTEGRITY present
	IntegrityPos   int       // Position of MESSAGE-INTEGRITY in packet
	Raw            []byte    // Reference to raw packet data (no allocation)
}

// IsBindingRequest returns true if this is a STUN Binding Request.
func (m *Message) IsBindingRequest() bool {
	return m.Type == MessageTypeBindingRequest
}

// GetLocalUfrag returns the local ufrag as a string.
// Note: This allocates, use only for validation lookups.
func (m *Message) GetLocalUfrag() string {
	return string(m.LocalUfrag[:min(m.LocalUfragLen, len(m.LocalUfrag))])
}

// GetRemoteUfrag returns the remote ufrag as a string.
// Note: This allocates, use only for validation lookups.
func (m *Message) GetRemoteUfrag() string {
	return string(m.RemoteUfrag[:min(m.RemoteUfragLen, len(m.RemoteUfrag))])
}

// GetUsername returns the full username as a string.
// Note: This allocates, use only for validation lookups.
func (m *Message) GetUsername() string {
	return string(m.Username[:min(m.UsernameLen, len(m.Username))])
}

// Parse parses a STUN message from raw packet data.
// Returns nil if the packet is not a valid STUN message.
// This function does not allocate memory.
func Parse(data []byte) (*Message, error) {
	if len(data) < HeaderSize {
		return nil, ErrTooShort
	}

	msg := &Message{
		Raw: data,
	}

	// Parse header
	msg.Type = binary.BigEndian.Uint16(data[0:2])
	msg.Length = binary.BigEndian.Uint16(data[2:4])

	// Check magic cookie
	if binary.BigEndian.Uint32(data[4:8]) != MagicCookie {
		return nil, ErrInvalidMagic
	}

	// Copy transaction ID
	copy(msg.TransactionID[:], data[8:20])

	// Validate length
	if int(msg.Length)+HeaderSize > len(data) {
		return nil, ErrInvalidLength
	}

	// Message length must be multiple of 4
	if msg.Length%4 != 0 {
		return nil, ErrInvalidLength
	}

	// Parse attributes
	offset := HeaderSize
	end := HeaderSize + int(msg.Length)

	for offset < end {
		if offset+4 > end {
			break
		}

		attrType := binary.BigEndian.Uint16(data[offset:])
		attrLen := binary.BigEndian.Uint16(data[offset+2:])
		offset += 4

		if offset+int(attrLen) > end {
			break
		}

		switch attrType {
		case AttrUsername:
			if attrLen > 256 {
				attrLen = 256
			}
			copy(msg.Username[:], data[offset:offset+int(attrLen)])
			msg.UsernameLen = int(attrLen)
			parseUsername(msg)

		case AttrMessageIntegrity:
			msg.HasIntegrity = true
			msg.IntegrityPos = offset - 4 // Position of the attribute header
		}

		// Attributes are padded to 4-byte boundary
		paddedLen := int(attrLen)
		if paddedLen%4 != 0 {
			paddedLen += 4 - (paddedLen % 4)
		}
		offset += paddedLen
	}

	return msg, nil
}

// parseUsername splits the USERNAME into local and remote ufrags.
// ICE usernames are in format "localUfrag:remoteUfrag".
func parseUsername(msg *Message) {
	colonPos := -1
	for i := 0; i < msg.UsernameLen; i++ {
		if msg.Username[i] == ':' {
			colonPos = i
			break
		}
	}

	if colonPos == -1 {
		// No colon found, treat entire username as local ufrag
		msg.LocalUfragLen = min(msg.UsernameLen, 128)
		copy(msg.LocalUfrag[:], msg.Username[:msg.LocalUfragLen])
		msg.RemoteUfragLen = 0
		return
	}

	// Copy local ufrag (before colon)
	msg.LocalUfragLen = min(colonPos, 128)
	copy(msg.LocalUfrag[:], msg.Username[:msg.LocalUfragLen])

	// Copy remote ufrag (after colon)
	msg.RemoteUfragLen = min(msg.UsernameLen-colonPos-1, 128)
	copy(msg.RemoteUfrag[:], msg.Username[colonPos+1:colonPos+1+msg.RemoteUfragLen])
}

// ValidateIntegrity validates the MESSAGE-INTEGRITY attribute using the provided password.
// Returns nil if validation succeeds.
func ValidateIntegrity(msg *Message, password []byte) error {
	if !msg.HasIntegrity {
		return ErrNoMessageIntegrity
	}

	if msg.IntegrityPos < HeaderSize || msg.IntegrityPos+24 > len(msg.Raw) {
		return ErrInvalidIntegrity
	}

	// MESSAGE-INTEGRITY covers all data up to (but not including) itself
	// We need to temporarily modify the length in the header to compute HMAC
	originalLen := binary.BigEndian.Uint16(msg.Raw[2:4])

	// New length should be up to and including MESSAGE-INTEGRITY (24 bytes: 4 header + 20 HMAC)
	newLen := uint16(msg.IntegrityPos - HeaderSize + 24)
	binary.BigEndian.PutUint16(msg.Raw[2:4], newLen)

	// Compute HMAC-SHA1
	mac := hmac.New(sha1.New, password)
	mac.Write(msg.Raw[:msg.IntegrityPos])
	computed := mac.Sum(nil)

	// Restore original length
	binary.BigEndian.PutUint16(msg.Raw[2:4], originalLen)

	// Compare with MESSAGE-INTEGRITY value (20 bytes after 4-byte attribute header)
	actual := msg.Raw[msg.IntegrityPos+4 : msg.IntegrityPos+24]
	if !hmac.Equal(computed, actual) {
		return ErrInvalidIntegrity
	}

	return nil
}

// IsSTUN returns true if the packet appears to be a STUN message.
// This is a quick check without full parsing.
func IsSTUN(data []byte) bool {
	if len(data) < HeaderSize {
		return false
	}

	// Check magic cookie
	return binary.BigEndian.Uint32(data[4:8]) == MagicCookie
}

// Candidate represents a STUN candidate address.
type Candidate struct {
	IP   []byte
	Port uint16
}

// BuildBindingResponse creates a STUN Binding Response message with one or more candidates.
// Each candidate is added as an XOR-MAPPED-ADDRESS attribute.
// The response includes MESSAGE-INTEGRITY for ICE authentication.
func BuildBindingResponse(request *Message, candidates []Candidate, password string) ([]byte, error) {
	if len(candidates) == 0 {
		return nil, fmt.Errorf("at least one candidate is required")
	}

	// Calculate total response size (including MESSAGE-INTEGRITY: 4 byte header + 20 byte HMAC)
	totalAttrLen := 0
	for _, c := range candidates {
		isIPv6 := len(c.IP) == 16
		if isIPv6 {
			totalAttrLen += 4 + 20 // attr header + IPv6 value
		} else {
			totalAttrLen += 4 + 8 // attr header + IPv4 value
		}
	}
	totalAttrLen += 24 // MESSAGE-INTEGRITY attribute (4 + 20)
	totalLen := HeaderSize + totalAttrLen

	resp := make([]byte, totalLen)

	// Header (length will be updated before HMAC calculation)
	binary.BigEndian.PutUint16(resp[0:2], MessageTypeBindingResponse)
	binary.BigEndian.PutUint32(resp[4:8], MagicCookie)
	copy(resp[8:20], request.TransactionID[:])

	// Add each candidate as XOR-MAPPED-ADDRESS
	offset := HeaderSize
	for _, c := range candidates {
		isIPv6 := len(c.IP) == 16
		attrLen := 8
		if isIPv6 {
			attrLen = 20
		}

		// Attribute header
		binary.BigEndian.PutUint16(resp[offset:], AttrXorMappedAddress)
		binary.BigEndian.PutUint16(resp[offset+2:], uint16(attrLen))
		offset += 4

		// Reserved byte + family
		resp[offset] = 0
		if isIPv6 {
			resp[offset+1] = 0x02 // IPv6
		} else {
			resp[offset+1] = 0x01 // IPv4
		}
		offset += 2

		// XOR port with magic cookie upper 16 bits
		xorPort := c.Port ^ uint16(MagicCookie>>16)
		binary.BigEndian.PutUint16(resp[offset:], xorPort)
		offset += 2

		// XOR IP address
		if isIPv6 {
			// XOR with magic cookie + transaction ID
			xorBytes := make([]byte, 16)
			binary.BigEndian.PutUint32(xorBytes[0:4], MagicCookie)
			copy(xorBytes[4:16], request.TransactionID[:])
			for i := 0; i < 16; i++ {
				resp[offset+i] = c.IP[i] ^ xorBytes[i]
			}
			offset += 16
		} else {
			// XOR with magic cookie only
			for i := range 4 {
				resp[offset+i] = c.IP[i] ^ MagicCookieBytes[i]
			}
			offset += 4
		}
	}

	// Set length in header for HMAC calculation (includes MESSAGE-INTEGRITY)
	binary.BigEndian.PutUint16(resp[2:4], uint16(offset-HeaderSize+24))

	// Compute MESSAGE-INTEGRITY (HMAC-SHA1 over message up to this point)
	mac := hmac.New(sha1.New, []byte(password))
	mac.Write(resp[:offset])
	integrity := mac.Sum(nil)

	// MESSAGE-INTEGRITY attribute
	binary.BigEndian.PutUint16(resp[offset:], AttrMessageIntegrity)
	binary.BigEndian.PutUint16(resp[offset+2:], 20)
	copy(resp[offset+4:], integrity)

	return resp, nil
}

// String returns a string representation of the message type.
func MessageTypeString(t uint16) string {
	switch t {
	case MessageTypeBindingRequest:
		return "BindingRequest"
	case MessageTypeBindingResponse:
		return "BindingResponse"
	case MessageTypeBindingErrorResponse:
		return "BindingErrorResponse"
	case MessageTypeBindingIndication:
		return "BindingIndication"
	default:
		return fmt.Sprintf("Unknown(0x%04x)", t)
	}
}

// BuildBindingRequest creates a STUN Binding Request with USERNAME and MESSAGE-INTEGRITY.
// username is in ICE format: "localUfrag:remoteUfrag"
// password is used to compute MESSAGE-INTEGRITY (HMAC-SHA1)
func BuildBindingRequest(transactionID [12]byte, username, password string) []byte {
	usernameBytes := []byte(username)
	usernameLen := len(usernameBytes)

	// Pad username to 4-byte boundary
	usernamePadded := usernameLen
	if usernamePadded%4 != 0 {
		usernamePadded += 4 - (usernamePadded % 4)
	}

	// Calculate message length (will be adjusted for MESSAGE-INTEGRITY)
	// USERNAME attribute: 4 (header) + padded length
	// MESSAGE-INTEGRITY: 4 (header) + 20 (HMAC-SHA1)
	attrLen := 4 + usernamePadded + 4 + 20
	totalLen := HeaderSize + attrLen

	req := make([]byte, totalLen)

	// Header
	binary.BigEndian.PutUint16(req[0:2], MessageTypeBindingRequest)
	// Length will be set after we know MESSAGE-INTEGRITY position
	binary.BigEndian.PutUint32(req[4:8], MagicCookie)
	copy(req[8:20], transactionID[:])

	offset := HeaderSize

	// USERNAME attribute
	binary.BigEndian.PutUint16(req[offset:], AttrUsername)
	binary.BigEndian.PutUint16(req[offset+2:], uint16(usernameLen))
	copy(req[offset+4:], usernameBytes)
	offset += 4 + usernamePadded

	// MESSAGE-INTEGRITY position
	integrityPos := offset

	// Set length in header for HMAC calculation (up to and including MESSAGE-INTEGRITY)
	binary.BigEndian.PutUint16(req[2:4], uint16(integrityPos-HeaderSize+24))

	// Compute HMAC-SHA1
	mac := hmac.New(sha1.New, []byte(password))
	mac.Write(req[:integrityPos])
	integrity := mac.Sum(nil)

	// MESSAGE-INTEGRITY attribute
	binary.BigEndian.PutUint16(req[offset:], AttrMessageIntegrity)
	binary.BigEndian.PutUint16(req[offset+2:], 20)
	copy(req[offset+4:], integrity)

	return req
}

// ParseXorMappedAddress extracts the XOR-MAPPED-ADDRESS from a STUN response.
// Returns the IP bytes and port, or an error if not found.
func ParseXorMappedAddress(data []byte) (ip []byte, port uint16, err error) {
	if len(data) < HeaderSize {
		return nil, 0, ErrTooShort
	}

	// Verify magic cookie
	if binary.BigEndian.Uint32(data[4:8]) != MagicCookie {
		return nil, 0, ErrInvalidMagic
	}

	msgLen := binary.BigEndian.Uint16(data[2:4])
	if int(msgLen)+HeaderSize > len(data) {
		return nil, 0, ErrInvalidLength
	}

	transactionID := data[8:20]

	offset := HeaderSize
	end := HeaderSize + int(msgLen)

	for offset < end {
		if offset+4 > end {
			break
		}

		attrType := binary.BigEndian.Uint16(data[offset:])
		attrLen := binary.BigEndian.Uint16(data[offset+2:])
		offset += 4

		if offset+int(attrLen) > end {
			break
		}

		if attrType == AttrXorMappedAddress {
			if attrLen < 8 {
				return nil, 0, errors.New("XOR-MAPPED-ADDRESS too short")
			}

			family := data[offset+1]
			xorPort := binary.BigEndian.Uint16(data[offset+2:])
			port = xorPort ^ uint16(MagicCookie>>16)

			switch family {
			case 0x01:
				// IPv4
				ip = make([]byte, 4)
				for i := range 4 {
					ip[i] = data[offset+4+i] ^ MagicCookieBytes[i]
				}
			case 0x02:
				// IPv6
				ip = make([]byte, 16)
				xorBytes := make([]byte, 16)
				binary.BigEndian.PutUint32(xorBytes[0:4], MagicCookie)
				copy(xorBytes[4:16], transactionID)
				for i := range 16 {
					ip[i] = data[offset+4+i] ^ xorBytes[i]
				}
			default:
				return nil, 0, errors.New("unknown address family")
			}

			return ip, port, nil
		}

		// Pad to 4-byte boundary
		paddedLen := int(attrLen)
		if paddedLen%4 != 0 {
			paddedLen += 4 - (paddedLen % 4)
		}
		offset += paddedLen
	}

	return nil, 0, errors.New("XOR-MAPPED-ADDRESS not found")
}
