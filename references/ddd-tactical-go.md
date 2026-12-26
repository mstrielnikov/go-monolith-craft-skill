# Tactical DDD & Lightweight CQRS in Idiomatic Go

This guide codifies the tactical Domain-Driven Design and CQRS patterns inferred from production Go DDD systems (`wild-workouts-go-ddd-example`, `go-clean-architecture`) and hardens them against common mutation, concurrency, and encapsulation bugs.

---

## 1. Aggregates & Encapsulation

An aggregate root is the sole guardian of its invariants. **Never** export mutable domain struct fields on rich aggregates.

### Rules for Aggregate Design
1. **Unexported fields, read-only getters, behavior-named mutation methods**:
   - Callers never assign `training.Canceled = true` or `user.Role = "admin"`.
   - Callers invoke Ubiquitous Language methods: `tr.Cancel()`, `h.ScheduleTraining()`, `p.Publish(now)`, `u.PromoteTo(RoleAdmin)`.
2. **Validate BEFORE mutating**:
   - Never overwrite struct fields and then call `Validate()`. Validate all inputs and state preconditions first so a rejected command leaves the aggregate completely unchanged.
3. **Never alias mutable pointers across fields**:
   - Do **not** write `p.UpdatedAt = now; p.PublishedAt = &p.UpdatedAt` (future updates to `UpdatedAt` silently corrupt `*PublishedAt`). Always copy into an independent value: `publishedAt := now.UTC(); p.publishedAt = &publishedAt`.
4. **No transport metadata on domain aggregates**:
   - Keep HTTP headers, `UserAgent`, `IPAddress`, JSON tags, and DB column tags out of domain entities (unless an audit/security policy domain explicitly models client fingerprints as value objects).
5. **Zero-value safety (`IsZero()`)**:
   - Every aggregate, value object, and factory struct with non-trivial invariants should provide `IsZero() bool` so accidental zero-value usage fails fast instead of silently passing validation.

```go
type Hour struct {
	hour         time.Time
	availability Availability
}

func (h Hour) Time() time.Time            { return h.hour }
func (h Hour) Availability() Availability { return h.availability }
func (h Hour) IsAvailable() bool          { return h.availability == Available }

func (h *Hour) ScheduleTraining() error {
	if !h.IsAvailable() {
		return ErrHourNotAvailable
	}
	h.availability = TrainingScheduled
	return nil
}
```

---

## 2. Closed Struct-Enum Value Objects

Never model closed domain enumerations as `type Status string`. Raw string-based types let any caller bypass validation with `Status("garbage")`.

Use **unexported-field struct enums** with package-level singleton values and an explicit parser:

```go
type Availability struct {
	slug string
}

var (
	Available         = Availability{"available"}
	NotAvailable      = Availability{"not_available"}
	TrainingScheduled = Availability{"training_scheduled"}
)

func NewAvailabilityFromString(s string) (Availability, error) {
	switch s {
	case Available.slug:
		return Available, nil
	case NotAvailable.slug:
		return NotAvailable, nil
	case TrainingScheduled.slug:
		return TrainingScheduled, nil
	default:
		return Availability{}, fmt.Errorf("%w: %q", ErrInvalidAvailability, s)
	}
}

func (a Availability) String() string { return a.slug }
func (a Availability) IsZero() bool   { return a == Availability{} }
```

Apply the same value-object discipline to bounded identifiers and validated domain primitives (`Email`, `UserRole`, `Money`, `User` carrying `(UUID, UserType)`) instead of passing raw `string` across every signature.

---

## 3. Factories vs. Database Rehydration (`Unmarshal*FromDatabase`)

Separate **business creation** (which enforces current policy rules like "cannot schedule in the past" or "within 6 weeks") from **persistence rehydration** (which must load historical, canceled, or already-scheduled records without adding public setters):

- **Factory with unexported validated config**:
  - Store policy knobs in `FactoryConfig` with a `Validate() error` method (accumulating all violations via `errors.Join`).
  - Keep `fc FactoryConfig` unexported inside `Factory` so rules cannot be mutated after boot; expose read-only `Config() FactoryConfig` and `IsZero() bool`.
  - Fail fast in repository/handler constructors (`if factory.IsZero() { panic("zero hour factory") }`).
- **Dedicated DB rehydration constructor**:
  - Name it explicitly `Unmarshal<Aggregate>FromDatabase(...)` with a doc comment warning it is strictly for repository adapters.
  - Still validate structural sanity (`if availability.IsZero() { return nil, ... }`), while bypassing time-relative creation policies (e.g., loading a historical past training).

---

## 4. Transactional Repository `Update*` Callback Pattern

Avoid splitting a state transition into `Get` -> mutate in handler -> `Save` outside a repository-controlled transaction. That pattern causes lost updates, stale reads, and leaks transaction plumbing everywhere.

### Pattern A: Single-Aggregate Callback (Preferred Default)
Pass a domain mutation closure into the repository so the adapter owns transaction boundaries, row locking (`SELECT ... FOR UPDATE`), optimistic retries (Firestore / version column), and rollback-on-error:

```go
type Repository interface {
	GetHour(ctx context.Context, hourTime time.Time) (*Hour, error)
	UpdateHour(
		ctx context.Context,
		hourTime time.Time,
		updateFn func(h *Hour) (*Hour, error),
	) error
}
```

Inside the Postgres/MySQL adapter:
1. Open transaction `tx`, immediately `defer tx.Rollback(ctx)` (safely ignoring `sql.ErrTxDone` / `pgx.ErrTxClosed`).
2. Load current row with `SELECT ... FOR UPDATE` (or read + optimistic `WHERE version = $n`).
3. Rehydrate via `Unmarshal*FromDatabase`.
4. Invoke `updated, err := updateFn(aggregate)` — if `err != nil`, return immediately (transaction rolls back).
5. Persist `updated` (and enqueue outbox event(s) inside the **same `tx`**!).
6. Commit `tx`. Retry bounded times on serialization/deadlock errors (e.g. Postgres `40001` / MySQL `1213`).

### Pattern B: Multi-Repository Unit of Work — Rollback Pitfall
When a use case must atomically update multiple repositories via `UnitOfWork.WithinTransaction(ctx, fn)`:
- **CRITICAL SECURITY PITFALL**: if a security action *must* persist even when rejecting the request (e.g., revoking a compromised refresh-token family on reuse detection), **never** perform that revocation inside a `WithinTransaction` block that returns a non-nil error — returning an error rolls back the revocation! Commit the revocation first (or execute it in its own committed transaction), *then* return `ErrUnauthorized`.

### Secure-by-Design Repositories (Anti-IDOR)
When resource visibility is scoped by actor/role, make the actor a **required parameter** of the repository method (`GetTraining(ctx, trainingUUID, user)` / `UpdateTraining(ctx, trainingUUID, user, updateFn)`) and enforce `CanUserSeeTraining(user, tr)` inside the repository itself so no handler or new endpoint can accidentally forget authorization checks.

---

## 5. Domain Errors vs. Application `SlugError`

Never couple `domain/` or `app/` to HTTP status codes or gRPC codes.

### Three-Layer Error Discipline
1. **Domain Layer (`domain/<aggregate>/errors.go`)**:
   - Pure sentinel errors (`ErrHourNotAvailable`, `ErrTrainingAlreadyCanceled`) and typed context structs (`TooDistantDateError`, `ForbiddenToSeeTrainingError`).
   - Zero dependency on `net/http` or `google.golang.org/grpc/codes`.
2. **Application Layer (`internal/common/errors`)**:
   - Classify domain/application errors using a closed struct-enum `ErrorType`:
     - `ErrorTypeUnknown` (default -> 500)
     - `ErrorTypeAuthorization` (-> 401 / 403, distinguish `Authentication` vs `Authorization` if needed)
     - `ErrorTypeIncorrectInput` (-> 400)
     - `ErrorTypeNotFound` (-> 404)
     - `ErrorTypeConflict` (-> 409)
   - Wrap with `SlugError{err, slug, errorType}` carrying a stable, client-safe machine slug (e.g., `"hour-not-available"`, `"cant-reschedule-within-24h"`) and implementing `Unwrap() error`.
3. **Transport Layer (`ports/http` / `ports/grpc`)**:
   - Inspect errors exclusively with `errors.As(err, &slugErr)` and `errors.Is(err, ...)`.
   - **Never** leak raw `err.Error()` for `ErrorTypeUnknown` or unwrapped infrastructure/SQL errors; always respond with a generic `"internal server error"` message and log the full wrapped error server-side with `request_id` / `correlation_id`.
   - In HTTP responders, set the status code **before** writing JSON headers (`w.Header().Set("Content-Type", "application/json")` before `w.WriteHeader(status)`, or use `render.Status(r, status)` before `render.Render`).

---

## 6. Lightweight CQRS & Generic Decorators

Separate write intentions (**Commands**) from read projections (**Queries**) inside `internal/<context>/app/`:

```go
// internal/common/decorator/command.go
type CommandHandler[C any] interface {
	Handle(ctx context.Context, cmd C) error
}

// internal/common/decorator/query.go
type QueryHandler[Q any, R any] interface {
	Handle(ctx context.Context, q Q) (R, error)
}
```

### CQRS Rules
1. **Commands mutate state and return only `error`** (no entity payload). When creating a resource, generate the `UUID`/`ULID` at the driving port (e.g., HTTP handler) and pass it in the Command struct (`ScheduleTraining{TrainingUUID: id, ...}`), returning `201 Created` or `204 No Content` with `Location` / `Content-Location: /trainings/<id>`. This makes commands idempotent and cleanly reusable asynchronously over Watermill!
2. **Queries never mutate state** and read through dedicated `ReadModel` interfaces returning flat read DTOs (`app/query/types.go`), bypassing heavyweight write aggregates when an optimized SQL projection is cleaner.
3. **Cross-cutting concerns via generic decorators**:
   - Wrap every handler in `service/application.go` with `ApplyCommandDecorators` / `ApplyQueryDecorators`:
     - Outer: structured `slog` logging decorator (logs action name, duration, and error/success using `ctx` request/correlation fields).
     - Inner: metrics decorator (duration histogram + success/failure counters).
   - Never duplicate manual `defer logCommand(...)` inside individual handlers once decorators are applied.
4. **Fail-fast constructors**:
   - Every `New<Action>Handler(...)` validates required dependencies (`if repo == nil { panic("nil repo") }`) and returns the decorated `decorator.CommandHandler[C]` / `decorator.QueryHandler[Q, R]` interface.
5. **No unused dependencies**:
   - Every struct field injected into a handler must actually be used by `Handle` (delete stale constructor arguments immediately during refactoring).

---

## 7. Worked Blueprint: Geo-Aware Parcel Delivery (DDD + Spatial CQRS + Outbox)

A parcel tracking backend illustrates how Tactical DDD, CQRS read models, and Watermill EDA reinforce each other under high RPS:

1. **Value Objects Reject Invalid Geometry at the Edge**:
   - Model `Coordinates{lon, lat float64}` with `NewCoordinates(lon, lat)` rejecting `math.IsNaN`, `math.IsInf`, `lon < -180 || lon > 180`, and `lat < -90 || lat > 90` — never pass raw `[]float64` slices (which panic on `loc[0]`/`loc[1]` when empty or length 1) and never rely solely on framework struct tags (`binding:...`) that silently become inert if the router changes.
   - Model `ParcelCategory` and `TrackingStatus` (`Registered`, `InTransit`, `Delayed`, `OutForDelivery`, `Delivered`, `Returned`) as closed struct-enums.
2. **Aggregate Enforces Lifecycle Transitions**:
   - Inside `Parcel.RecordTrackingUpdate(coords, status, hubID, now)`, forbid invalid transitions (e.g., transitioning out of terminal states `Delivered` or `Returned` back to `InTransit`), executed inside the repository's transactional `UpdateParcel(ctx, parcelID, fn)` callback.
3. **CQRS Spatial Read Model Avoids `JOIN LATERAL` Full Table Scans**:
   - Appending to `tracking_updates` and running `FROM parcels p JOIN LATERAL (SELECT ... ORDER BY timestamp DESC LIMIT 1) WHERE tu.location <@ box(...)` forces a full scan over every parcel as volume grows.
   - Instead, maintain a **current-state projection** (`parcel_current_locations` with `current_location POINT` indexed `USING GIST (current_location)`) updated atomically in the write tx (or asynchronously via a Watermill `EventGroupProcessor` consuming `ParcelLocationUpdated`), and **always require cursor/limit pagination** (`LIMIT $5`) on bounding-box and history queries.
4. **Transactional Outbox Emits Domain Events**:
   - Inside the same DB transaction as `tracking_updates` insert, publish `ParcelLocationUpdated` / `ParcelDelivered` through `forwarder.NewPublisher(sqlTxPub)` so notification services, ETA predictors, analytics pipelines, and multi-replica cache invalidators consume events reliably with at-least-once guarantees.
