# go-monolith-craft

An opinionated, **binary-first ("Monolith 2.0") Go backend engineering skill** and vendored 20-rule `go/analysis` static analyzer (`antislop-go`) for coding agents.

Enforces idiomatic Clean/Hexagonal MVC layering, tactical DDD, lightweight CQRS, standardized Watermill event-driven contracts, zero-reflection persistence (SQLite, PostgreSQL, MongoDB), framework-agnostic network performance & edge security, resilience/observability, 12-Factor (`next`) portability, and minimal-diff KISS discipline—with **zero Docker or Kubernetes assumptions**.

---

## Quick Start: Loading the Skill

### Antigravity (Workspace or Global)
Copy or symlink this directory into your project's `.agents/skills/` (shared with your team via VCS) or into your global config:

```bash
# Project-scoped (recommended)
mkdir -p .agents/skills
cp -R path/to/go-monolith-craft .agents/skills/go-monolith-craft

# Or machine-global
mkdir -p ~/.gemini/config/skills
cp -R path/to/go-monolith-craft ~/.gemini/config/skills/go-monolith-craft
```

Antigravity discovers [`SKILL.md`](./SKILL.md) automatically via progressive disclosure and loads targeted guides from [`references/`](./references/) only when relevant to the active task.

### Other Skill-Capable Coding Agents (Claude Code, Codex, OpenCode, Cursor, Windsurf)
- **Skill directory hosts**: copy this folder into `.claude/skills/`, `.codex/skills/`, or your agent's configured `skills/` directory, or install via `npx skills add mstrielnikov/go-monolith-craft-skill`.
- **Rule-file hosts (`AGENTS.md` / `GEMINI.md`)**: reference [`SKILL.md`](./SKILL.md) from your repository's root `AGENTS.md` and point to [`references/`](./references/) for on-demand deep dives.

### Vendoring `antislop-go` & `.golangci.yml` into a Target Go Repository
Run the bundled installer from the root of any Go project (defaults to `tools/antislop-go/`, refuses to overwrite existing local policy, and records provenance in `UPSTREAM.md`):

```bash
bash <skill-directory>/scripts/install-antislop.sh
```

Verify the vendored analyzer and run it against your Go module:

```bash
# 1. Verify analyzer tests
(cd tools/antislop-go && go test -race ./...)

# 2. Build once and run natively via Go's incremental vettool
(cd tools/antislop-go && go build -o ../../bin/antislop ./cmd/antislop)
go vet -vettool=./bin/antislop ./...

# Optional: run a single rule group directly (all | generic | architecture | netsec)
./bin/antislop -group=netsec ./...
```

---

## Target Project Pattern Enforced

The skill standardizes a **single-artifact `CGO_ENABLED=0` modular monolith ("Monolith 2.0")** portable across bare metal, VPS/`systemd`, edge/CDN, and hybrid distributed deployments.

### 1. Minimal-Diff KISS & Hard Guardrails
- **Preserve existing structure** when iterating on an existing codebase; never trigger unrequested rewrites or speculative abstractions.
- **Stop at the first working rung**: avoid unnecessary code → reuse codebase helpers → use Go stdlib / native SQL → reuse `go.mod` deps → smallest readable complete diff + one focused test per risky path.
- **Hard Guardrails are never cut**: trust-boundary validation, data-loss & concurrency safety, outdated/banned APIs, and `antislop-go` evidence checks.
- Mark deliberate KISS trade-offs inline with `// shortcut: <limit>, <when to upgrade>` alongside `// SAFETY: <checked invariant>`.

### 2. Pragmatic Clean / Hexagonal MVC + Tactical DDD + Lightweight CQRS
- **CRUD-first threshold**: flat bounded-context packages for simple CRUD/proxies; full hexagonal layering only when real business invariants earn it:
  ```text
  cmd/<service>/main.go                # Single-binary subcommands: serve | migrate | healthcheck
  internal/
    common/                            # Cross-context infra only (errors, decorator, server, events, logs)
    <context>/                         # Isolated bounded context (never imports sibling contexts)
      domain/<aggregate>/              # Pure Model (stdlib only): aggregates, struct-enums, factories, repo contracts
      app/                             # Use Cases / CQRS: app.go, command/, query/
      ports/                           # Driving Controllers & Consumers: http/, grpc/, events/
      adapters/                        # Driven Adapters: sqlite/, postgres/, mongo/, memory/, grpcclient/, pubsub/
      service/                         # Composition root (NewApplication, NewComponentTestApplication) + component tests
  ```
- **Tactical DDD**: unexported aggregate fields, validate-before-mutate, closed struct-enum value objects, factories vs. `Unmarshal*FromDatabase`, transactional repository `Update*` callbacks, anti-IDOR repositories, `SlugError`/`ErrorType` transport isolation, and generic `CommandHandler[C]` / `QueryHandler[Q, R]` decorators.
- **Bootstrap**: declarative env config (`caarlos0/env/v11`) + optional Functional Options (`Option`) when 4+ or swappable deps exist, ordered reverse-dependency graceful shutdown (`Readiness 503 + pre-drain → Inbound drain → Caches/Forwarders → DB & OTel flush`).

### 3. Standardized Event-Driven Architecture (Watermill) & Right-Sized Durability
- Broker-agnostic `message.Publisher`/`Subscriber`/`Router`, context-preserving `message.NewMessageWithContext`, modern `*WithConfig` CQRS buses/processors, and `EventGroupProcessor` for ordered aggregate streams.
- Canonical router middleware order: `CorrelationID` → Metrics (custom `prometheus.NewRegistry()`) → `PoisonQueue` → `Retry` (`ResetContextOnRetry: true`, skipping `gobreaker.ErrOpenState`) → per-handler `CircuitBreaker` → `Timeout` → `Recoverer` → distributed `Deduplicator`.
- **Transactional Outbox** via `components/forwarder` (or `riverqueue/river` `InsertTx`) for crash-safe DB + event/notification delivery, plus non-blocking delayed requeueing (`DelayOnError` + `components/requeuer`).
- **Crash-durable `auth_ceremonies` + compile-time Go Type-State** (`OIDCChallenge → PrimaryVerified → MFAChallenge → AuthenticatedSession → StepUpVerified`) with atomic DB consume-once anti-replay.

### 4. Restricted Zero-Reflection Persistence (Priority Order)
1. **SQLite**: **Choice #1** `github.com/ncruces/go-sqlite3` (`wasm2go` pure Go, zero CGO, zero `database/sql`) with full WAL/PRAGMA/split-pool (`writer=1` + `BEGIN IMMEDIATE`, `reader=2..8`) baseline; **Choice #2** CGO `github.com/mattn/go-sqlite3` + `github.com/jacob2161/sqlitebp` isolated in `*_sqlite_cgo.go` only when hitting documented `wasm2go` limits; **PocketBase** allowed for Tier-0 CRUD/BaaS.
2. **PostgreSQL**: **Choice #1** native `github.com/jackc/pgx/v5/pgxpool` + 4-method `DBTX` interface + explicit zero-reflection `pgx.CollectRows` scanners + `AfterConnect` codecs + `statement_timeout`/`lock_timeout`/`idle_in_transaction_session_timeout` + `verify-full` TLS + PgBouncer-safe `QueryExecModeCacheDescribe`; **Choice #2** `pgx/v5/stdlib` (`stdlib.OpenDBFromPool`) isolated in `*_bridge.go` for `*sql.DB`-only libraries.
3. **MongoDB**: official `go.mongodb.org/mongo-driver/v2` + private persistence structs + custom BSON codecs + `bson.D` filters (zero `bson.M`).
- **Strictly banned** (enforced in [`templates/.golangci.yml`](./templates/.golangci.yml)): ORMs (`gorm`, `ent`, `bun`, `go-pg`, `xorm`), reflection mappers (`sqlx`, `scany`, `pgx.RowToStructByName*`), legacy `lib/pq`, runtime `AutoMigrate`, and default `sqlc` codegen bloat. Pure embedded `.sql` migrations only.

### 5. Framework-Agnostic Network Performance, Edge Security, Resilience & Observability
- Pure Go policy/crypto/SSRF/rate-limit cores adaptable across `net/http` (`ServeMux`, `chi`, `httprouter`, `gin`), `fiber` (`fasthttp`), `gnet` (event-loop reactor), and `gRPC`.
- Explicit `http.Server` timeouts, cloned/tuned `*http.Transport` (`MaxIdleConnsPerHost` raised from default 2), `http.NewResponseController` streaming without HTTP/2-breaking headers, `runtime/metrics` over STW `runtime.ReadMemStats`, and container/cgroup-safe `GOMAXPROCS`.
- Hardened OIDC (PKCE S256 + cookie-bound `state`/`nonce`), `__Host-` cookies, strict CSP/Host/CORS, post-DNS `net.Dialer.Control` SSRF-safe forward/`CONNECT` & `httputil.ReverseProxy.Rewrite` reverse proxies, `MaxBytesReader` uploads, and non-blocking `429` rate limiting.
- Embedded `otter/v2` + `NoOpCache` read-model and HTTP response caching (`ETag`/304, `context.WithoutCancel` singleflight, private-key scoping).
- Per-downstream `gobreaker/v2` circuit breakers + bulkheads, non-global `prometheus.NewRegistry()` / OTel histograms on an isolated `ADMIN_ADDR`, strict low-cardinality route labels, and 12-Factor (`next`) telemetry & multi-mode binary subcommands.

### 6. Automated Static Enforcement (`antislop-go`, 20 Analyzers)
| Group (`-group=`) | Rules Enforced |
|---|---|
| `generic` (9) | `no_any_contract`, `no_unsafe_map_bag`, `no_widen_then_assert`, `require_safety_comment`, `no_reflect_dispatch`, `no_mock_framework`, `no_slop_symbol_names`, `no_bare_error_compare`, `no_ignored_rows_err` |
| `architecture` (5) | `no_layer_violation`, `no_adapter_ctor_outside_composition`, `no_context_in_struct`, `no_http_status_in_inner_layer`, `no_deprecated_watermill` |
| `netsec` (6) | `no_unbounded_http_server`, `no_default_http_client`, `no_insecure_grpc`, `no_runtime_perf_footgun`, `no_insecure_tls_or_cors`, `no_raw_error_response` |

---

## Repository Structure

```text
.
├── SKILL.md                              # Primary agent runbook (progressive disclosure entry point)
├── README.md                             # Usage, loading instructions, patterns, and attributions
├── references/
│   ├── architecture-mvc-clean.md         # Clean/Hexagonal MVC, Functional Options, env config, shutdown
│   ├── persistence-db-standards.md       # Restricted SQLite, PostgreSQL, MongoDB, and .sql migration rules
│   ├── ddd-tactical-go.md                # Tactical DDD aggregates, VOs, Update* tx callbacks, CQRS, SlugError
│   ├── eda-watermill-contracts.md        # Watermill Pub/Sub, middleware order, CQRS, Outbox, delayed requeue
│   ├── network-performance-go.md         # Engine matrix, http.Server/Transport pooling, gRPC, SSE/WS, runtime/metrics
│   ├── security-auth-proxy-go.md         # OIDC/PKCE, cookies, CSP/CORS, SSRF-safe proxies, body caps, rate limits
│   ├── caching-auth-durable-go.md        # Embedded otter/v2 caching, Auth Type-State, River/Outbox/DBOS durability
│   ├── resilience-observability-go.md    # gobreaker/v2 circuit breakers, Prometheus/OTel exporting, 12-Factor next
│   ├── anti-slop-go-rules.md             # 20-rule Go anti-slop violation & fix catalog
│   └── testing-pyramid-go.md             # Parallel -race tests, faithful fakes, contract & GoChannel tests
├── templates/
│   └── .golangci.yml                     # Companion golangci-lint v2 config (depguard, forbidigo, gofumpt, etc.)
├── scripts/
│   └── install-antislop.sh               # Safe vendoring script with overwrite protection and provenance recording
└── assets/
    └── antislop-go/                      # Self-contained, analysistest-verified Go multichecker (20 analyzers)
```

---

## Inspiration & Reference Material

Patterns, trade-offs, and static guardrails in this skill were synthesized from the following open-source projects, standards, and **from production Go backend engineering experience**:

- **[ThreeDotsLabs/wild-workouts-go-ddd-example](https://github.com/ThreeDotsLabs/wild-workouts-go-ddd-example)** — Tactical DDD Lite in Go, Clean/Hexagonal layering, closed struct-enums, `Unmarshal*FromDatabase`, transactional repository `Update*` callbacks, generic CQRS decorators, `SlugError`, repository contract tests, and the CRUD-first threshold.
- **[ThreeDotsLabs/watermill](https://github.com/ThreeDotsLabs/watermill)** — Broker-agnostic Pub/Sub contracts, composable router middleware pipelines, typed CQRS buses/processors/`EventGroupProcessor`, Transactional Outbox (`forwarder`), delayed requeueing, Prometheus metrics builder, and `GoChannel`/`pubsub/tests` testing patterns.
- **Go Clean Architecture (`go-clean-architecture`)** — Classic 4-ring Clean Architecture MVC mapping, explicit SQL without ORMs, snapshot in-memory Unit of Work, request-scoped structured logging, audit hooks, and real-world boundary-leak hardening lessons.
- **[gin-gonic/examples](https://github.com/gin-gonic/examples)** — Reference patterns (and production security/performance hardening lessons) across OIDC, cookies, CORS, security headers, forward/reverse proxies, `MaxBytesReader`, rate limiting, gRPC, HTTP/2, TLS, SSE, WebSockets, OTel, and graceful shutdown.
- **[dmmulroy/anti-slop](https://github.com/dmmulroy/anti-slop)** — Vendored static-analyzer ownership model, low-evidence/low-signal rejection rules, mandatory `SAFETY:` invariant justifications, and generic vs. architecture rule-group separation.
- **[DietrichGebert/ponytail](https://github.com/DietrichGebert/ponytail)** — Minimal-diff KISS engineering discipline, 6-rung reuse ladder, `shortcut:` debt markers, and high-signal focused testing without cutting security or data-loss guardrails.
- **[jacob2161/sqlitebp](https://github.com/jacob2161/sqlitebp)** — Production SQLite PRAGMA baseline (`WAL`, `synchronous=NORMAL`, `foreign_keys=ON`, `busy_timeout`, `temp_store=MEMORY`, `PRAGMA optimize`) and split single-writer / read-only pool topology.
- **[twelve-factor/twelve-factor (`next`)](https://github.com/twelve-factor/twelve-factor/tree/next/content)** — Modernized Twelve-Factor principles for portable, single-binary services (unified Logs + Metrics + Traces telemetry triad, config/secret separation, swappable backing services, single-binary admin subcommands, and crash-safe disposability).
- **Production Go engineering experience** — Hard-won lessons on eliminating raw SQL/driver error leaks in HTTP responses, boundary validation & `NaN`/`Inf` safety, optional Null-Object embedded caching (`NoOpCache` + `otter/v2`), declarative env config + Functional Options, ordered connection-draining shutdown, spatial/stateful domain design, and zero-reflection persistence boundaries.
