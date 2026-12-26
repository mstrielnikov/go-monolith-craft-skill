# Resilience, Metric Exporting & 12-Factor "Monolith 2.0" Portability

Standardized patterns for **circuit breakers**, **bulkheads**, **Prometheus + OpenTelemetry metric exporting**, and **12-Factor (`next`) binary-first portability** across single-node, edge/CDN, VPS/systemd, and hybrid distributed Go modular monoliths—with **zero Docker or Kubernetes assumptions**.

---

## 1. Circuit Breakers & Bulkheads

**KISS gate:** apply circuit breakers **only** to fallible external network dependencies (OIDC IdP, SMS/email provider, payment API, remote gRPC service)—never wrap local SQLite, embedded caches, or pure in-process calls. Circuit breakers stop cascading failures when an external downstream degrades or hangs.

### Outbound Adapters: Generic `github.com/sony/gobreaker/v2`
Use `gobreaker/v2` (`CircuitBreaker[T]` — 100% generic, zero `any` assertions, unlike v1):

```go
cb := gobreaker.NewCircuitBreaker[*http.Response](gobreaker.Settings{
	Name:        "sms-provider",
	MaxRequests: 3,                // Probe requests allowed in Half-Open state
	Interval:    60 * time.Second, // Cyclic window to clear Closed-state counts
	Timeout:     30 * time.Second, // Open duration before entering Half-Open
	ReadyToTrip: func(c gobreaker.Counts) bool {
		return c.Requests >= 10 && float64(c.TotalFailures)/float64(c.Requests) >= 0.5
	},
	IsSuccessful: func(err error) bool {
		// CRITICAL: NEVER trip on caller errors, domain validation, or caller cancellation!
		return err == nil || errors.Is(err, context.Canceled) || isClient4xxError(err)
	},
	OnStateChange: func(name string, from, to gobreaker.State) {
		slog.Warn("circuit breaker state changed",
			slog.String("breaker", name),
			slog.String("from", from.String()),
			slog.String("to", to.String()),
		)
		metrics.SetBreakerState(name, to) // Gauge: 0=closed, 1=half_open, 2=open
	},
})
```

### Mandatory Circuit Breaker & Bulkhead Rules
1. **One breaker per downstream dependency** — never share a single global breaker across unrelated providers (an SMS outage must never trip payment processing or OIDC).
2. **Strict `IsSuccessful` classification**: trip **only** on transport errors, upstream timeouts (`context.DeadlineExceeded`), `429` (if desired with backoff), and `5xx`. Never trip on `4xx` validation/auth errors, `ErrNotFound`, or `middleware.Permanent` errors.
3. **Never let `Retry` hammer an Open breaker**:
   - Place **`Timeout`** *inside* `CircuitBreaker` (bounds each attempt), and configure **`Retry`** *outside* `CircuitBreaker` with `ShouldRetry` returning `false` on `errors.Is(err, gobreaker.ErrOpenState)` / `gobreaker.ErrTooManyRequests`.
   - On Watermill consumers: attach `middleware.NewCircuitBreaker(...)` **per downstream handler** (not globally on the router), and when the breaker is open, route to **delayed requeueing** (`middleware.DelayOnError` / `components/requeuer`) rather than burning immediate in-process retries.
4. **Pair with Concurrency Bulkheads**: bound concurrent in-flight calls to each external upstream via `http.Transport.MaxConnsPerHost` or a small buffered semaphore (`chan struct{}` sized to upstream capacity) so a slow dependency cannot exhaust the caller's goroutines before the breaker trips.

---

## 2. Unified Metric Exporting & Modernized Telemetry (12-Factor `next` Triad)

**KISS gate:** start with structured `log/slog` JSON to `stdout` + a custom `prometheus.NewRegistry()` on `ADMIN_ADDR`; wire OTLP push/tracing only when a collector actually exists. Modernized 12-Factor (`next` branch) evolves Factor XI from plain-text `stdout` logs into a unified **Logs + Metrics + Traces** triad emitted natively without vendor lock-in.

### Architecture: Custom Registry + OTel Bridge + Isolated Admin Listener
1. **Never use global `prometheus.DefaultRegisterer`**: construct an explicit `reg := prometheus.NewRegistry()` in the composition root so parallel tests never collide on duplicate collector registration.
2. **Instrument once with OpenTelemetry Metrics (`go.opentelemetry.io/otel/sdk/metric`)** (or direct custom `prometheus.Registry` in ultra-minimal binaries):
   - Attach **Prometheus scrape exporter** (`go.opentelemetry.io/otel/exporters/prometheus` wired to `reg`) AND/OR **OTLP push exporter** (`otlpmetricgrpc` / `otlpmetrichttp`) purely via environment config—zero application code changes between pull and push topologies.
   - Register Go runtime metrics lock-free via `collectors.NewGoCollector(collectors.WithGoCollectorRuntimeMetrics(collectors.MetricsAll))` + `collectors.NewProcessCollector(...)` (never periodic `runtime.ReadMemStats`).
3. **Serve `/metrics` on a separate internal admin listener (`ADMIN_ADDR=127.0.0.1:9090`)**:
   - Bind `/metrics` (and optional `/debug/pprof` when enabled) to loopback or a private management interface—**never expose unauthenticated `/metrics` on the public API port**.
   - Run the admin `http.Server` under the same `errgroup.WithContext(ctx)` lifecycle as the main API server.

### Anti-Slop Metric Traps to Reject (Observed in Real Examples)
- **Never truncate latencies to `int` seconds** (e.g., `Inc(key, int(duration.Seconds()))` turns every sub-second request into `0`!). Always record **`float64` seconds into a Histogram** with explicit sub-second buckets (`0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10`).
- **Never roll a global `sync.RWMutex` map counter/sum** on the HTTP hot path (creates mutex contention and lacks percentile buckets). Use lock-free Prometheus/OTel histograms and counters.
- **Strict Low-Cardinality Label Law**:
  - **Allowed labels**: `method`, **route template** (`/api/v1/parcels/{id}`, falling back to `"unmatched"` for 404s), `status_class` (`2xx`/`4xx`/`5xx`) or bounded status code, `handler_name`, `dependency`, `outcome` (`ok`/`error`).
  - **STRICTLY BANNED labels**: raw `r.URL.Path`, UUIDs, `user_id`, `parcel_id`, emails, client IPs, or raw error messages (causes unbounded time-series cardinality OOM).

### Minimum Production Metric Set
| Subsystem | Required Metrics |
|---|---|
| **HTTP / gRPC** | `requests_total`, `request_duration_seconds` (histogram), `requests_in_flight` (gauge) |
| **CQRS Handlers** | `cqrs_handler_duration_seconds` (histogram by `kind=command\|query`, `name`, `outcome`) |
| **Watermill EDA** | `metrics.NewPrometheusMetricsBuilder(reg, svc, "watermill").AddPrometheusRouterMetrics(router)` (`publish_time_seconds`, `subscriber_messages_received_total`, `handler_execution_time_seconds`) |
| **Persistence** | Postgres `pgxpool.Stat` (`acquired_conns`, `idle_conns`, `max_conns`, `empty_acquire_count`); SQLite writer lock-wait duration & reader pool usage |
| **Caching & Resilience** | `otter/v2` hits/misses/evictions; circuit breaker `state` gauge & `rejected_total`; rate-limiter `throttled_total` |
| **Runtime & Shutdown** | Lock-free `runtime/metrics` Go collector; call `meterProvider.Shutdown(flushCtx)` and `tracerProvider.Shutdown(flushCtx)` after servers drain |

---

## 3. 12-Factor (`next`) Standards for Binary-First "Monolith 2.0"

Optimize every Go backend to ship as a **single, portable, zero-CGO static binary (`CGO_ENABLED=0`)** that runs anywhere (bare metal, VPS + `systemd`, macOS/BSD, edge VMs, behind any reverse proxy/CDN, or scaled across multiple nodes)—with **no Docker or Kubernetes dependency**.

| 12-Factor (`next`) Principle | Binary-First "Monolith 2.0" Implementation Standard |
|---|---|
| **I & II. Codebase & Explicit Dependencies** | Single repo (`go.mod`/`go.work`), pinned `go.sum`, `CGO_ENABLED=0` static binary embedding all `.sql` migrations, OpenAPI specs, and templates via `//go:embed`. Zero external runtime interpreter or container layer needed to run. |
| **III. Config & Secrets** | Zero config hardcoded in the binary. Declarative `caarlos0/env/v11` + CLI flags + optional local `.env` + **file-backed secrets (`*_FILE`, e.g., systemd `LoadCredential` / OS keychain / OIDC workload identity)** + fail-fast `cfg.Validate()` before binding ports. |
| **IV. Backing Services as Swappable Ports** | Every backing dependency sits behind a narrow Go interface so the **exact same binary** runs in **Embedded Zero-Dep Mode** (SQLite `ncruces/go-sqlite3` + `otter/v2` + Watermill SQLite/GoChannel + River SQLite) OR switches via config to **Distributed/Hybrid Mode** (Postgres `pgx/v5` + NATS/Kafka + Redis/Watermill invalidation) with zero domain changes. |
| **V & XII. Build/Release/Run & Admin Processes** | One release binary exposes explicit subcommands: `app serve`, `app migrate`, `app healthcheck`, `app dlq-requeue`. Migrations and operational admin tasks run from the **same compiled artifact and config**—no ad-hoc scripts or separate migration containers. |
| **VI & VIII. Stateless Processes & Role Concurrency** | Request handlers stay stateless (auth ceremonies & sessions live in DB; caches are strictly ephemeral/reconstructible). Support `--mode=all` (default single-binary API + embedded workers) and `--mode=api` / `--mode=worker` to split HTTP ingress from background event/job processing horizontally without rewriting code. |
| **VII. Port Binding & Edge / CDN Friendliness** | Bind explicit listeners (`HTTP_ADDR`, `GRPC_ADDR`, `ADMIN_ADDR=127.0.0.1:9090`). Support direct TLS 1.3 / ACME *or* TLS-terminating reverse proxies/CDNs via explicit `TrustedProxies` CIDRs, `ETag` + `Cache-Control` (`stale-while-revalidate`) + `Vary` headers, and `http.Protocols` (HTTP/2 + optional `h2c`). |
| **IX. Disposability & Crash-Safe Shutdown** | Sub-second startup (<100ms). On `SIGINT`/`SIGTERM` (`signal.NotifyContext`), flip `/health/ready` → `503`, wait a configurable reverse-proxy/LB pre-drain window (`SHUTDOWN_PRE_DRAIN_DELAY`, e.g. `0s` single-node / `2–5s` behind LB), then drain in strict order: `Inbound HTTP/gRPC/Watermill → Forwarders/Caches → DB Pools & OTel Flush`. Crash-safe `SIGKILL` survival via SQLite WAL + `BEGIN IMMEDIATE`, Postgres `pgx.Tx`, Watermill Transactional Outbox, and `auth_ceremonies`. |
| **X. Dev / Prod Parity Without Containers** | Running `./app serve` locally with embedded SQLite + `otter/v2` + Watermill SQLite executes the **same production binary, middleware, auth Type-State, outbox, and metrics pipeline**—zero container stack required for fast local iteration. |
| **XI. Telemetry Triad (Logs + Metrics + Traces)** | Structured JSON `log/slog` to `stdout` (let OS supervisor/`systemd`/journald/agent handle shipping & rotation—never build log-file rotators inside the app), OTel/Prometheus metrics on `ADMIN_ADDR`, and W3C `TraceContext` propagation across HTTP, gRPC, and Watermill headers. |
