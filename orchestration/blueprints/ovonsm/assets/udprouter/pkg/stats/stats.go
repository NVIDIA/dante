// SPDX-FileCopyrightText: Copyright (c) 2025 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package stats provides metrics tracking for the UDP router.
package stats

import (
	"encoding/json"
	"runtime"
	"sync/atomic"
)

// Counter is a monotonically increasing counter.
type Counter struct {
	value atomic.Uint64
}

// Add adds a value to the counter.
func (c *Counter) Add(delta uint64) {
	c.value.Add(delta)
}

// Inc increments the counter by 1.
func (c *Counter) Inc() {
	c.value.Add(1)
}

// Load returns the current counter value.
func (c *Counter) Load() uint64 {
	return c.value.Load()
}

// Gauge is a value that can go up and down.
type Gauge struct {
	value atomic.Int64
}

// Set sets the gauge to a specific value.
func (g *Gauge) Set(value int64) {
	g.value.Store(value)
}

// Add adds a value to the gauge (can be negative).
func (g *Gauge) Add(delta int64) {
	g.value.Add(delta)
}

// Inc increments the gauge by 1.
func (g *Gauge) Inc() {
	g.value.Add(1)
}

// Dec decrements the gauge by 1.
func (g *Gauge) Dec() {
	g.value.Add(-1)
}

// Load returns the current gauge value.
func (g *Gauge) Load() int64 {
	return g.value.Load()
}

// PacketLenHistogram tracks packet lengths with zero allocation.
// Buckets: 0, 1-10, 11-50, 51-100, 101-500, 501-1000, 1001-1500, >1500
type PacketLenHistogram struct {
	Len0        atomic.Uint64 // Exactly 0 bytes
	Len1to10    atomic.Uint64 // 1-10 bytes
	Len11to50   atomic.Uint64 // 11-50 bytes
	Len51to100  atomic.Uint64 // 51-100 bytes
	Len101to500 atomic.Uint64 // 101-500 bytes
	Len501to1k  atomic.Uint64 // 501-1000 bytes
	Len1kto1500 atomic.Uint64 // 1001-1500 bytes
	LenOver1500 atomic.Uint64 // >1500 bytes
}

// Record records a packet length in the histogram.
func (h *PacketLenHistogram) Record(len int) {
	switch {
	case len == 0:
		h.Len0.Add(1)
	case len <= 10:
		h.Len1to10.Add(1)
	case len <= 50:
		h.Len11to50.Add(1)
	case len <= 100:
		h.Len51to100.Add(1)
	case len <= 500:
		h.Len101to500.Add(1)
	case len <= 1000:
		h.Len501to1k.Add(1)
	case len <= 1500:
		h.Len1kto1500.Add(1)
	default:
		h.LenOver1500.Add(1)
	}
}

// Snapshot returns a copy of the histogram values.
func (h *PacketLenHistogram) Snapshot() PacketLenHistogramSnapshot {
	return PacketLenHistogramSnapshot{
		Len0:        h.Len0.Load(),
		Len1to10:    h.Len1to10.Load(),
		Len11to50:   h.Len11to50.Load(),
		Len51to100:  h.Len51to100.Load(),
		Len101to500: h.Len101to500.Load(),
		Len501to1k:  h.Len501to1k.Load(),
		Len1kto1500: h.Len1kto1500.Load(),
		LenOver1500: h.LenOver1500.Load(),
	}
}

// PacketLenHistogramSnapshot is a point-in-time snapshot of the histogram.
type PacketLenHistogramSnapshot struct {
	Len0        uint64 `json:"len0"`
	Len1to10    uint64 `json:"len1to10"`
	Len11to50   uint64 `json:"len11to50"`
	Len51to100  uint64 `json:"len51to100"`
	Len101to500 uint64 `json:"len101to500"`
	Len501to1k  uint64 `json:"len501to1k"`
	Len1kto1500 uint64 `json:"len1kto1500"`
	LenOver1500 uint64 `json:"lenOver1500"`
}

// RouterStats holds all router statistics.
type RouterStats struct {
	// Packet counters
	PacketsReceived  Counter `json:"packetsReceived" helptext:"Total packets received"`
	PacketsForwarded Counter `json:"packetsForwarded" helptext:"Total packets successfully forwarded"`
	PacketsDropped   Counter `json:"packetsDropped" helptext:"Total packets dropped"`

	// STUN counters
	STUNRequests  Counter `json:"stunRequests" helptext:"Total STUN binding requests received"`
	STUNValidated Counter `json:"stunValidated" helptext:"STUN requests that passed validation"`
	STUNRejected  Counter `json:"stunRejected" helptext:"STUN requests that failed validation"`

	// Error counters
	ForwardErrors       Counter `json:"forwardErrors" helptext:"Failed forwarding attempts"`
	BufferExhausted     Counter `json:"bufferExhausted" helptext:"Times buffer pool was exhausted"`
	RingBufferFull      Counter `json:"ringBufferFull" helptext:"Times ring buffer was full"`
	ConnectionsCanceled Counter `json:"connectionsCanceled" helptext:"Connections canceled due to errors"`
	ZeroByteForwards    Counter `json:"zeroByteForwards" helptext:"Times forwarder saw 0-byte packet (bug indicator)"`

	// Gauges
	ActiveClients  Gauge `json:"activeClients" helptext:"Currently connected clients"`
	ActiveBindings Gauge `json:"activeBindings" helptext:"Currently active bindings"`

	// Pool metrics (set by router on startup)
	PacketPoolAllocated  Counter `json:"packetPoolAllocated" helptext:"Total packets allocated by buffer pool"`
	BindingPoolAllocated Counter `json:"bindingPoolAllocated" helptext:"Total bindings allocated by binding pool"`

	// Packet length histograms
	ReceivedLengths  PacketLenHistogram `json:"-"` // Histogram of received packet lengths
	ForwardedLengths PacketLenHistogram `json:"-"` // Histogram of forwarded packet lengths
}

// Global router stats instance
var Global = &RouterStats{}

// Reset resets all stats to zero.
func (s *RouterStats) Reset() {
	s.PacketsReceived.value.Store(0)
	s.PacketsForwarded.value.Store(0)
	s.PacketsDropped.value.Store(0)
	s.STUNRequests.value.Store(0)
	s.STUNValidated.value.Store(0)
	s.STUNRejected.value.Store(0)
	s.ForwardErrors.value.Store(0)
	s.BufferExhausted.value.Store(0)
	s.RingBufferFull.value.Store(0)
	s.ConnectionsCanceled.value.Store(0)
	s.ZeroByteForwards.value.Store(0)
	s.ActiveClients.value.Store(0)
	s.ActiveBindings.value.Store(0)
	// Note: Pool allocated counters are not reset as they track total allocations
}

// Snapshot represents a point-in-time snapshot of stats.
type Snapshot struct {
	PacketsReceived      uint64 `json:"packetsReceived"`
	PacketsForwarded     uint64 `json:"packetsForwarded"`
	PacketsDropped       uint64 `json:"packetsDropped"`
	STUNRequests         uint64 `json:"stunRequests"`
	STUNValidated        uint64 `json:"stunValidated"`
	STUNRejected         uint64 `json:"stunRejected"`
	ForwardErrors        uint64 `json:"forwardErrors"`
	BufferExhausted      uint64 `json:"bufferExhausted"`
	RingBufferFull       uint64 `json:"ringBufferFull"`
	ConnectionsCanceled  uint64 `json:"connectionsCanceled"`
	ZeroByteForwards     uint64 `json:"zeroByteForwards"`
	ActiveClients        int64  `json:"activeClients"`
	ActiveBindings       int64  `json:"activeBindings"`
	PacketPoolAllocated  uint64 `json:"packetPoolAllocated"`
	BindingPoolAllocated uint64 `json:"bindingPoolAllocated"`
}

// Snapshot returns a point-in-time snapshot of the stats.
func (s *RouterStats) Snapshot() Snapshot {
	return Snapshot{
		PacketsReceived:      s.PacketsReceived.Load(),
		PacketsForwarded:     s.PacketsForwarded.Load(),
		PacketsDropped:       s.PacketsDropped.Load(),
		STUNRequests:         s.STUNRequests.Load(),
		STUNValidated:        s.STUNValidated.Load(),
		STUNRejected:         s.STUNRejected.Load(),
		ForwardErrors:        s.ForwardErrors.Load(),
		BufferExhausted:      s.BufferExhausted.Load(),
		RingBufferFull:       s.RingBufferFull.Load(),
		ConnectionsCanceled:  s.ConnectionsCanceled.Load(),
		ZeroByteForwards:     s.ZeroByteForwards.Load(),
		ActiveClients:        s.ActiveClients.Load(),
		ActiveBindings:       s.ActiveBindings.Load(),
		PacketPoolAllocated:  s.PacketPoolAllocated.Load(),
		BindingPoolAllocated: s.BindingPoolAllocated.Load(),
	}
}

// JSON returns the stats as a JSON byte slice.
func (s *RouterStats) JSON() ([]byte, error) {
	return json.Marshal(s.Snapshot())
}

// RuntimeStats holds Go runtime statistics.
type RuntimeStats struct {
	// GC stats
	NumGC         uint32  `json:"numGC"`         // Number of completed GC cycles
	NumForcedGC   uint32  `json:"numForcedGC"`   // Number of forced GC cycles
	PauseNs       uint64  `json:"pauseNs"`       // Most recent GC pause in nanoseconds
	PauseTotalNs  uint64  `json:"pauseTotalNs"`  // Total GC pause time
	GCCPUFraction float64 `json:"gcCPUFraction"` // Fraction of CPU used by GC

	// Memory stats
	Alloc        uint64 `json:"alloc"`        // Bytes allocated and still in use
	TotalAlloc   uint64 `json:"totalAlloc"`   // Total bytes allocated (cumulative)
	Sys          uint64 `json:"sys"`          // Total bytes obtained from system
	Mallocs      uint64 `json:"mallocs"`      // Cumulative count of heap objects allocated
	Frees        uint64 `json:"frees"`        // Cumulative count of heap objects freed
	LiveObjects  uint64 `json:"liveObjects"`  // Number of live objects (Mallocs - Frees)
	HeapAlloc    uint64 `json:"heapAlloc"`    // Bytes allocated on heap
	HeapSys      uint64 `json:"heapSys"`      // Bytes obtained from OS for heap
	HeapIdle     uint64 `json:"heapIdle"`     // Bytes in idle spans
	HeapInuse    uint64 `json:"heapInuse"`    // Bytes in non-idle spans
	HeapReleased uint64 `json:"heapReleased"` // Bytes released to OS
	HeapObjects  uint64 `json:"heapObjects"`  // Number of allocated heap objects

	// Goroutines
	NumGoroutine int `json:"numGoroutine"` // Number of goroutines
}

// GetRuntimeStats returns current Go runtime statistics.
func GetRuntimeStats() RuntimeStats {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)

	return RuntimeStats{
		NumGC:         m.NumGC,
		NumForcedGC:   m.NumForcedGC,
		PauseNs:       m.PauseNs[(m.NumGC+255)%256], // Most recent pause
		PauseTotalNs:  m.PauseTotalNs,
		GCCPUFraction: m.GCCPUFraction,

		Alloc:        m.Alloc,
		TotalAlloc:   m.TotalAlloc,
		Sys:          m.Sys,
		Mallocs:      m.Mallocs,
		Frees:        m.Frees,
		LiveObjects:  m.Mallocs - m.Frees,
		HeapAlloc:    m.HeapAlloc,
		HeapSys:      m.HeapSys,
		HeapIdle:     m.HeapIdle,
		HeapInuse:    m.HeapInuse,
		HeapReleased: m.HeapReleased,
		HeapObjects:  m.HeapObjects,

		NumGoroutine: runtime.NumGoroutine(),
	}
}

// AllocationDelta computes the difference between two RuntimeStats snapshots.
type AllocationDelta struct {
	GCRuns      uint32 `json:"gcRuns"`      // Number of GC runs during interval
	Allocations uint64 `json:"allocations"` // Number of allocations during interval
	Frees       uint64 `json:"frees"`       // Number of frees during interval
	BytesAlloc  uint64 `json:"bytesAlloc"`  // Bytes allocated during interval
}

// ComputeDelta computes the difference between two RuntimeStats.
func ComputeDelta(before, after RuntimeStats) AllocationDelta {
	return AllocationDelta{
		GCRuns:      after.NumGC - before.NumGC,
		Allocations: after.Mallocs - before.Mallocs,
		Frees:       after.Frees - before.Frees,
		BytesAlloc:  after.TotalAlloc - before.TotalAlloc,
	}
}

// PrometheusFormat returns stats in Prometheus exposition format.
func (s *RouterStats) PrometheusFormat() string {
	snap := s.Snapshot()
	rt := GetRuntimeStats()

	return `# HELP udprouter_packets_received_total Total packets received
# TYPE udprouter_packets_received_total counter
udprouter_packets_received_total ` + uintToStr(snap.PacketsReceived) + `

# HELP udprouter_packets_forwarded_total Total packets successfully forwarded
# TYPE udprouter_packets_forwarded_total counter
udprouter_packets_forwarded_total ` + uintToStr(snap.PacketsForwarded) + `

# HELP udprouter_packets_dropped_total Total packets dropped
# TYPE udprouter_packets_dropped_total counter
udprouter_packets_dropped_total ` + uintToStr(snap.PacketsDropped) + `

# HELP udprouter_stun_requests_total Total STUN binding requests
# TYPE udprouter_stun_requests_total counter
udprouter_stun_requests_total ` + uintToStr(snap.STUNRequests) + `

# HELP udprouter_stun_validated_total STUN requests that passed validation
# TYPE udprouter_stun_validated_total counter
udprouter_stun_validated_total ` + uintToStr(snap.STUNValidated) + `

# HELP udprouter_stun_rejected_total STUN requests that failed validation
# TYPE udprouter_stun_rejected_total counter
udprouter_stun_rejected_total ` + uintToStr(snap.STUNRejected) + `

# HELP udprouter_forward_errors_total Failed forwarding attempts
# TYPE udprouter_forward_errors_total counter
udprouter_forward_errors_total ` + uintToStr(snap.ForwardErrors) + `

# HELP udprouter_buffer_exhausted_total Times buffer pool was exhausted
# TYPE udprouter_buffer_exhausted_total counter
udprouter_buffer_exhausted_total ` + uintToStr(snap.BufferExhausted) + `

# HELP udprouter_ring_buffer_full_total Times ring buffer was full
# TYPE udprouter_ring_buffer_full_total counter
udprouter_ring_buffer_full_total ` + uintToStr(snap.RingBufferFull) + `

# HELP udprouter_connections_canceled_total Connections canceled due to errors
# TYPE udprouter_connections_canceled_total counter
udprouter_connections_canceled_total ` + uintToStr(snap.ConnectionsCanceled) + `

# HELP udprouter_active_clients Current number of connected clients
# TYPE udprouter_active_clients gauge
udprouter_active_clients ` + intToStr(snap.ActiveClients) + `

# HELP udprouter_active_bindings Current number of active bindings
# TYPE udprouter_active_bindings gauge
udprouter_active_bindings ` + intToStr(snap.ActiveBindings) + `

# HELP udprouter_packet_pool_allocated_total Total packets allocated by buffer pool
# TYPE udprouter_packet_pool_allocated_total counter
udprouter_packet_pool_allocated_total ` + uintToStr(snap.PacketPoolAllocated) + `

# HELP udprouter_binding_pool_allocated_total Total bindings allocated by binding pool
# TYPE udprouter_binding_pool_allocated_total counter
udprouter_binding_pool_allocated_total ` + uintToStr(snap.BindingPoolAllocated) + `

# HELP udprouter_gc_runs_total Total number of completed GC cycles
# TYPE udprouter_gc_runs_total counter
udprouter_gc_runs_total ` + uint32ToStr(rt.NumGC) + `

# HELP udprouter_gc_forced_total Total number of forced GC cycles
# TYPE udprouter_gc_forced_total counter
udprouter_gc_forced_total ` + uint32ToStr(rt.NumForcedGC) + `

# HELP udprouter_gc_pause_ns_total Total GC pause time in nanoseconds
# TYPE udprouter_gc_pause_ns_total counter
udprouter_gc_pause_ns_total ` + uintToStr(rt.PauseTotalNs) + `

# HELP udprouter_gc_cpu_fraction Fraction of CPU used by GC
# TYPE udprouter_gc_cpu_fraction gauge
udprouter_gc_cpu_fraction ` + floatToStr(rt.GCCPUFraction) + `

# HELP udprouter_alloc_bytes Current bytes allocated and in use
# TYPE udprouter_alloc_bytes gauge
udprouter_alloc_bytes ` + uintToStr(rt.Alloc) + `

# HELP udprouter_alloc_bytes_total Total bytes allocated (cumulative)
# TYPE udprouter_alloc_bytes_total counter
udprouter_alloc_bytes_total ` + uintToStr(rt.TotalAlloc) + `

# HELP udprouter_mallocs_total Total number of heap allocations
# TYPE udprouter_mallocs_total counter
udprouter_mallocs_total ` + uintToStr(rt.Mallocs) + `

# HELP udprouter_frees_total Total number of heap frees
# TYPE udprouter_frees_total counter
udprouter_frees_total ` + uintToStr(rt.Frees) + `

# HELP udprouter_heap_objects Current number of allocated heap objects
# TYPE udprouter_heap_objects gauge
udprouter_heap_objects ` + uintToStr(rt.HeapObjects) + `

# HELP udprouter_heap_alloc_bytes Bytes allocated on heap
# TYPE udprouter_heap_alloc_bytes gauge
udprouter_heap_alloc_bytes ` + uintToStr(rt.HeapAlloc) + `

# HELP udprouter_heap_sys_bytes Bytes obtained from OS for heap
# TYPE udprouter_heap_sys_bytes gauge
udprouter_heap_sys_bytes ` + uintToStr(rt.HeapSys) + `

# HELP udprouter_goroutines Current number of goroutines
# TYPE udprouter_goroutines gauge
udprouter_goroutines ` + intToStr(int64(rt.NumGoroutine)) + `

# HELP udprouter_sys_bytes Total bytes obtained from system
# TYPE udprouter_sys_bytes gauge
udprouter_sys_bytes ` + uintToStr(rt.Sys) + `
`
}

func uintToStr(v uint64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

func uint32ToStr(v uint32) string {
	return uintToStr(uint64(v))
}

func intToStr(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [21]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func floatToStr(v float64) string {
	// Simple float formatting - enough for Prometheus
	if v == 0 {
		return "0"
	}
	// Use %g format via simple implementation
	s := make([]byte, 0, 24)
	s = append(s, []byte(formatFloat(v))...)
	return string(s)
}

func formatFloat(f float64) string {
	// Simple float to string - Prometheus just needs reasonable precision
	if f == 0 {
		return "0"
	}
	neg := f < 0
	if neg {
		f = -f
	}

	// Get integer part
	intPart := uint64(f)
	fracPart := f - float64(intPart)

	result := uintToStr(intPart)

	// Add fractional part (6 decimal places)
	if fracPart > 0 {
		result += "."
		for i := 0; i < 6; i++ {
			fracPart *= 10
			digit := int(fracPart)
			result += string(byte('0' + digit))
			fracPart -= float64(digit)
		}
		// Trim trailing zeros
		for len(result) > 0 && result[len(result)-1] == '0' {
			result = result[:len(result)-1]
		}
		if result[len(result)-1] == '.' {
			result = result[:len(result)-1]
		}
	}

	if neg {
		result = "-" + result
	}
	return result
}
