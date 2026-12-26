# Embedded Caching, Auth Type-State Machines & Lightweight Durable Execution

High-performance, crash-resilient Go backend patterns designed for embedded-first single-binary and modular-monolith deployments without unnecessary distributed orchestrators or external cache clusters.

---

## 1. Embedded Read-Model & HTTP Response Caching (`otter/v2` + `NoOpCache`)

**KISS gate:** start direct-to-DB; introduce caching only when measured read load or hot-key latency earns it. When caching is needed, favor **bounded, embedded in-process caching** before adding Redis/Valkey network hops. Isolate caching behind a narrow consumer interface with a zero-overhead **`NoOpCache`** default (`CACHE_ENABLED=false`, deterministic DB integration tests).

### Default Embedded Cache Engine
- **Choice #1 (Default)**: **`github.com/maypok86/otter/v2`** — W-TinyLFU eviction, lock-free reads, immediate write visibility, per-entry variable TTL, cost/weight memory bounds, Prometheus stats hooks, and built-in singleflight stampede coalescing via `Get(ctx, key, loader)`.
- **Ownership rule**: `Close()` belongs to **one** lifecycle owner (composition root teardown: after HTTP/gRPC drain, before DB pool close). Never double-close.

### Layer A: Read-Model / Query Decorator Cache (`adapters/`)
Wrap a CQRS `QueryHandler` or `ReadModel` interface rather than scattering `if cache != nil` inside services:

1. **Store immutable values or pre-serialized JSON `[]byte`**: never return a mutable shared pointer that callers could race on, and avoid re-marshaling hot responses $N$ times.
2. **Stampede protection with `context.WithoutCancel`**:
   - Coalesce concurrent cache misses for the same key using `otter/v2` `Loader` or `golang.org/x/sync/singleflight.Group`.
   - **Critical pitfall**: never pass the first caller's raw `ctx` directly into a shared loader—if caller #1 disconnects, every waiting caller fails. Detach cancellation with a bounded timeout:
     ```go
     loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
     defer cancel()
     ```
3. **Short-TTL negative caching (`15–30s`)**: cache an explicit typed `cacheEntry{found bool, value T}` for `ErrNotFound` lookups so random nonexistent-ID probes cannot hammer the database (cache penetration).
4. **Out-of-order write & multi-replica invalidation**:
   - Guard write-through updates with a monotonic `(Timestamp, Version)` compare so an older concurrent DB commit cannot overwrite a newer cached value.
   - Prefer **delete-on-commit** (`Invalidate(key)` after DB commit) plus an optional **Watermill broadcast invalidation event** (`CacheInvalidated{Entity, Key}`) when running multiple replicas.

### Layer B: HTTP Response Caching (`ports/http/` Middleware)
For idempotent `GET`/`HEAD` endpoints (public catalogs, geo tiles, JWKS, stable read projections):

```go
type CachedHTTPResponse struct {
	Status      int
	ContentType string
	ETag        string
	Body        []byte // Immutable pre-encoded bytes; reject caching when len(Body) > maxEntryBytes
}
```

#### Mandatory HTTP Response Caching Security & Memory Rules
1. **Hard per-entry byte cap & cost eviction**: refuse to cache responses larger than a strict cap (e.g., `256 KiB`) and configure `otter/v2` weigher to account for `len(Body)` so total RAM stays bounded.
2. **Never cache `Set-Cookie` or unkeyed private data**:
   - Skip caching whenever the response sets `Set-Cookie`, `Cache-Control: no-store`/`private`, or non-cacheable status codes (`5xx`, `401`, `403`).
   - For authenticated endpoints, **always** include `(TenantID, UserID, Role)` in the cache key—never serve one user's response to another.
3. **Respect `Vary` headers in the cache key**: include normalized `Accept-Encoding` (and `Origin`/`Accept-Language` when applicable).
4. **Emit `ETag` + `Cache-Control` & support `304 Not Modified`**:
   - Public endpoints: `Cache-Control: public, max-age=30, stale-while-revalidate=60` + `ETag`.
   - Auth/PII endpoints: `Cache-Control: private, no-store`.
   - Compare `If-None-Match` against `cached.ETag` to return `304 Not Modified` with zero body write.

---

## 2. Compile-Time Type-State Pattern for Auth, OIDC, MFA & Step-Up Flows

**KISS gate:** use Type-State for multi-stage authentication (OIDC, MFA, step-up sessions); a single-step static bearer/API-key check does not need multi-struct ceremony. Go lacks Rust's linear/affine move semantics, so combine **compile-time Type-State** (unforgeable state structs with unexported fields in `internal/auth/domain/login/`) with **runtime DB atomic consume-once** (anti-replay):

```text
StartOIDC / SubmitPassword
  │
  ▼ (OIDCChallenge)                 ── atomic DB consume-once ──► VerifyOIDC()
  ▼ (PrimaryVerified)
  ├── mfaEnabled == false ────────► IssueAAL1Session(PrimaryVerified) ──► AuthenticatedSession (AAL1)
  └── mfaEnabled == true  ────────► BeginMFA(PrimaryVerified) ──► MFAChallenge
                                       │ (SAME SQL TX: enqueue SendMFAOTP durable job!)
                                       ▼ atomic DB consume-once (attempts < 5)
                                    VerifyMFA(MFAChallenge, proof) ──► AuthenticatedSession (AAL2)
                                                                          │ (recent AAL2 <= 5m)
                                                                          ▼
                                                                       StepUpVerified
```

### Canonical Go Type-State Implementation (`internal/auth/domain/login/`)
Keep every field **unexported** so callers outside package `login` cannot construct or skip any stage:

```go
package login

import (
	"errors"
	"time"
)

type AssuranceLevel struct{ slug string }

var (
	AAL1 = AssuranceLevel{"aal1"}
	AAL2 = AssuranceLevel{"aal2"}
)

type OIDCChallenge struct {
	id, stateHash, nonce, pkceVerifier string
	expiresAt                          time.Time
}

type PrimaryVerified struct {
	userID     string
	method     string // "password" | "oidc" | "passkey"
	mfaEnabled bool
	verifiedAt time.Time
}

type MFAChallenge struct {
	id        string
	userID    string
	otpHash   []byte
	expiresAt time.Time
}

type AuthenticatedSession struct {
	sessionID string
	userID    string
	aal       AssuranceLevel
	issuedAt  time.Time
	expiresAt time.Time
}

type StepUpVerified struct {
	session AuthenticatedSession
	at      time.Time
}

// IssueAAL1Session refuses to mint a session when MFA is enabled—forcing callers into BeginMFA -> VerifyMFA.
func IssueAAL1Session(p PrimaryVerified, sessionID string, now time.Time, ttl time.Duration) (AuthenticatedSession, error) {
	if p.userID == "" {
		return AuthenticatedSession{}, errors.New("zero primary verification state")
	}
	if p.mfaEnabled {
		return AuthenticatedSession{}, ErrMFARequired
	}
	return AuthenticatedSession{
		sessionID: sessionID,
		userID:    p.userID,
		aal:       AAL1,
		issuedAt:  now.UTC(),
		expiresAt: now.UTC().Add(ttl),
	}, nil
}

// RequireStepUp guards sensitive commands (email/key/billing changes) at compile time.
func RequireStepUp(s AuthenticatedSession, now time.Time, maxAge time.Duration) (StepUpVerified, error) {
	if s.aal != AAL2 || now.Sub(s.issuedAt) > maxAge {
		return StepUpVerified{}, ErrStepUpRequired
	}
	return StepUpVerified{session: s, at: now.UTC()}, nil
}
```

### Why This Eliminates Entire Vulnerability Classes
- **Zero MFA bypass**: `SessionStore.Save(ctx, AuthenticatedSession)` only accepts an `AuthenticatedSession`, which cannot be minted for an MFA-enabled user without passing through `VerifyMFA(MFAChallenge, proof)`.
- **Zero PKCE / `state` / `nonce` omission**: `VerifyOIDCCallback(OIDCChallenge, callbackState, verifiedIDToken)` requires a rehydrated, browser-cookie-bound `OIDCChallenge`.
- **Zero step-up confusion**: sensitive use cases take `login.StepUpVerified` in their command struct—passing an `AAL1` session fails to compile.
- **Zero replay / TOCTOU**: rehydrate `OIDCChallenge` or `MFAChallenge` using a **single atomic DB statement** (`UPDATE auth_ceremonies SET consumed_at = $1 WHERE id = $2 AND stage = $3 AND consumed_at IS NULL AND expires_at > $1 RETURNING ...` in Postgres or `BEGIN IMMEDIATE` in SQLite). Never `Get` then `Delete`.

---

## 3. Right-Sized Durable Execution (Notifications, MFA/OIDC Logins & Sagas)

**KISS gate:** add a durable queue or outbox only when side effects must survive crashes or retry asynchronously; synchronous single-DB writes need none. Avoid heavyweight external orchestrator clusters (Temporal/Restate) unless org-wide multi-service sagas justify the operational cost. Match durability mechanics to each flow's latency and lifetime:

| Workload Profile | Standardized Durable Pattern / Library | SQLite & Postgres Compatibility | Key Invariants |
|---|---|---|---|
| **1. Notifications & Auth Side Effects** *(MFA OTP SMS/Email, magic links, new-device login alerts, webhooks, SMS→Email fallback)* | **Choice #1 (Already in stack)**: **Watermill Transactional Outbox (`forwarder`) + Delayed Requeuer**.<br>**Choice #2 (Lightweight DB-native job queue)**: **`github.com/riverqueue/river`** (`riverpgxv5` native on Postgres; `riversqlite` in `*_bridge.go` on SQLite). | Both work directly on your existing Postgres or SQLite DB—**zero Redis/RabbitMQ/Temporal needed**. | Enqueue inside the **same SQL transaction** as state mutation (`InsertTx` or Outbox). Always attach a deterministic **idempotency key** (`challenge_id` + `channel`) when calling SMS/email/webhook providers. Configure unique-job constraints, exponential backoff, max attempts, and dead-letter alerting. |
| **2. Interactive Auth Flows** *(OAuth/OIDC redirects, MFA challenges, WebAuthn ceremonies — 2–10 min TTL)* | **Crash-Durable `auth_ceremonies` Table + Compile-Time Type-State** (do NOT route sub-second login HTTP calls through a durable workflow engine). | Native `ncruces/go-sqlite3` (`BEGIN IMMEDIATE`) or `pgx/v5` (`RETURNING`). | Survives process restarts/deploys mid-OIDC or mid-MFA with <20ms latency. Enforce hard `expires_at`, capped `attempts` (e.g. `<= 5`), atomic consume-once, and periodic TTL cleanup job. Enqueue MFA OTP / security-alert notifications transactionally via Pattern #1. |
| **3. Long-Running Multi-Step Sagas** *(Hours–weeks: KYC review, billing dunning, multi-service compensations)* | **Watermill Process Manager** (explicit DB state table + `EventGroupProcessor`), **River** chained jobs, or **`dbos-transact-golang`** (embedded Postgres library with step memoization, zero separate daemon). Escalate to **Temporal** only for large cross-team distributed sagas. | Watermill Process Manager & River support SQLite + Postgres; DBOS targets Postgres. | Persist each completed step's domain Type-State before advancing; every activity/handler must remain idempotent under at-least-once replay. |

### End-to-End Durable Auth + Type-State + Notification Transaction Flow
1. **`POST /auth/oidc/start`**: `login.StartOIDC(...)` → `OIDCChallenge` → atomic `INSERT INTO auth_ceremonies (stage='oidc_pending', ...)` + set signed `__Host-oidc_tx` cookie.
2. **`GET /auth/oidc/callback`**: validate `__Host-oidc_tx` cookie → exchange code with PKCE + verify OIDC `id_token` (`iss`/`aud`/`exp`/`nonce`) → inside one SQL tx:
   - Atomically advance `auth_ceremonies` (`WHERE id=$1 AND stage='oidc_pending' AND expires_at > NOW()`).
   - Run `login.VerifyOIDCCallback(...)` → `PrimaryVerified`.
   - If MFA required: `login.BeginMFA(PrimaryVerified)` → `MFAChallenge` → update `auth_ceremonies` to `stage='mfa_pending'` + **in the same SQL tx**, enqueue `SendMFAOTP{ChallengeID, Channel, IdempotencyKey}` via **Watermill Outbox** or **River `InsertTx`**.
   - Durable worker delivers SMS/Email with retries & channel fallback (SMS → Email) without blocking the HTTP redirect.
3. **`POST /auth/mfa/verify`**: inside one SQL tx:
   - Increment `attempts` / atomically consume `auth_ceremonies` (`WHERE id=$1 AND stage='mfa_pending' AND consumed_at IS NULL AND attempts < 5 AND expires_at > NOW()`).
   - Run `login.VerifyMFA(MFAChallenge, proof)` → `AuthenticatedSession` (`AAL2`).
   - Insert rotated session row + **in the same SQL tx**, enqueue `SendNewDeviceLoginAlert` via Outbox / River `InsertTx`.
   - Set `__Host-session` (`HttpOnly; Secure; SameSite=Lax`) cookie.
