# UDP Router

A high-performance userspace UDP router with STUN/ICE-lite authentication for forwarding UDP traffic between clients and backends.

## Features

- **Zero-Allocation Forwarding**: Pre-allocated buffer pools using `sync.Pool` minimize GC pauses
- **ICE-Lite Authentication**: Validates STUN binding requests using ICE credentials (username/password)
- **Dual-Stack Support**: IPv4-only, IPv6-only, or dual-stack (IPv4 + IPv6) modes
- **HTTP API**: RESTful API for managing bindings with JWT authentication
- **Multi-threaded**: N listener threads with `SO_REUSEPORT` for kernel-level load balancing
- **Connected Sockets**: Per-binding connected UDP sockets for efficient bidirectional forwarding
- **Idle Timeout**: Automatic cleanup of bindings with no traffic
- **Prometheus Metrics**: Full observability with packet counts, latency histograms, and more

## Architecture

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                              UDP Router                                      │
├─────────────────────────────────────────────────────────────────────────────┤
│                                                                              │
│  ┌─────────────────┐    ┌─────────────────┐    ┌─────────────────────────┐  │
│  │   HTTP API      │    │  Binding Store  │    │   UDP Sockets           │  │
│  │   (JWT Auth)    │────│  (sync.Map +    │────│   (SO_REUSEPORT)        │  │
│  │   port 8000     │    │   Pool)         │    │   IPv4: 0.0.0.0:3478    │  │
│  └─────────────────┘    └─────────────────┘    │   IPv6: [::]:3478       │  │
│                                                └───────────┬─────────────┘  │
│                                                            │                 │
│  ┌────────────────────────────────────────────────────────┼───────────────┐ │
│  │                  Listener Threads (N per protocol)     │               │ │
│  │  ┌──────────────┐  ┌──────────────┐  ┌──────────────┐  │               │ │
│  │  │ IPv4 Listener│  │ IPv4 Listener│  │ IPv6 Listener│  │               │ │
│  │  │ + Buffer Pool│  │ + Buffer Pool│  │ + Buffer Pool│  │               │ │
│  │  └──────┬───────┘  └──────┬───────┘  └──────┬───────┘  ▼               │ │
│  │         │                 │                 │    ┌────────────┐        │ │
│  │         │                 │                 │    │   STUN     │        │ │
│  │         └─────────────────┴─────────────────┴───►│  Validator │        │ │
│  │                                                  └────────────┘        │ │
│  └────────────────────────────────────────────────────────────────────────┘ │
│                                                                              │
│  ┌────────────────────────────────────────────────────────────────────────┐ │
│  │              Per-Binding Connected Sockets + Return Loops              │ │
│  │  ┌─────────────────┐  ┌─────────────────┐  ┌─────────────────┐        │ │
│  │  │ Binding 1       │  │ Binding 2       │  │ Binding N       │        │ │
│  │  │ └─ ServerConn   │  │ └─ ServerConn   │  │ └─ ServerConn   │  ...   │ │
│  │  │ └─ ReturnLoop   │  │ └─ ReturnLoop   │  │ └─ ReturnLoop   │        │ │
│  │  └─────────────────┘  └─────────────────┘  └─────────────────┘        │ │
│  └────────────────────────────────────────────────────────────────────────┘ │
└─────────────────────────────────────────────────────────────────────────────┘
```

## Data Flow

1. **Server (Backend) sends STUN** → Router creates connected socket → Starts return loop
2. **Client sends STUN** → Router records client address
3. **Client → Server**: Packets forwarded via connected socket to backend
4. **Server → Client**: Return loop reads from connected socket, sends via listener socket

## Usage Flow

1. **Internal service creates binding** via `PUT /v1/binding`:
   ```json
   {
     "sessionId": "unique-session-id",
     "sessionDestinationAddress": "10.0.0.5:5004",
     "maxDuration": 3600
   }
   ```

2. **Router returns credentials**:
   ```json
   {
     "sessionPublicAddress": "203.0.113.1:3478",
     "password": "randomly-generated-password",
     "username": "randomly-generated-ufrag",
     "stunPort": 3478,
     "stunServerAddress": "stun.example.com"
   }
   ```

3. **Backend sends STUN binding request** with ICE credentials (first STUN)

4. **Client sends STUN binding request** with same credentials (second STUN)

5. **Bidirectional forwarding active**:
   - Client → Backend (via connected socket)
   - Backend → Client (via return loop)

6. **Cleanup**: Binding removed via `DELETE /v1/binding` or idle timeout

## Building

```bash
# Build all binaries
just udprouter-build-all

# Or manually:
cd src/udprouter
go build -o udprouter ./cmd/router
```

## Running

```bash
# With default config (IPv4 on 0.0.0.0:3478)
./udprouter

# With config file
./udprouter -config config.json

# IPv6 only
UDPROUTER_UDP_LISTEN_ADDR_V6="::" ./udprouter

# Dual-stack (IPv4 + IPv6)
UDPROUTER_UDP_LISTEN_ADDR="0.0.0.0" UDPROUTER_UDP_LISTEN_ADDR_V6="::" ./udprouter
```

## Configuration

Configuration can be set via JSON file or environment variables with `UDPROUTER_` prefix.

### UDP Configuration

| Setting | Env Var | Description | Default |
|---------|---------|-------------|---------|
| `udp.listenAddr` | `UDPROUTER_UDP_LISTEN_ADDR` | IPv4 listen address | (empty) |
| `udp.listenAddrV6` | `UDPROUTER_UDP_LISTEN_ADDR_V6` | IPv6 listen address | (empty) |
| `udp.listenPort` | `UDPROUTER_UDP_LISTEN_PORT` | UDP port | 3478 |
| `udp.publicAddr` | `UDPROUTER_UDP_PUBLIC_ADDR` | Public IPv4 for STUN responses | |
| `udp.publicAddrV6` | `UDPROUTER_UDP_PUBLIC_ADDR_V6` | Public IPv6 for STUN responses | |
| `udp.numListenerThreads` | `UDPROUTER_UDP_NUM_LISTENER_THREADS` | Listener goroutines per protocol | 4 |

**Addressing Modes:**
- Both `listenAddr` and `listenAddrV6` set → **Dual-stack**
- Only `listenAddr` set → **IPv4 only**
- Only `listenAddrV6` set → **IPv6 only**
- Neither set → **IPv4 on 0.0.0.0** (default)

### HTTP Configuration

| Setting | Env Var | Description | Default |
|---------|---------|-------------|---------|
| `http.listenAddr` | `UDPROUTER_HTTP_LISTEN_ADDR` | HTTP bind address | 127.0.0.1 |
| `http.listenPort` | `UDPROUTER_HTTP_LISTEN_PORT` | HTTP API port | 8000 |
| `http.metricsPort` | `UDPROUTER_HTTP_METRICS_PORT` | Prometheus metrics port | 9090 |

### Binding Configuration

| Setting | Env Var | Description | Default |
|---------|---------|-------------|---------|
| `binding.defaultMaxSessionLength` | `UDPROUTER_BINDING_DEFAULT_MAX_SESSION_LENGTH` | Default binding TTL | 24h |
| `binding.noTrafficTimeout` | `UDPROUTER_BINDING_NO_TRAFFIC_TIMEOUT` | Idle timeout | 30m |
| `binding.preAllocatedSessions` | `UDPROUTER_BINDING_PRE_ALLOCATED_SESSIONS` | Pre-allocated binding pool | 100 |

### Tuning Configuration

| Setting | Env Var | Description | Default |
|---------|---------|-------------|---------|
| `tuning.bufferPoolSize` | `UDPROUTER_TUNING_BUFFER_POOL_SIZE` | Buffers per listener | 1024 |
| `tuning.recvBufferSize` | `UDPROUTER_TUNING_RECV_BUFFER_SIZE` | Socket receive buffer | 4MB |
| `tuning.sendBufferSize` | `UDPROUTER_TUNING_SEND_BUFFER_SIZE` | Socket send buffer | 4MB |

## API Endpoints

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/v1/health` | Liveness check (always returns OK if process is alive) |
| `GET` | `/v1/ready` | Readiness check (verifies UDP listener via probe) |
| `PUT` | `/v1/binding` | Allocate a new binding |
| `DELETE` | `/v1/binding` | Deallocate a binding |
| `GET` | `/v1/binding/{sessionId}` | Get binding details |
| `GET` | `/metrics` | Prometheus metrics |
| `GET` | `/debug/stats` | Debug statistics (JSON) |
| `GET` | `/debug/pprof/*` | Go pprof endpoints |

All `/v1/*` endpoints require `Authorization: Bearer <JWT>` header (unless auth is disabled).

## Health Checks

The router provides two health check endpoints for Kubernetes:

| Endpoint | Purpose | Use Case |
|----------|---------|----------|
| `/v1/health` | Liveness check | K8s liveness probe - restart if unresponsive |
| `/v1/ready` | Readiness check | K8s readiness probe - gate traffic routing |

Both endpoints return `200 OK` with `{"status": "healthy"}` or `{"status": "ready"}` when the HTTP server is responding. The NLB health check validates the full network path.

## Testing

```bash
# Run all integration tests (IPv4, IPv6, dual-stack)
just udprouter-integration-tests

# Individual test modes
just udprouter-test-ipv4        # IPv4 only
just udprouter-test-ipv6        # IPv6 only  
just udprouter-test-dual-stack  # IPv6 client + IPv4 server

# Load test
just udprouter-test-concurrent clients=10 duration=60s

# Unit tests
just udprouter-test
```

## Metrics

Prometheus metrics available at `/metrics`:

- `udprouter_packets_received_total` - Total packets received
- `udprouter_packets_forwarded_total` - Total packets forwarded
- `udprouter_packets_dropped_total` - Total packets dropped
- `udprouter_stun_requests_total` - STUN requests received
- `udprouter_stun_validated_total` - STUN requests validated
- `udprouter_active_clients` - Currently connected clients
- `udprouter_forward_errors_total` - Forwarding errors
- `udprouter_packet_lengths_received` - Histogram of received packet sizes
- `udprouter_packet_lengths_forwarded` - Histogram of forwarded packet sizes

## Performance Tuning

1. **Buffer pool size**: Increase `tuning.bufferPoolSize` for high packet rates
2. **Socket buffers**: Set `recvBufferSize`/`sendBufferSize` to match kernel limits (`sysctl net.core.rmem_max`)
3. **Listener threads**: Set `numListenerThreads` ≤ CPU cores (kernel distributes via SO_REUSEPORT)
4. **Idle timeout**: Adjust `noTrafficTimeout` based on expected session patterns
