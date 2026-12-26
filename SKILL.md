---
name: go-monolith-craft
description: >-
  Architect, build, refactor, harden, and audit idiomatic Go backend services
  as portable, binary-first modular monoliths ("Monolith 2.0") combining
  Clean/Hexagonal MVC layering, tactical Domain-Driven Design (DDD), CQRS,
  standardized Watermill event-driven flows and Pub/Sub contracts,
  zero-reflection SQLite/PostgreSQL/MongoDB persistence, embedded caching,
  auth Type-State & durable execution, circuit breakers, OTel/Prometheus
  metric exporting, 12-Factor (next) portability, framework-agnostic network
  performance/security (net/http, chi, httprouter, gin, fiber, gnet, gRPC),
  and strict Go anti-slop static rules. Use when designing or implementing Go
  backends, bounded contexts, HTTP/gRPC/proxy servers, OIDC/MFA auth flows,
  Watermill message routers, transactional outbox pipelines, or installing and
  enforcing Go anti-slop lint rules.
---

# Go Backend Architecture: Clean MVC + Tactical DDD + Watermill EDA + Anti-Slop

Build **binary-first, run-anywhere Go backend services ("Monolith 2.0")**—compact, single-artifact `CGO_ENABLED=0` executables portable across bare metal, VPS/`systemd`, edge/CDN, and hybrid distributed deployments (zero Docker or Kubernetes assumptions). This skill fuses six complementary disciplines:

1. **Pragmatic Clean / Hexagonal MVC** — strict inward dependency flow, explicit MVC-to-Hexagonal mapping, and a CRUD-first threshold so simple services stay simple.
2. **Tactical DDD + Lightweight CQRS** — unexported aggregate state, closed struct-enum value objects, factories + dedicated DB rehydration, transactional repository `Update*` callbacks, generic `CommandHandler`/`QueryHandler` decorators, and `SlugError` classification.
3. **Standardized Event-Driven Flows & Pub/Sub Contracts (Watermill)** — broker-agnostic `Publisher`/`Subscriber`/`Router`, canonical reliability middleware ordering, typed CQRS buses/processors/`EventGroupProcessor`, Transactional Outbox via `forwarder`, delayed requeueing, and at-least-once idempotency.
4. **Framework-Agnostic Network Performance & Edge Security** — pure policy/crypto/SSRF/rate-limit cores adaptable across `net/http`, `chi`, `httprouter`, `gin`, `fiber`, `gnet`, and `gRPC`; hardened timeouts, tuned `http.Transport` pooling, OIDC/PKCE/Type-State/cookie discipline, SSRF-safe forward/reverse proxies, zero-stall SSE/WebSocket fanout, and embedded `otter/v2` caching.
5. **Resilience, Unified Telemetry & 12-Factor (`next`) Portability** — per-downstream `gobreaker/v2` circuit breakers & bulkheads, custom-registry Prometheus + OTel metric exporting on an isolated admin port, strict low-cardinality labels, and multi-mode single-binary subcommands (`serve`, `migrate`, `healthcheck`).
6. **Strict Go Anti-Slop Discipline** — zero low-evidence types (`any`, `map[string]any`), zero reflection/mocking shortcuts, mandatory `// SAFETY:` invariants, explicit error matching (`errors.Is`/`errors.As`), and automated enforcement via a vendored 20-rule `go/analysis` linter (`antislop-go`) + `.golangci.yml`.

---

## Core Operating Principle: Minimal-Diff KISS + Hard Guardrails (Ponytail Discipline)

Solve the whole problem with the **least new code**. Maximize value per iteration without meaningless rewrites—while **never** compromising security, data-loss prevention, or outdated-API guardrails.

### Before Writing Any Code
1. Read the touched code end-to-end: callers, callees, tests, fixtures, config, and exports.
2. **Preserve existing structure on existing repos**: keep the repo's layout, router (`chi`/`gin`/`httprouter`/`fiber`/`gnet`), and conventions. Only refactor layers when the user asks OR to eliminate a concrete security, data-loss, concurrency, or deprecated-API defect.
3. **Bug fixes**: grep every caller of the function you touch and fix the root cause once in shared code.
4. **Stop at the first rung of the KISS ladder that fully works**:
   1. *Does it need to exist?* Skip speculative interfaces, options, caches, brokers, and config nobody asked for.
   2. *Already in this codebase?* Reuse existing helpers, error types, and middleware.
   3. *Go stdlib / native SQL?* Prefer `net/http`, `log/slog`, `errors`, `context`, `runtime/metrics`, and SQL constraints over new dependencies.
   4. *Already in `go.mod`?* Never pull a new dependency for a few lines of Go.
   5. *One clear line?* Prefer the shortest readable working diff (deletion beats addition).
   6. *Otherwise*: write the minimum complete code + **one focused test** for any non-trivial logic (branches, loops, parsers, money, auth, data writes, bug fixes).

### Two-Bucket Rule: Hard Guardrails vs. Earned-by-Need Architecture
- **Hard Guardrails (NEVER cut; ALWAYS fix on touched or audited paths)**:
  - Trust-boundary validation (`MaxBytesReader`, coordinate/input bounds, explicit `TrustedProxies`, post-DNS SSRF dialer, PKCE + cookie-bound OIDC `state`/`nonce`, atomic consume-once auth).
  - Data-loss & concurrency safety (`defer tx.Rollback`, `rows.Err()`/`cursor.Err()`, `errors.Is`/`errors.As`, SQLite WAL + `BEGIN IMMEDIATE` + single writer, non-blocking `429` rate limits, no raw `err.Error()` in 5xx responses).
  - Outdated/banned APIs & anti-slop evidence (`antislop-go` 20 rules, no ORMs/`sqlx`/`lib/pq`/mocking frameworks/`runtime.ReadMemStats`/`GOMAXPROCS(NumCPU())`).
- **Earned-by-Need Capabilities (ONLY add when real invariants, load, or failure modes justify them)**:
  - Full Clean/Hexagonal DDD + CQRS layers, Functional Options (`Option`), `otter/v2` caching, Watermill EDA / Outbox / River / DBOS, `gobreaker/v2` circuit breakers, OTel collectors, or `fiber`/`gnet` transport engines.
  - Mark deliberate KISS trade-offs inline with `// shortcut: <limit>, <when to upgrade>` (alongside `// SAFETY: <checked invariant>`).
  - End task reports with one line stating anything **not checked/skipped** and any remaining risk or `shortcut:` limit.

---

## Quick Decision Workflow

Follow this path when scaffolding a new service or when a refactor is genuinely earned:

### Step 1: Choose Complexity Tier (CRUD-First Threshold)
- **Simple CRUD / thin proxy / zero complex invariants** (analogous to `users`): use a flat bounded-context package (`main.go`, `http.go`, `grpc.go`, `sqlite.go`/`postgres.go`). Do **not** invent empty `domain`/`usecase` ceremony when there are no business invariants.
- **Rich business rules, state transitions, multi-step workflows, or event orchestration** (analogous to `trainer`, `trainings`, or order/billing contexts): use the full **Clean/Hexagonal MVC + DDD + CQRS + EDA** layout below.

### Step 2: Scaffold & Enforce Layer Boundaries (For Rich Contexts)
Use the canonical bounded-context layout (detailed in [Architecture: Clean/Hexagonal MVC](./references/architecture-mvc-clean.md)):

```text
cmd/<service>/main.go                # Bootstrap, config, signal.NotifyContext, graceful shutdown
internal/
  common/                            # Cross-context infrastructure only (errors, decorator, server, watermill wiring, logs)
  <context>/                         # Bounded context (NEVER imports another <context> directly)
    domain/<aggregate>/              # Model: aggregates, value objects, factories, domain errors, repository contracts (stdlib only)
    app/                             # Use Cases / CQRS: app.go, command/, query/ (depends only on domain + narrow ports)
    ports/                           # Controllers & Views + Inbound Event Consumers: http/, grpc/, events/
    adapters/                        # Driven Adapters: sqlite/, postgres/, mongo/, memory/, grpcclient/, pubsub/
    service/                         # Composition root (NewApplication, NewComponentTestApplication) + black-box component tests
```

**Non-negotiable import barriers:**
- `domain/` imports **stdlib only** (optional exception: domain error classification interface). Never `net/http`, SQL drivers, HTTP frameworks, gRPC, or Watermill broker packages.
- `app/` imports `domain/` + narrow consumer-side port interfaces + generic CQRS decorators. Never `ports/`, `adapters/`, `net/http`, HTTP status codes, or DB drivers.
- `ports/` imports `app/` and `domain/` (to construct value objects/commands and map responses). Never `adapters/` or `infrastructure/`.
- `adapters/` implements interfaces declared in `domain/` and `app/`. Concrete adapter constructors (`adapters.New*`) are called **only** in `service/` or `cmd/` (and tests).

### Step 3: Implement Domain, Application, and Event Flows
Read the targeted reference before authoring each layer:

| Task | Reference Guide |
|---|---|
| Layer layout, MVC mapping, functional options (`Option`), declarative env config, optional `NoOpCache` decorator, ordered graceful shutdown | [references/architecture-mvc-clean.md](./references/architecture-mvc-clean.md) |
| Restricted DB standards: SQLite (#1 `ncruces/go-sqlite3`, #2 CGO `mattn/go-sqlite3` + `sqlitebp`, PocketBase Tier-0), PostgreSQL (#1 `pgx/v5/pgxpool` + `DBTX` + explicit scanners, #2 `pgx/v5/stdlib` bridge only, `lib/pq` banned), MongoDB (`mongo-driver/v2`), pure `.sql` migrations | [references/persistence-db-standards.md](./references/persistence-db-standards.md) |
| Aggregates, struct-enums, factories, DB rehydration, `Update*` tx callbacks, `SlugError`, CQRS decorators, geo parcel-delivery blueprint | [references/ddd-tactical-go.md](./references/ddd-tactical-go.md) |
| Watermill Pub/Sub contracts, middleware order, CQRS buses/processors, topic/envelope standards, Transactional Outbox (`forwarder`), delayed requeueing | [references/eda-watermill-contracts.md](./references/eda-watermill-contracts.md) |
| Engine choice (`net/http`/`chi`/`httprouter`/`gin`/`fiber`/`gnet`), `http.Server`/`http.Transport` pooling, gRPC keepalive/deadlines, SSE/WebSocket fanout, `runtime/metrics` | [references/network-performance-go.md](./references/network-performance-go.md) |
| OIDC/PKCE, `__Host-` cookies, strict CSP/Host/CORS, SSRF-safe forward/`CONNECT` & `Rewrite` reverse proxies, upload caps, non-blocking rate limiting | [references/security-auth-proxy-go.md](./references/security-auth-proxy-go.md) |
| Embedded caching (`otter/v2` + `NoOpCache` + `singleflight` + `ETag`/304), Auth Type-State (`OIDC`/`MFA`/`StepUp`), and right-sized durable execution (Watermill Outbox, `riverqueue/river`, crash-durable `auth_ceremonies`, `dbos-transact-golang`) | [references/caching-auth-durable-go.md](./references/caching-auth-durable-go.md) |
| Circuit breakers (`gobreaker/v2` + Watermill), bulkheads, Prometheus/OTel metric exporting (isolated admin port, low-cardinality labels), and 12-Factor (`next`) binary-first "Monolith 2.0" portability | [references/resilience-observability-go.md](./references/resilience-observability-go.md) |
| Strict Go Anti-Slop coding standards, 20-rule violation/fix catalog, and linter enforcement | [references/anti-slop-go-rules.md](./references/anti-slop-go-rules.md) |
| Unit tests, faithful fakes, repository contract suites, Watermill `GoChannel` tests, component tests | [references/testing-pyramid-go.md](./references/testing-pyramid-go.md) |

---

## Vendored Anti-Slop Linter & Tooling Setup

This skill ships with a self-contained, vendorable `go/analysis` static analyzer ([`assets/antislop-go/`](./assets/antislop-go/)) and a companion [`templates/.golangci.yml`](./templates/.golangci.yml), following the vendored-ownership model of `anti-slop`.

### Fresh Install into a Target Go Repository

1. Run the vendoring script from the target repository root (defaults to `tools/antislop-go` and refuses to overwrite an existing installation):

   ```bash
   bash <skill-directory>/scripts/install-antislop.sh
   ```

   Pass a custom destination path as the first argument if the repository has an existing tooling directory (e.g., `bash <skill-directory>/scripts/install-antislop.sh internal/tools/antislop-go`).

2. Copy or merge [`templates/.golangci.yml`](./templates/.golangci.yml) into the repository root, updating `depguard` module-prefix rules to match the target `go.mod` module path.

3. Verify the vendored analyzer's own test suite passes before running it on application code:

   ```bash
   (cd tools/antislop-go && go test -race ./...)
   ```

4. Build the vendored analyzer once and run it via Go's native `-vettool` (fastest, incremental cache-aware) or directly:

   ```bash
   (cd tools/antislop-go && go build -o ../../bin/antislop ./cmd/antislop)
   go vet -vettool=./bin/antislop ./...
   # or run directly with rule-group selection (-group=all|generic|architecture|netsec):
   ./bin/antislop -group=all ./...
   ```

5. Do **not** suppress rules, weaken severities, or add empty `// SAFETY:` comments to silence findings. Fix violations at the boundary or refactor the dependency seam.

---

## Pre-Completion Verification Checklist

Before declaring any Go backend feature or refactor complete, verify every check passes:

1. **Formatting & static analysis:**
   ```bash
   gofmt -l .
   go vet ./...
   ```
2. **Anti-slop analyzer & linter:**
   ```bash
   go vet -vettool=./bin/antislop ./...
   golangci-lint run ./...   # if installed
   ```
3. **Race-detected parallel test suite:**
   ```bash
   go test -race -count=1 ./...
   ```
4. **Minimal-diff, security, reliability & applicable architecture check:**
   - **Minimal complete diff**: touched callers/tests/fixtures updated, no unrequested rewrites or speculative abstractions, risky new logic has at least one focused failing-if-broken test, and any deliberate limit has `// shortcut: <limit>, <when to upgrade>`.
   - **Always enforced (Hard Guardrails)**: explicit `http.Server` timeouts (`ReadHeaderTimeout`/`ReadTimeout`/`IdleTimeout`), tuned `*http.Client`/`*http.Transport`, `errors.Is`/`errors.As`, `rows.Err()`/`cursor.Err()`, `defer tx.Rollback`, no raw `err.Error()` in 5xx HTTP responses, approved native persistence (no ORMs/`sqlx`/`lib/pq`/mock frameworks).
   - **When using DDD / EDA**: invariants validated *before* mutation inside transactional `Update*` callbacks; DB-coupled events use a Transactional Outbox (`forwarder` or River `InsertTx`); event handlers are idempotent behind the canonical Watermill middleware chain.
   - **When using Auth / Proxies / External Downstreams / Metrics**: OIDC uses PKCE + cookie-bound `state`/`nonce` + atomic consume-once + `__Host-` cookies; proxies use post-DNS `net.Dialer.Control` SSRF filtering & `ReverseProxy.Rewrite`; rate limiters fail fast (`429` + `Retry-After`) with explicit `TrustedProxies`; external network calls have per-downstream `gobreaker/v2` + bulkheads; metrics use custom `prometheus.NewRegistry()` / OTel histograms, low-cardinality route labels, and an isolated `ADMIN_ADDR`.
