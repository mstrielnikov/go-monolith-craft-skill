# Go Network Performance, Transport & Streaming Engineering

Framework-agnostic Go networking discipline for high-throughput, low-latency, container-safe backend services across `net/http` (`http.ServeMux`, `chi`, `httprouter`, `gin`), `fiber` (`fasthttp`), `gnet` (event-loop reactor), and `gRPC`.

---

## 1. Choosing the Right Go Network Engine

Keep domain, application, auth/security policy, and rate-limit accounting in pure framework-agnostic Go packages (`internal/<context>/domain`, `internal/<context>/app`, `internal/common/security`). Choose the transport engine strictly by workload profile and `pprof` evidence:

| Engine / Router | Concurrency Model | HTTP/2 & gRPC | Memory & Allocation Profile | Best Fit & Mandatory Caveats |
|---|---|---|---|---|
| **`net/http` (`http.ServeMux` Go 1.22+, `chi`, `httprouter`, `gin`)** | Goroutine-per-connection over Go netpoller (epoll/kqueue/IOCP) | Native HTTP/1.1 + HTTP/2 (ALPN & h2c via `http.Protocols`) + HTTP/3 (`quic-go`) | ~4–8 KB/idle conn; `gin`/`httprouter` add radix routing + `sync.Pool` contexts | **Default choice (95%+ of services).** Full `http.Handler`, `http.ResponseController`, OTel, and gRPC ecosystem compatibility. In `gin`, always set `r.ContextWithFallback = true` and `r.SetTrustedProxies(...)` and never call `r.Run(...)` directly. |
| **`fiber` (`fasthttp`)** | Worker pool + aggressive `sync.Pool` buffer reuse | **No native HTTP/2 server** (requires L7 proxy for h2/gRPC) | Near-zero per-request heap allocs | Use **only** when `pprof` proves HTTP/1.1 parsing/allocs dominate CPU (e.g., ultra-high-QPS edge APIs with minimal I/O). **Critical safety caveat:** `fasthttp` reuses request byte buffers after the handler returns — never retain `c.Params`, headers, or body strings across goroutines without copying (`strings.Clone` / `bytes.Clone`). |
| **`gnet` / `nbio` (Reactor / Event-Loop)** | Multi-core epoll/kqueue reactors (no goroutine-per-conn) | Raw TCP/UDP (L4) or custom HTTP/WS codec | Minimal RAM/GC at C100K–C1M+ mostly-idle persistent sockets | Ideal for L4 proxies, `CONNECT` tunnels, IoT/binary protocols, and massive fanout gateways. **Critical rule:** **never** block `OnTraffic`/`OnOpen` with DB queries, OIDC token exchanges, or synchronous RPCs — offload blocking work to a bounded worker pool. |

---

## 2. Hardened `http.Server`, HTTP/2, TLS & Multi-Listener Lifecycle

### Explicit `http.Server` Timeouts (Never Use `http.ListenAndServe` or `r.Run`)
Bare `http.ListenAndServe`, `http.ListenAndServeTLS`, and Gin's `r.Run` leave all timeouts at `0`, exposing the server to Slowloris and stuck-socket DoS. Always configure an explicit `&http.Server{}` (or equivalent `fiber.Config` timeouts):

```go
rootCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
defer stop()

srv := &http.Server{
	Addr:              cfg.HTTPAddr,
	Handler:           handler,
	ReadHeaderTimeout: 5 * time.Second,  // Mandatory Slowloris defense
	ReadTimeout:       15 * time.Second, // Bounds full body read (raise/stream for large uploads)
	WriteTimeout:      30 * time.Second, // For mixed REST + SSE servers, set 0 and use ResponseController per route
	IdleTimeout:       90 * time.Second, // Bounds idle keep-alive sockets
	MaxHeaderBytes:    1 << 20,          // 1 MiB header cap
	BaseContext:       func(net.Listener) context.Context { return rootCtx },
	TLSConfig: &tls.Config{
		MinVersion: tls.VersionTLS13, // Or tls.VersionTLS12 with modern AEAD suites if legacy clients require it
	},
}
```

### TLS, Auto-TLS & HTTP/2 Hygiene
- **Hot-reload certificates** via `tls.Config.GetCertificate` rather than restarting listeners.
- **Never rely on local `autocert.DirCache`** in horizontally scaled multi-node deployments (triggers ACME rate limits and split-brain certs); terminate TLS at the reverse proxy/CDN edge or use a shared encrypted cache.
- **Configure HTTP/2 explicitly** on Go 1.24+ via `srv.HTTP2 = &http.HTTP2Config{MaxConcurrentStreams: 250, ReadIdleTimeout: 30 * time.Second, PingTimeout: 10 * time.Second}` and `http.Protocols` (e.g., enabling unencrypted HTTP/2 `h2c` strictly behind trusted L7 internal proxies).

### Coordinated Multi-Listener Shutdown (`errgroup.WithContext`)
Never use a bare `errgroup.Group` for multiple servers (if one fails to bind, peers hang forever) and never call `server.Close()` expecting graceful drain (`Close()` kills active connections immediately):

1. **Pre-bind** all `net.Listener`s (`(&net.ListenConfig{}).Listen(ctx, "tcp", addr)`) *before* launching goroutines so port conflicts fail fast.
2. Run HTTP, gRPC, and Watermill `Router`/`Forwarder` under `g, gCtx := errgroup.WithContext(rootCtx)`.
3. On `<-gCtx.Done()`:
   - Flip `/health/ready` to `503` and honor a configurable reverse-proxy/load-balancer pre-drain delay (`SHUTDOWN_PRE_DRAIN_DELAY`, e.g., `0s` single-node or `2–5s` behind an LB) before tearing down listeners.
   - Call `srv.Shutdown(shutdownCtx)` (with `srv.RegisterOnShutdown(...)` closing hijacked WebSocket/SSE hubs), `grpcServer.GracefulStop()` (with a timer fallback to `grpcServer.Stop()`), and `watermillRouter.Close()`.
   - Flush and close OTel `TracerProvider.Shutdown(flushCtx)`, gRPC `ClientConn`s, and DB pools only *after* servers stop serving.

---

## 3. Outbound HTTP Client & Connection Pooling

**Never use `http.DefaultClient` or bare `http.DefaultTransport` in production:**
- `http.DefaultClient` has **zero timeout** (one hung upstream leaks goroutines and file descriptors indefinitely).
- `http.DefaultTransport` hardcodes **`MaxIdleConnsPerHost: 2`**, causing massive TCP + TLS handshake churn whenever >2 goroutines call the same upstream concurrently.

Construct a shared, tuned `*http.Client` once in the composition root:

```go
func NewTunedHTTPClient(timeout time.Duration) *http.Client {
	// SAFETY: net/http guarantees http.DefaultTransport is *http.Transport at package init.
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.DialContext = (&net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
	}).DialContext
	base.MaxIdleConns = 256
	base.MaxIdleConnsPerHost = 64 // Fix stdlib default of 2!
	base.MaxConnsPerHost = 128
	base.IdleConnTimeout = 90 * time.Second
	base.TLSHandshakeTimeout = 5 * time.Second
	base.ResponseHeaderTimeout = 10 * time.Second
	base.ExpectContinueTimeout = 1 * time.Second
	base.ForceAttemptHTTP2 = true

	return &http.Client{
		Timeout:   timeout,
		Transport: otelhttp.NewTransport(base),
	}
}
```

**Always drain and close response bodies** so HTTP/1.1 keep-alive connections return to the pool:

```go
defer func() {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	_ = resp.Body.Close()
}()
```

---

## 4. High-Throughput, Resilient gRPC

### Client Rules
1. **Reuse one `grpc.NewClient` (`*grpc.ClientConn`) per target** across all requests (never dial per request).
2. **Always propagate `r.Context()` with a bounded RPC deadline**:
   - In Gin, passing `c` directly to `client.Call(c, req)` silently loses HTTP cancellation unless `r.ContextWithFallback = true` is set. Always extract `ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second); defer cancel()`.
3. **Never ship `insecure.NewCredentials()`** outside local dev or an explicit mTLS service mesh (use `credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS13})`).
4. **Configure client keepalive & L4 load-balancing hygiene**:
   - Set `keepalive.ClientParameters{Time: 30 * time.Second, Timeout: 10 * time.Second, PermitWithoutStream: false}`.
   - Behind L4 load balancers (TCP proxies, cloud NLBs, HAProxy TCP), a single HTTP/2 connection stays pinned to one backend instance indefinitely unless servers set `MaxConnectionAge` or clients use client-side DNS round-robin / xDS.

### Server Rules
1. Configure `keepalive.ServerParameters{MaxConnectionIdle: 5 * time.Minute, MaxConnectionAge: 15 * time.Minute, MaxConnectionAgeGrace: 30 * time.Second, Time: 30 * time.Second, Timeout: 10 * time.Second}` + `keepalive.EnforcementPolicy{MinTime: 10 * time.Second}`.
2. Bound payload and concurrency limits: `grpc.MaxRecvMsgSize(4 << 20)`, `grpc.MaxSendMsgSize(4 << 20)`, `grpc.MaxConcurrentStreams(250)`.
3. Attach `otelgrpc.NewServerHandler()` (stats handler), panic recovery interceptor, and `grpc_health_v1`. Gate `reflection.Register(s)` strictly to non-production builds.
4. Translate `status.Code(err)` cleanly at HTTP gateways (`codes.InvalidArgument` → `400`, `codes.Unauthenticated` → `401`, `codes.PermissionDenied` → `403`, `codes.NotFound` → `404`, `codes.AlreadyExists` → `409`, `codes.DeadlineExceeded` → `504`, `codes.Unavailable` → `503`) without leaking raw internal error strings.

---

## 5. Zero-Stall Streaming (Chunked, SSE & WebSockets)

### Protocol-Safe SSE & Chunked Streaming
1. **Never manually set `Transfer-Encoding: chunked` or `Connection: keep-alive`** — both are forbidden in HTTP/2 (RFC 9113 §8.2.2) and trigger `ERR_HTTP2_PROTOCOL_ERROR` behind HTTP/2 proxies and browsers. Let `net/http` handle framing; set only:
   - `Content-Type: text/event-stream`
   - `Cache-Control: no-cache, no-transform`
   - `X-Accel-Buffering: no` (disables Nginx proxy buffering)
2. **Use `http.NewResponseController(w)` (Go 1.20+)** instead of unchecked `w.(http.Flusher)`:
   - `rc := http.NewResponseController(w)` automatically unwraps middleware-wrapped `ResponseWriter`s (`Unwrap() http.ResponseWriter`) and supports per-chunk `rc.SetWriteDeadline(time.Now().Add(10 * time.Second))` + `rc.Flush()` without conflicting with a server-wide `WriteTimeout`.
3. **Cancel on `r.Context().Done()`** — never use deprecated `CloseNotifier` or spawn an extra goroutine per client just to detect disconnect.
4. **Emit SSE `id:` + support `Last-Event-ID` resume** and send periodic `: keepalive\n\n` heartbeats (every `15–30s`) to keep proxies/NAT tables alive.

### Non-Blocking Broadcast Fanout & Slow-Client Isolation
- **Never** use unbuffered per-client channels or blocking synchronous fanout loops (`dustin/go-broadcast` with unbuffered listeners stalls every writer whenever one client stalls).
- Give every subscriber a **bounded buffered channel** (e.g., `make(chan []byte, 32)`).
- **Pre-serialize** each broadcast event (JSON / SSE `id: ...\nevent: ...\ndata: ...\n\n`) **once** into immutable `[]byte` before fanning out to $N$ clients — never re-marshal inside each client's write loop.
- On a full subscriber buffer (`select { case ch <- frame: default: ... }`), enforce an explicit policy: drop + increment dropped-frame counter, or evict/disconnect the slow client.
- Guard room/topic registries with `sync.RWMutex` (or sharded locks) and **evict empty rooms** so arbitrary room IDs cannot leak goroutines and memory.

### WebSocket Production Baseline
- Enforce `conn.SetReadLimit(maxFrameBytes)` immediately after upgrade (prevents OOM from giant frames).
- Enforce `SetReadDeadline` refreshed inside `SetPongHandler`, driven by periodic `PingMessage` heartbeats, and set `SetWriteDeadline` before every write.
- Enforce **strictly one reader goroutine + one dedicated writer pump goroutine** per connection reading from a bounded send channel (concurrent writes on `gorilla/websocket.Conn` corrupt frames).
- Reuse write buffers via `websocket.Upgrader.WriteBufferPool = &sync.Pool{}` (or use `coder/websocket` for native `context.Context` ergonomics, or `gobwas/ws` + `gnet`/epoll for >50K mostly-idle connections).
- Always validate `CheckOrigin` with an explicit origin allowlist, and always render HTML via `html/template` (never `text/template` with `r.Host`).

---

## 6. Container-Safe Runtime, Allocation Hygiene & OTel

1. **Never hardcode `runtime.GOMAXPROCS(runtime.NumCPU())`**:
   - Under Linux cgroup CPU quotas (`systemd` `CPUQuota=`, microVMs, slices), `runtime.NumCPU()` returns the host core count rather than the assigned cgroup quota, causing severe CFS throttling and actively disabling Go 1.25+'s built-in cgroup-aware `GOMAXPROCS`.
2. **Never call `runtime.ReadMemStats` on a periodic timer or hot path**:
   - `runtime.ReadMemStats` triggers a **Stop-The-World (STW)** pause across all goroutines. Read memory/GC gauges lock-free via Go's stdlib **`runtime/metrics`** (`metrics.Read(...)`) instead.
3. **`sync.Pool` oversized-buffer protection**:
   - Always `buf.Reset()` before returning a `*bytes.Buffer` to a `sync.Pool`, and **discard buffers larger than a cap** (e.g., `if buf.Cap() <= 64<<10 { pool.Put(buf) }`) so a single large payload does not permanently bloat pooled heap memory.
4. **Production OpenTelemetry wiring**:
   - Set `otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))` — without this, cross-service trace propagation silently breaks.
   - Attach `Resource` (`service.name`, `service.version`), `BatchSpanProcessor` + OTLP exporter, `ParentBased(TraceIDRatioBased(rate))` sampling (never 100% `AlwaysSample` in high-QPS prod), route filters skipping `/health/*` and `/metrics`, outbound `otelhttp`/`otelgrpc`, and `defer tp.Shutdown(ctx)`.
