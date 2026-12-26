# Architecture: Pragmatic Clean / Hexagonal MVC in Go

This guide standardizes the structural layout, MVC-to-Hexagonal mapping, dependency rules, transport boundaries, and application lifecycle for Go backend services.

---

## 1. The CRUD-First Threshold

Do not apply full DDD + Clean/Hexagonal layering blindly to every service.

| Service Profile | Recommended Structure | Example |
|---|---|---|
| **Simple CRUD / Lookup / Thin Proxy** (0–1 trivial invariant, e.g., balance >= 0) | Flat service package (`main.go`, `http.go`, `grpc.go`, `postgres.go`) | User profile & balance store |
| **Rich Business Logic / State Machines / Workflows / Event Orchestration** | Full Clean/Hexagonal MVC + DDD + CQRS + EDA (`domain/`, `app/`, `ports/`, `adapters/`, `service/`) | Scheduling, booking, billing, fulfillment |

Introduce layers by refactoring as soon as business rules start leaking into HTTP handlers or SQL queries, or when multiple transports/event consumers share the same invariants.

---

## 2. Canonical Directory Layout & MVC Mapping

Organize a modular monolith or multi-service Go workspace (`go.work`) by **bounded context** first, and by **architectural ring** inside each context:

```text
cmd/
  api/main.go                    # HTTP + Event Router composition root (or separate cmd/worker/main.go)
  migrate/main.go                # Standalone versioned SQL migration runner (never silently run migrations on API boot without advisory lock)
api/
  openapi/<context>.yaml         # Contract-first HTTP OpenAPI 3.x specs
  protobuf/<context>.proto       # Contract-first gRPC / Event protobuf schemas
internal/
  common/                        # Cross-context infrastructure ONLY (never domain logic)
    errors/                      # SlugError, ErrorType classification
    decorator/                   # Generic CommandHandler/QueryHandler + logging/metrics decorators
    events/                      # Shared Watermill router/middleware/marshaler builders
    server/                      # HTTP/gRPC server bootstrap, httperr responder, shared middleware
    logs/                        # slog setup + request-scoped context helpers
    auth/                        # Auth middleware + AuthUserFromCtx
  <context>/                     # Bounded Context (e.g. orders, trainings, trainer)
    domain/<aggregate>/          # Ring 1: Pure business model, invariants, factories, repo interfaces
    app/                         # Ring 2: Application orchestration (CQRS)
      app.go                     # Application{Commands, Queries} facade struct
      command/                   # Write handlers + narrow outbound port interfaces (services.go)
      query/                     # Read handlers + read-model interfaces + flat read DTOs (types.go)
    ports/                       # Ring 3 (Driving / Primary): Controllers, Views/DTOs, Event Consumers
      http/                      # Thin HTTP controllers, request/response DTOs, OpenAPI glue, error mapping
      grpc/                      # Thin gRPC server handlers
      events/                    # Watermill CQRS CommandProcessor / EventProcessor / EventGroupProcessor handlers
    adapters/                    # Ring 4 (Driven / Secondary): Persistence, Broker Publishers, Outbound Clients
      sqlite/                    # SQLite #1 ncruces/go-sqlite3 (WAL, split writer/reader pools) or #2 CGO mattn + sqlitebp (*_sqlite_cgo.go)
      postgres/                  # Native pgx/v5 + DBTX querier + explicit zero-reflection scanners + tx outbox
      mongo/                     # mongo-driver/v2 + private docs + custom BSON codecs + bson.D filters
      memory/                    # Thread-safe in-memory fakes for fast unit/component tests
      pubsub/                    # Outbound event publisher adapters (Watermill EventBus / Forwarder)
      grpcclient/                # Outbound cross-context gRPC adapters
    service/                     # Context Composition Root + Black-Box Component Tests
      application.go             # NewApplication(ctx, deps) + NewComponentTestApplication(ctx, ...)
      component_test.go          # Full-stack in-process HTTP/Event component tests
```

### Explicit MVC-to-Hexagonal Mapping

Developers familiar with MVC map directly onto this architecture without ambiguity:

| Traditional MVC Role | Clean / Hexagonal Equivalent | Package Location | Responsibility |
|---|---|---|---|
| **Model (Business Logic)** | Domain Aggregates, Value Objects, Domain Services, Repository Contracts | `internal/<context>/domain/<aggregate>` | Pure business state, invariants, transitions. Zero framework/DB imports. |
| **Service / Application** | CQRS Commands & Queries (Use Cases) | `internal/<context>/app/{command,query}` | Orchestrate transactions, domain transitions, read models, and event publishing via narrow ports. |
| **Controller + Router** | Driving Ports (HTTP / gRPC / Event Consumers) | `internal/<context>/ports/{http,grpc,events}` | Decode transport payload, authenticate, construct domain VOs/commands, call `app`, map errors. **Zero business logic.** |
| **View / Serializer** | Transport DTOs & Response Mappers | `internal/<context>/ports/http/dto.go` (or OpenAPI generated types) | Wire-format JSON structs, `To*Response` mappers, RFC 7807 / `SlugError` JSON error rendering. |
| **Data Access / External** | Driven Adapters | `internal/<context>/adapters/*` | Explicit SQL (`pgx`/`sqlx`), Watermill brokers, Redis, outbound gRPC/HTTP clients, in-memory test fakes. |
| **Bootstrap / DI** | Composition Root | `internal/<context>/service` + `cmd/<service>/main.go` | Pure constructor injection (`New*`). Zero reflection DI frameworks. |

---

## 3. Strict Dependency Rules & Common Leaks to Reject

Dependencies point strictly **inward**:

```text
cmd/ & service/  ──►  ports/      ──►  app/  ──►  domain/
                 ──►  adapters/   ──►  app/  ──►  domain/
```

### Bounded Context Isolation
- **Never** import `internal/<contextA>/...` from `internal/<contextB>/...`.
- Cross-context communication happens **only** via:
  1. **Asynchronous domain events / integration contracts** over Watermill Pub/Sub (preferred for eventual consistency and decoupling), or
  2. **Explicit synchronous contracts** (Protobuf/gRPC or OpenAPI HTTP client) inverted behind a narrow consumer interface in `app/command/services.go`.

### Real Boundary Leaks to Prevent (Enforced by `antislop-go`)
1. **No HTTP status codes in `domain/` or `app/`**: never define `HTTPStatus(err)` or reference `http.Status*` inside `usecase/` or `app/`. Return domain errors or `ErrorType` classifications and translate to HTTP status codes solely in `ports/http`.
2. **No `ports/` importing `adapters/` or `infrastructure/`**: middleware (rate limiters, authenticators, request loggers) depend on narrow interfaces defined in `ports/` (or `common/`), satisfied implicitly by adapters wired in `service/` or `cmd/`.
3. **No leaky 1:1 framework wrappers**: do not wrap `*gin.Context` or `chi` in an 18-method `port.Context` mirror interface while still importing the framework directly in routers and DTO `binding:` tags. Prefer Go 1.22+ `net/http` (`http.ServeMux` or `go-chi/chi/v5` directly implementing `http.Handler`), keeping framework types strictly inside `ports/http`.
4. **No package-name shadowing**: never name a delivery package `package http` (shadows stdlib `net/http` and forces import aliases everywhere). Use `package httpport`, `package httptransport`, or `package ports`.
5. **No concrete adapter constructors outside composition roots**: only `cmd/`, `service/`, and `*_test.go` may call `adapters.New*` or `postgres.New*`.

---

## 4. Idiomatic Go Patterns for Ports & Infrastructure

### Consumer-Side Narrow Interfaces & Compile-Time Assertions
Define interfaces at the **point of consumption** with only the methods that caller needs:

```go
// internal/orders/app/command/services.go (consumer owns the interface)
type InventoryReserver interface {
	ReserveStock(ctx context.Context, orderID string, items []StockItem) error
}
```

Verify every concrete adapter satisfies its target interface(s) at compile time:

```go
// internal/orders/adapters/grpcclient/inventory.go
var _ command.InventoryReserver = (*InventoryClient)(nil)
```

One concrete adapter (e.g., `JWTService` or `PostgresOrderRepository`) can implicitly satisfy multiple narrow consumer interfaces (`Authenticator`, `TokenIssuer`, `OrderReader`, `OrderWriter`) without importing any of them.

### Native Zero-Reflection Persistence Over ORMs, `database/sql`, and `sqlc`
See [references/persistence-db-standards.md](./persistence-db-standards.md) for the complete restricted database matrix and copy-ready SQLite, PostgreSQL, and MongoDB patterns. Key boundary rules:
- **Zero ORMs, zero `database/sql`/`sqlx` reflection, zero `sqlc` codegen friction**: use native drivers directly — **SQLite** (Choice #1 `ncruces/go-sqlite3` with `sqlitebp` WAL/PRAGMA/split-pool discipline; Choice #2 CGO `mattn/go-sqlite3` + `sqlitebp` in `*_sqlite_cgo.go` only when hitting documented `wasm2go` limits; PocketBase for Tier-0 CRUD/BaaS), **PostgreSQL** (`pgx/v5/pgxpool` + 4-method `DBTX` `Querier` + explicit `pgx.CollectRows` scanners + custom `pgtype` codecs), and **MongoDB** (`mongo-driver/v2` + typed `bson.D` + custom BSON codecs, zero `bson.M`).
- **Direct domain rehydration inside `adapters/`**: scan columns into stack locals (or private MongoDB persistence structs) and pass directly into `domain.Unmarshal*FromDatabase(...)` — never leak `pgtype.*`, `bson.*`, or DB row structs into `app/` or HTTP JSON.
- **Translate driver errors inside the repository adapter**: map `pgx.ErrNoRows`, `mongo.ErrNoDocuments`, SQLite constraint codes, and PG SQLSTATEs (`23505`, `23503`, `40001`) into pure domain errors so `app/` and `ports/` remain 100% persistence-agnostic.
- **Always** close rows/cursors and check `rows.Err()`/`cursor.Err()`, `defer tx.Rollback(ctx)` immediately after `Begin` (using `BEGIN IMMEDIATE` on SQLite writers), paginate every list/spatial query (`LIMIT`/keyset cursor), and break timestamp ties deterministically (`ORDER BY timestamp DESC, id DESC`).
- **Never** rely on read-modify-write under default `READ COMMITTED` for counters or concurrent state. Use `SELECT ... FOR UPDATE`, atomic SQL updates, or optimistic version checks (`WHERE version = $1`).

### Clean Bootstrap & Ordered Graceful Shutdown (`cmd/<service>/main.go`)
Never call `os.Exit` or `logger.Fatal()` after registering `defer` cleanups (defers are skipped on `os.Exit`), and never invoke `zerolog`'s `logger.Fatal().Err(err)` without `.Msg(...)`/`.Send()` (without terminal `.Msg`/`.Send`, zerolog emits nothing and never exits!). Factor startup into `run(ctx context.Context) error`:

```go
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := run(ctx); err != nil {
		slog.Error("service exited with error", slog.Any("error", err))
		os.Exit(1)
	}
}
```

#### Mandatory Connection-Draining Teardown Order
When `ctx` cancels, drain and close dependencies in **strict reverse dependency order** — and ensure **each resource's `Close()` has exactly one owner** (never both `defer cache.Close()` in `main` AND `a.cache.Close()` in `WaitForShutdown`):
1. **Mark `/health/ready` unhealthy** and honor a configurable reverse-proxy/load-balancer pre-drain window (`SHUTDOWN_PRE_DRAIN_DELAY`, e.g., `0s` single-node or `2–5s` behind an LB).
2. **Drain inbound traffic first**: call `httpServer.Shutdown(shutdownCtx)` (with `RegisterOnShutdown` for hijacked sockets), `grpcServer.GracefulStop()`, and `watermillRouter.Close()` so all in-flight writes finish cleanly while DB pools are still open.
3. **Flush & close background workers/caches**: stop `forwarder.Forwarder` and close in-memory caches (`otter`, etc.).
4. **Close DB pools & flush telemetry last**: `dbPool.Close()` and `tracerProvider.Shutdown(flushCtx)`. Propagate any shutdown errors to `run(ctx)` rather than returning `nil`.

---

## 5. Declarative Env Config & Functional Options Pattern (`Option`)

Combine declarative environment parsing (`caarlos0/env/v11` + optional local `.env.local`/`.env` fallback) with **Functional Options** on the composition root (`NewApp`):

### Env Config Rules
- Parse into typed structs (`env:"PORT" envDefault:"8080"`, `env:"DATABASE_URL,required"`, `time.Duration` fields) and **return `(Config, error)`** — never call `log.Fatal()` inside `Load()` or `NewLogger()`.
- Split monolithic config into scoped sub-configs (`cfg.DBPoolConfig()`, `cfg.HTTPConfig()`, `cfg.CacheConfig()`) and run explicit `cfg.Validate()` before starting listeners.
- Always wrap config/parse errors with `%w` (never `%s`) so callers can inspect causes.

### Functional Options for Clean Composition Roots
Use validated Functional Options **only** when `NewApp` actually has optional/swappable dependencies or 4+ parameters (for a simple 2–3 argument constructor, keep plain positional parameters). When warranted, supply safe production defaults (strict HTTP timeouts, `NoOpCache`, structured `slog` logger):

```go
type Option func(*App) error

func WithLogger(l *slog.Logger) Option {
	return func(a *App) error {
		if l == nil {
			return errors.New("nil logger")
		}
		a.logger = l
		return nil
	}
}

func WithLocationCache(c LocationCache) Option {
	return func(a *App) error {
		if c == nil {
			return errors.New("nil location cache")
		}
		a.cache = c
		return nil
	}
}

func WithDBPool(pool *pgxpool.Pool) Option { ... }
func WithEventRouter(r *message.Router) Option { ... }

func NewApp(cfg AppConfig, opts ...Option) (*App, error) {
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid app config: %w", err)
	}
	a := &App{
		cfg:    cfg,
		logger: slog.Default(),
		cache:  NewNoOpLocationCache(), // Safe Null-Object default
	}
	for _, opt := range opts {
		if err := opt(a); err != nil {
			return nil, fmt.Errorf("apply app option: %w", err)
		}
	}
	return a, nil
}
```

Component and integration tests then wire cleanly with `NewApp(testCfg, WithDBPool(testPool), WithLocationCache(NewNoOpLocationCache()))` without modifying production constructors.

---

## 6. Optional Caching via Null-Object Decorator

**KISS gate:** start direct-to-DB; add in-memory caching only when measured read latency or hot-key load justifies it. When earned, feature-flag caching (`CACHE_ENABLED=true/false`, `CACHE_MAX_SIZE`, `CACHE_TTL`) cleanly without scattering `if cache != nil` checks across business logic:

1. **Null-Object pattern (`NoOpCache`)**: declare a narrow consumer cache interface (in domain/query terms, never exposing `db.*Row`!) with two implementations: a bounded TTL cache (e.g., `otter` / `ristretto` with hard `MaxSize` and `TTL`) and a zero-overhead `NoOpCache` (`Get` returns `(zero, false)`, `Set`/`Invalidate`/`Close` are no-ops).
2. **Wrap as a Read-Model / Repository Decorator**: keep caching out of domain aggregates and keep `app/` handlers clean.
3. **Prevent stampedes and out-of-order writes**:
   - Deduplicate concurrent cache misses for the same hot key with `golang.org/x/sync/singleflight`.
   - On writes, guard against concurrent out-of-order `Set` races (where write B commits after write A, but A overwrites the cache last): either compare monotonic `(Timestamp, EventID)` / aggregate `Version` before writing to cache, or invalidate on commit.
   - **Multi-replica awareness**: in-memory caches are node-local. In horizontally scaled deployments, either keep TTLs short for tolerated staleness, move to shared Redis/Valkey, or publish cache-invalidation events over a Watermill broadcast topic (`GoChannel`/NATS/Redis PubSub) so every replica evicts stale keys immediately.

For detailed `otter/v2` embedded read-model & HTTP response caching (`ETag`/304, `context.WithoutCancel` singleflight, negative caching, and private-key scoping), see [references/caching-auth-durable-go.md](./caching-auth-durable-go.md).
