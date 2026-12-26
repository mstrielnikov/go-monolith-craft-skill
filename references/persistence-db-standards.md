# Standardized Persistence & Database Rules (SQLite / PocketBase, PostgreSQL, MongoDB)

This guide locks down the allowed database libraries, zero-reflection query patterns, migration workflow, and production concurrency settings for Go backends.

**Core Philosophy:** Zero ORMs, zero `database/sql` `driver.Value` boxing or `reflect` struct scanning, and zero `sqlc` codegen friction. Retain pure `.sql` schema/migration files and a clean `DBTX` `Querier` interface, while scanning rows directly into stack locals → `domain.Unmarshal*FromDatabase(...)`.

---

## 1. Restricted Database Tooling Matrix

Enforced via [`templates/.golangci.yml`](../templates/.golangci.yml) (`depguard` + `forbidigo`):

| Category | Status | Approved / Banned Packages & APIs |
|---|---|---|
| **#1 SQLite — Choice #1 (Default Embedded RDBMS)** | **Allowed (Default)** | **`github.com/ncruces/go-sqlite3`** native `Conn`/`Stmt` API (`wasm2go` AOT-transpiled pure Go, zero CGO, zero `database/sql`, latest SQLite, WAL+SHM, R-Tree/Geopoly/FTS5/JSONB, Go VFS/extensions). Apply the full **`sqlitebp`** PRAGMA & split-pool baseline below. |
| **#1b SQLite — Choice #2 (CGO Escalation Fallback)** | **Allowed (On Triggered Limit Only)** | **`github.com/mattn/go-sqlite3`** paired with **`github.com/jacob2161/sqlitebp`** (`OpenReadWriteCreate` w/ `MaxOpenConns(1)` + `OpenReadOnly` pool) **only** when hitting one of the 4 documented `wasm2go` limits below (native `.so` `load_extension`, full-DB `mmap_size`, tight per-conn RAM / 32-bit arena cap, or `pprof`-proven CPU-bound scan throughput). |
| **#1c PocketBase (Tier-0 CRUD / BaaS)** | **Allowed (Tier-0 CRUD only)** | **`github.com/pocketbase/pocketbase`** when rapid admin UI, built-in auth/OAuth2, file storage, and realtime collections fit the service. Keep non-trivial business logic in pure Go `domain/` packages invoked from hooks. |
| **#2 PostgreSQL — Choice #1 (Default Server RDBMS)** | **Allowed (Default)** | **`github.com/jackc/pgx/v5/pgxpool`** directly (binary wire protocol, zero `database/sql`, zero reflection, 4-method `DBTX` querier, explicit `pgx.CollectRows` scanners, `AfterConnect` `pgtype` codecs, `pgx.Batch`/`CopyFrom`, PgBouncer-safe `QueryExecMode`). |
| **#2b PostgreSQL — Choice #2 (`*sql.DB` Bridge Only)** | **Allowed (Third-Party Bridge Only)** | **`github.com/jackc/pgx/v5/stdlib`** via `stdlib.OpenDBFromPool(pool)` isolated in `*_bridge.go` **only** when a required library strictly requires `*sql.DB`/`*sql.Tx` (e.g., `watermill-sql` outbox/requeuer or `goose`). **Never** escalate to `github.com/lib/pq`. |
| **#3 MongoDB (Document / High-Write)** | **Allowed (Default)** | **`go.mongodb.org/mongo-driver/v2`** with private persistence structs in `adapters/mongo/`, custom BSON codecs, and typed `bson.D` filters. |
| **Migrations** | **Allowed (Default)** | Pure versioned `.sql` files embedded via `//go:embed migrations/*.sql` applied by **`pressly/goose/v3`** or a minimal explicit runner (with `pg_advisory_lock` on Postgres / single-writer tx on SQLite). |
| **`database/sql` & Legacy Drivers** | **Restricted / Banned** | `github.com/lib/pq` is **strictly banned** (maintenance mode, text-only protocol). `database/sql` is allowed **only** inside isolated `*_bridge.go` / `*_sqlite_cgo.go` files for SQLite Choice #2 (`mattn/go-sqlite3` + `sqlitebp`) or PostgreSQL Choice #2 (`pgx/v5/stdlib`) — document with `// SAFETY:`. |
| **ORMs & Auto-Migrations** | **Strictly Banned** | `gorm.io/*`, `entgo.io/ent`, `github.com/uptrace/bun`, `github.com/go-pg/pg`, `xorm.io/xorm`, and any `AutoMigrate` runtime schema mutation. |
| **Reflection Row Mappers** | **Strictly Banned** | `github.com/jmoiron/sqlx`, `github.com/georgysavva/scany`, `github.com/blockloop/scan`, `pgx.RowToStructByName*`, `pgx.RowToAddrOfStructByName*`. |
| **Codegen (`sqlc`)** | **Disallowed as Default** | Avoid `sqlc` to eliminate brittle `sqlc.yaml` overrides for UUIDv6/v7 & GIS types, `Point_2`/`Point_3` naming, `interface{}` fallbacks, and duplicate `*Row`/`*Params` structs. |
| **Untyped Mongo Bags** | **Strictly Banned** | `bson.M` (`map[string]any`) in domain, service, or repository document contracts. Use typed structs + `bson.D`. |

---

## 2. Priority #1: SQLite (Choice #1 `ncruces/go-sqlite3` Default → Choice #2 `mattn/go-sqlite3` + `sqlitebp` Escalation)

SQLite defaults prioritize 20-year backward compatibility over concurrent backend performance. Always enforce the full **`github.com/jacob2161/sqlitebp`** production baseline regardless of whether you run Choice #1 (pure-Go native `ncruces/go-sqlite3`) or escalate to Choice #2 (CGO `mattn/go-sqlite3` + `sqlitebp`).

### Mandatory PRAGMAs (Executed on EVERY Opened Connection)
Apply these in the connection-open hook (never only once on a single pooled connection):

```sql
PRAGMA journal_mode = WAL;          -- Concurrent readers alongside single writer
PRAGMA synchronous = NORMAL;        -- Safe in WAL mode; avoids fsync per commit
PRAGMA busy_timeout = 10000;        -- Wait up to 10s on lock contention instead of immediate SQLITE_BUSY
PRAGMA foreign_keys = ON;           -- Enforce relational FK constraints (off by default in SQLite!)
PRAGMA temp_store = MEMORY;         -- Keep temp tables/sorts in RAM
PRAGMA cache_size = -64000;         -- 64 MiB per-connection page cache (tune for container RAM)
-- Note: on Choice #1 (ncruces/go-sqlite3 wasm2go), avoid large PRAGMA mmap_size (constrained by
-- the Wasm linear-memory model); rely on PRAGMA cache_size + OS page cache. Full-DB PRAGMA mmap_size
-- (e.g. 268435456) is available when escalating to Choice #2 (mattn/go-sqlite3 + sqlitebp).
```

Also run **`PRAGMA optimize;`** periodically (e.g., hourly on a background ticker or right before closing connections) so the SQLite query planner keeps table statistics fresh.

### Driver Selection: Choice #1 Default vs. Choice #2 Escalation Triggers
- **Choice #1 (Default): `github.com/ncruces/go-sqlite3` (`wasm2go` native `Conn`/`Stmt` API)**
  - **Full parity**: WAL + real OS `-shm` shared memory, `BEGIN IMMEDIATE`, `busy_timeout`, `foreign_keys`, `PRAGMA optimize`, FTS5, R-Tree, Geopoly, JSONB, incremental BLOB I/O, online backup, Go custom functions/collations/VFS/virtual tables, bundled Go extensions (`ext/unicode`, `ext/stats`, `ext/zorder`), zero `database/sql` boxing, and portable `CGO_ENABLED=0` static binaries.
- **Choice #2 (Explicit Escalation): `github.com/mattn/go-sqlite3` + `github.com/jacob2161/sqlitebp`**
  - Escalate to Choice #2 (accepting `CGO_ENABLED=1` and isolating `*sql.DB` inside `adapters/sqlite/*_sqlite_cgo.go`) **only** if the project concretely hits one of these 4 `wasm2go` limitations:
    1. **Dynamic native C extensions (`load_extension` `.so`/`.dylib`/`.dll`)**: required native C plugins such as SpatiaLite (GEOS/PROJ/GDAL) or prebuilt `.so` extensions. *(Otherwise prefer built-in R-Tree/Geopoly in SQLite, or PostgreSQL/PostGIS #2 for full GIS.)*
    2. **Full-DB `PRAGMA mmap_size`**: workload requires mapping a multi-GB SQLite file directly into host process memory.
    3. **Per-connection memory footprint / 32-bit arena caps**: tight RAM budgets or 32-bit targets (e.g. `armv7`) where isolated `wasm2go` per-connection memory arenas are too restrictive.
    4. **CPU-bound scan throughput**: `pprof` proves heavy analytical table scans are bottlenecked on transpiled execution and require direct C bindings.
  - When using Choice #2, initialize via `sqlitebp.OpenReadWriteCreate(path)` (`SetMaxOpenConns(1)`, `SetMaxIdleConns(1)`, `_txlock=immediate`) and `sqlitebp.OpenReadOnly(path)` (`clamp(GOMAXPROCS, 2, 8)`), still using explicit `rows.Scan(...)` into stack locals (never `sqlx`/`gorm`) and checking `rows.Err()`.

### Mandatory Split Pool Topology & `BEGIN IMMEDIATE`
Never share one multi-connection read/write pool in SQLite:
1. **Writer Pool (`writer`, `MaxConns = 1`)**:
   - Strictly **1 connection** dedicated to all writes and migrations.
   - Always begin write transactions with **`BEGIN IMMEDIATE`** (not default `BEGIN DEFERRED`) so SQLite acquires the write lock up front and honors `busy_timeout` instead of failing mid-transaction with `SQLITE_BUSY` during a read-to-write lock upgrade.
2. **Reader Pool (`reader`, `MaxConns = clamp(GOMAXPROCS, 2, 8)`)**:
   - Opened read-only (`?mode=ro` + `PRAGMA query_only = ON`) for concurrent queries against the WAL without blocking writers.
   - Avoid oversized pools (>8 connections): over-pooling duplicates per-connection page caches and degrades throughput.

### Native Zero-Reflection Scanning & Custom Types (UUIDv6/v7, Spatial, Enums)
With Choice #1 (`ncruces/go-sqlite3`), bind parameters and read columns by ordinal directly—zero reflection, zero intermediate `*Row` struct:

```go
// Store UUIDv6/v7 as compact 16-byte BLOB (or canonical 36-char TEXT for human inspection).
// Store spatial coordinates using SQLite R-Tree virtual tables or indexed (lon, lat) columns.
func (r *SQLiteParcelRepo) GetParcel(ctx context.Context, id parcel.ID) (*parcel.Parcel, error) {
	conn, release, err := r.reader.Take(ctx)
	if err != nil {
		return nil, fmt.Errorf("acquire sqlite reader conn: %w", err)
	}
	defer release()

	stmt, _, err := conn.Prepare(`
		SELECT id, origin, destination, weight_grams, category, created_at
		FROM parcels
		WHERE id = ?1
	`)
	if err != nil {
		return nil, fmt.Errorf("prepare get parcel: %w", err)
	}
	defer stmt.Close()

	stmt.BindBlob(1, id.Bytes()) // UUIDv7 as 16-byte BLOB (lexicographically time-sortable!)
	if !stmt.Step() {
		if err := stmt.Err(); err != nil {
			return nil, fmt.Errorf("step get parcel: %w", err)
		}
		return nil, parcel.ErrNotFound
	}

	var (
		rawID       = stmt.ColumnRawBytes(0) // Copy immediately before Step/Close!
		origin      = stmt.ColumnText(1)
		destination = stmt.ColumnText(2)
		weightGrams = stmt.ColumnInt64(3)
		category    = stmt.ColumnText(4)
		createdUnix = stmt.ColumnInt64(5)
	)
	return parcel.UnmarshalParcelFromDatabase(rawID, origin, destination, weightGrams, category, createdUnix)
}
```

---

## 3. Priority #2: PostgreSQL (Choice #1 Native `pgx/v5` Default → Choice #2 `pgx/v5/stdlib` Bridge Only)

Never wrap `pgx/v5` behind `database/sql` or `sqlx` in application repositories, never import legacy `github.com/lib/pq`, and never call reflection-based `pgx.RowToStructByName`.

### Driver Selection: Choice #1 Default vs. Choice #2 Bridge
- **Choice #1 (Default): `github.com/jackc/pgx/v5/pgxpool`**
  - Pure Go, zero CGO, binary wire protocol v3 (zero `database/sql` `driver.Value` boxing), native `pgx.Batch` pipelining, `pgx.CopyFrom` bulk ingestion, `LISTEN`/`NOTIFY`, `AfterConnect` custom `pgtype.Codec` registration, and `pgx.CollectRows` zero-reflection scanning.
- **Choice #2 (Explicit Bridge Only): `github.com/jackc/pgx/v5/stdlib` (`stdlib.OpenDBFromPool(pool)`)**
  - Use **only** inside an isolated `*_bridge.go` file when an external dependency strictly requires `*sql.DB` / `*sql.Tx` (e.g., `watermill-sql` transactional outbox/delayed requeuer or `pressly/goose/v3`).
  - Always construct the bridge via **`stdlib.OpenDBFromPool(pool)`** so it shares the same tuned `*pgxpool.Pool` rather than opening a second unmanaged connection pool.
  - **Strictly banned**: `github.com/lib/pq` (maintenance-only, text protocol, lacks binary codecs/`Batch`/`CopyFrom`).

### Mandatory PostgreSQL Production Baseline (`pgxpool.Config` Equivalent of `sqlitebp`)
Raw `pgxpool.New(ctx, dsn)` leaves critical operational guardrails unset. Always initialize the pool via an explicit `NewPool(ctx, cfg)` in `adapters/postgres/pool.go`:

```go
func NewPool(ctx context.Context, dsn, serviceName string, poolerMode bool) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse postgres dsn: %w", err)
	}

	// 1. Bounded pool sizing + jitter (ensure replicas * MaxConns < max_connections * 0.8)
	cfg.MaxConns = 25
	cfg.MinConns = 4
	cfg.MaxConnLifetime = 45 * time.Minute
	cfg.MaxConnLifetimeJitter = 5 * time.Minute // Prevents thundering-herd reconnect spikes
	cfg.MaxConnIdleTime = 10 * time.Minute
	cfg.HealthCheckPeriod = 30 * time.Second

	// 2. Server-side safety guardrails on every session (stops runaway queries, lock cascades, and MVCC bloat)
	cfg.ConnConfig.RuntimeParams["application_name"] = serviceName
	cfg.ConnConfig.RuntimeParams["timezone"] = "UTC"
	cfg.ConnConfig.RuntimeParams["statement_timeout"] = "15000"                  // 15s max query duration
	cfg.ConnConfig.RuntimeParams["lock_timeout"] = "3000"                        // 3s max wait on row/DDL locks
	cfg.ConnConfig.RuntimeParams["idle_in_transaction_session_timeout"] = "15000" // 15s kills leaked txs

	// 3. Transaction-mode pooler compatibility (PgBouncer / Supavisor / RDS Proxy)
	if poolerMode {
		// Keeps binary protocol & zero extra RTT while avoiding server-side prepared statement collisions!
		cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeCacheDescribe
	}

	// 4. Register custom codecs once per opened connection (UUIDv6/v7, PostGIS/GIS, custom enums)
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		registerCustomCodecs(conn.TypeMap())
		return nil
	}

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create pgx pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	return pool, nil
}
```

### Mandatory PostgreSQL Security, Pooler & Throughput Rules
1. **TLS Enforcement**: production DSNs MUST use `sslmode=verify-full` (or `verify-ca` with pinned `sslrootcert`). Never deploy `sslmode=disable` outside localhost/CI, and avoid bare `sslmode=require` where hostname/MITM verification matters.
2. **PgBouncer / RDS Proxy `DefaultQueryExecMode`**:
   - Direct Postgres / session-mode pooling: keep default `pgx.QueryExecModeCacheStatement`.
   - Transaction-mode PgBouncer / Supavisor / RDS Proxy: explicitly set **`pgx.QueryExecModeCacheDescribe`** (avoids `prepared statement already exists` errors while keeping binary wire format; use `QueryExecModeSimpleProtocol` only for legacy proxies that reject extended protocol).
3. **Pipelining & Bulk Loads**: use **`pgx.Batch`** when issuing multiple independent statements in one use case (1 network RTT), and **`pgx.CopyFrom`** for bulk inserts (>100 rows) instead of looping individual `INSERT`s.
4. **Concurrency & Error Translation**: always `defer tx.Rollback(ctx)`; use `SELECT ... FOR UPDATE` or optimistic `WHERE version = $n` inside `Update*` callbacks; retry bounded times with jitter on SQLSTATE `40001` (serialization) and `40P01` (deadlock).

### Tiny Hand-Owned `DBTX` `Querier` Interface
Keep `sqlc`'s best ergonomic pattern in 7 lines inside `adapters/postgres/`:

```go
type dbtx interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults
}
```

Both `*pgxpool.Pool` and `pgx.Tx` implement `dbtx` natively! Repositories accept `dbtx` (or resolve `tx` from `ctx`), making single-aggregate `Update*` callbacks and multi-repository transactions effortless.

### Zero-Reflection `pgx.CollectRows` + Direct Domain Rehydration
`pgx.CollectRows(rows, scanFn)` closes `rows` and checks `rows.Err()` automatically—zero reflection, zero intermediate `*Row` struct:

```go
func scanParcel(row pgx.CollectableRow) (*parcel.Parcel, error) {
	var (
		id          uuid.UUID
		origin      string
		destination string
		weightGrams int64
		categoryRaw string
		createdAt   time.Time
	)
	if err := row.Scan(&id, &origin, &destination, &weightGrams, &categoryRaw, &createdAt); err != nil {
		return nil, err
	}
	return parcel.UnmarshalParcelFromDatabase(id, origin, destination, weightGrams, categoryRaw, createdAt)
}

func (r *PostgresParcelRepo) ListInRegion(ctx context.Context, bbox parcel.BBox, limit int) ([]*parcel.Parcel, error) {
	rows, err := r.db.Query(ctx, listInRegionSQL, bbox.MinLon(), bbox.MinLat(), bbox.MaxLon(), bbox.MaxLat(), limit)
	if err != nil {
		return nil, fmt.Errorf("query parcels in bbox: %w", err)
	}
	items, err := pgx.CollectRows(rows, scanParcel)
	if err != nil {
		return nil, fmt.Errorf("scan parcels in bbox: %w", err)
	}
	return items, nil
}
```

### Native Custom Codecs (UUIDv6/v7, PostGIS/GIS, Closed Enums)
Register custom codecs once in `pgxpool.Config.AfterConnect` (or implement `pgtype.TextScanner` / `TextValuer` / `BinaryCodec` inside `adapters/postgres/`):
- **UUIDv6 / UUIDv7**: `github.com/google/uuid` (supports `uuid.NewV6()` & `uuid.NewV7()`) maps cleanly to Postgres `UUID` via `pgx/v5` or `vgarvardt/pgx-google-uuid/v5` in `AfterConnect`.
- **GIS / PostGIS**: decode `POINT` via `pgtype.Point` or WKB (`twpayne/go-geom/encoding/ewkb`) straight into your immutable domain `Coordinates` VO inside `scan*` — zero `sqlc.yaml` overrides and zero `Point_2` parameter names.
- **Error Translation (Repository Owns All PG Errors)**:
  - `errors.Is(err, pgx.ErrNoRows)` → `domain.ErrNotFound`
  - `errors.As(err, &pgErr)`: `23505` (unique) → `domain.ErrConflict`, `23503` (FK) → `domain.ErrInvalidReference`, `40001` (serialization) / `40P01` (deadlock) → bounded tx retry.
- **Always `defer tx.Rollback(ctx)`** right after `pool.Begin(ctx)` (or `pool.BeginTx(ctx, pgx.TxOptions{...})`).

### Dynamic Filters & Keyset Pagination
For optional query filters, use a tiny parameterized SQL builder inside `adapters/postgres/` that tracks positional args (`$1`, `$2`, ...) and **never** interpolates user strings into SQL text. Prefer **keyset pagination** (`WHERE (created_at, id) < ($1, $2) ORDER BY created_at DESC, id DESC LIMIT $3`) over `OFFSET` on large tables.

---

## 4. Priority #3: MongoDB (`mongo-driver/v2` + Typed Docs + Custom BSON Codecs)

Use MongoDB for document-centric, flexible-schema, or high-write append workloads where relational joins are unnecessary.

### Mandatory MongoDB Rules
1. **Official v2 Driver**: use `go.mongodb.org/mongo-driver/v2/mongo` and `go.mongodb.org/mongo-driver/v2/bson`.
2. **Never use `bson.M` (`map[string]any`)** for documents, projections, or return payloads. Keep private persistence structs inside `adapters/mongo/` (`parcelDoc`) with `bson:` tags, and map strictly via `Unmarshal*FromDatabase` and domain getters.
3. **Use `bson.D` for filters/updates**: ordered, explicit, zero map-iteration randomness (`bson.D{{Key: "_id", Value: id}}`).
4. **Register Custom BSON Codecs once on the Client**:
   - Encode `UUIDv6`/`UUIDv7` as **BSON Binary Subtype `0x04`** (standard UUID) via a custom `bson.ValueEncoder`/`bson.ValueDecoder` in `options.Client().SetRegistry(reg)`.
   - Model spatial points as GeoJSON structs (`type geoPoint struct { Type string \`bson:"type"\`; Coordinates [2]float64 \`bson:"coordinates"\` }`) backed by a `2dsphere` index.
5. **Explicit Indexes & Cursor Discipline**:
   - Declare and ensure all required indexes (`col.Indexes().CreateMany`) in a dedicated migration/bootstrap command (never unindexed full collection scans).
   - Always `defer cursor.Close(ctx)` and check **`if err := cursor.Err(); err != nil`** after `for cursor.Next(ctx)`.
   - Translate `errors.Is(err, mongo.ErrNoDocuments)` → `domain.ErrNotFound` and `mongo.IsDuplicateKeyError(err)` → `domain.ErrConflict` inside `adapters/mongo/`.
6. **Durability & Event Outbox**:
   - Set `WriteConcern: writeconcern.Majority()` and `ReadConcern: readconcern.Majority()` on aggregate collections.
   - For atomic state + event publishing, write state and an outbox document in a replica-set `session.WithTransaction(ctx, ...)` and relay via a MongoDB Change Stream or Watermill forwarder.

---

## 5. Pure `.sql` Schema & Migration Rules (All RDBMS)

1. **Migrations are versioned `.sql` files only** (`internal/<context>/adapters/<db>/migrations/0001_init.up.sql` / `.down.sql`), embedded with `//go:embed migrations/*.sql`.
2. **Never run `AutoMigrate`** or infer DDL from Go structs.
3. **Decouple migrations via a single-binary subcommand**: invoke `./app migrate` (12-Factor XII admin process from the exact same release binary) before starting `serve`. If a single-binary SQLite app migrates at startup, run migrations strictly on the single-writer connection inside a `BEGIN IMMEDIATE` transaction; on multi-node Postgres startup, guard with `pg_advisory_lock`.
4. **Enforce invariants at both layers**: enforce business rules in Go domain aggregates *and* backstop structural data integrity with database `CHECK`, `NOT NULL`, `UNIQUE`, and `FOREIGN KEY` constraints.
