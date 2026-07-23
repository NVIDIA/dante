// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package uuid

import (
	"crypto/sha1"
	"fmt"
	"strings"
	"sync/atomic"

	googleuuid "github.com/google/uuid"
)

const dryRunSeed = "dante-dry-run-seed-v1"

var (
	executionMode string
	counter       atomic.Uint64
)

// SetExecutionMode sets the process execution mode used for UUID generation.
func SetExecutionMode(mode string) {
	executionMode = strings.TrimSpace(mode)
}

// New returns a new UUID.
// In dry-run mode this returns a deterministic seeded UUID sequence.
func New() googleuuid.UUID {
	if isDryRun() {
		n := counter.Add(1)
		return seededUUID(fmt.Sprintf("counter:%d", n))
	}
	return googleuuid.New()
}

// NewString returns a UUID string.
func NewString() string {
	return New().String()
}

// NewForKey returns a deterministic UUID for a stable key in dry-run mode.
func NewForKey(key string) googleuuid.UUID {
	if isDryRun() {
		return seededUUID("key:" + key)
	}
	return googleuuid.New()
}

// NewStringForKey returns a UUID string for a stable key.
func NewStringForKey(key string) string {
	return NewForKey(key).String()
}

func isDryRun() bool {
	mode := executionMode
	return mode == "dry-run" || mode == "record"
}

func seededUUID(input string) googleuuid.UUID {
	sum := sha1.Sum([]byte(dryRunSeed + ":" + input))
	var b [16]byte
	copy(b[:], sum[:16])

	// Force RFC4122 v4 layout bits so output looks like a standard UUID.
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80

	id, err := googleuuid.FromBytes(b[:])
	if err != nil {
		// This should never fail with 16 bytes.
		panic(err)
	}
	return id
}
