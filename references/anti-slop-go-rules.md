# Go Anti-Slop Rulebook (`antislop-go`)

Opinionated static rules for Go backends that reject low-evidence types, reflection/mocking shortcuts, silent error drops, architectural boundary violations, and network performance/security footguns. Inspired by [`anti-slop`](../../anti-slop) for TypeScript and split into three composable rule groups:

1. **Generic Go Anti-Slop Rules (`rules.Generic()`)** — language-level evidence and contract rigor.
2. **Architecture, DDD & Watermill EDA Rules (`rules.Architecture()`)** — hexagonal layering, composition root ownership, context hygiene, and standardized Watermill contracts (analogous to `anti-slop-effect`).
3. **Network Performance & Transport Security Rules (`rules.NetworkSecurity()`)** — framework-agnostic Slowloris, connection-pooling, TLS/CORS, plaintext gRPC, container runtime, and HTTP/2 streaming guards.

**Vendored ownership:** `assets/antislop-go/` is copied into your target repository (`tools/antislop-go/`). Your team owns the rules, tests, and policy. Never suppress diagnostics with fake `// SAFETY:` stubs or type-laundering helpers.

---

## 1. Generic Go Rules (`rules.Generic()`)

| Rule | TS `anti-slop` Analog | Summary |
|---|---|---|
| `no_any_contract` | `no-unknown-parameters`, `no-unknown-returns`, `no-object-parameters`, `no-unknown-type-aliases` | Rejects `any`/`interface{}` in function parameters, return types, struct fields, and type aliases. Generic type constraints (`[T any]`), `sql.Scanner.Scan(any) error`, and explicitly justified `// SAFETY:` third-party adapter hooks remain allowed. |
| `no_unsafe_map_bag` | `no-unsafe-dictionary-type` | Rejects `map[K]any`, `map[K]interface{}`, `map[any]V`, and aliases resolving to them. Generic value parameters (`map[string]V`) and typed maps (`map[string]string`) remain allowed. |
| `no_widen_then_assert` | `no-widen-then-assert`, `no-known-value-widening` | Rejects widening a statically known concrete value into `any`/`interface{}` and later type-asserting it back in the same function. |
| `require_safety_comment` | `require-safety-comment-for-type-assertion`, `no-chained-type-assertions` | Rejects chained type assertions (`x.(A).(B)`) unconditionally; requires a nearby `// SAFETY: <reason>` or `// INVARIANT: <reason>` comment on unchecked single-value type assertions (`v := x.(T)`) and all `unsafe.*` operations. Comma-ok assertions (`v, ok := x.(T)`) remain allowed. |
| `no_reflect_dispatch` | `no-reflect-get`, `no-reflect-apply`, `no-runtime-typeof` | Rejects importing `reflect` in non-test code (without `// SAFETY:`) and ad-hoc `switch v.(type)` over `any`/`interface{}` outside justified boundary codecs. Decode bytes at the I/O boundary into typed structs instead. |
| `no_mock_framework` | `no-module-mocking` | Rejects importing `gomock`, `testify/mock`, `gomonkey`, `monkey`, `gostub`, `gohook`, or `go-mpatch` in production or test files. Inject real consumer interfaces with faithful in-memory fakes instead. |
| `no_slop_symbol_names` | `no-shape-in-symbol-names` | Rejects the case-insensitive substring `shape` in locally declared identifiers, generic placeholder type suffixes (`Helper`, `Helpers`, `Util`, `Utils`, `Misc`, `Manager`), and junk package names (`util`, `utils`, `helper`, `helpers`, `misc`). |
| `no_bare_error_compare` | *(Go error evidence)* | Rejects `err == ErrX` / `err != ErrX` (non-nil) and direct error type assertions `err.(*MyErr)` in favor of `errors.Is` and `errors.As`. |
| `no_ignored_rows_err` | *(Go DB reliability)* | Rejects `for rows.Next()` loops on any cursor exposing `Next() bool` + `Err() error` unless `rows.Err()` is checked in the same function. |

---

## 2. Architecture, DDD & Watermill EDA Rules (`rules.Architecture()`)

| Rule | Architectural Principle | Summary |
|---|---|---|
| `no_layer_violation` | Clean / Hexagonal MVC inward dependency rule | Rejects `domain/` importing `app`/`usecase`/`ports`/`adapters`/`interface`/`infrastructure`/`service`, `net/http`, HTTP frameworks, DB drivers, gRPC, or Watermill; rejects `app`/`usecase` importing `ports`/`adapters`/`interface`/`infrastructure`/`service`, `net/http`, HTTP frameworks, DB drivers, or gRPC; rejects `ports`/`interface` importing `adapters`/`infrastructure`. |
| `no_adapter_ctor_outside_composition` | `anti-slop-effect/no-service-constructor-imports` | Rejects calling `New*` constructors from imported `adapters` or `infrastructure` packages outside composition roots (`cmd/`, `service/`, `bootstrap/`, `wire/`, `package main`, or `*_test.go`). |
| `no_context_in_struct` | Idiomatic Go request scoping | Rejects storing `context.Context` as a struct field (unless documented with `// SAFETY:` on a dedicated message envelope). Pass `ctx` as the first method argument. |
| `no_http_status_in_inner_layer` | Clean MVC transport isolation | Rejects `http.Status*` references or `HTTPStatus`/`HttpStatus` mappers inside `domain/`, `app/`, or `usecase/`. Translate domain/`SlugError` errors to HTTP codes strictly inside `ports/http`. |
| `no_deprecated_watermill` | Standardized Watermill event contracts | Rejects deprecated Watermill APIs (`AddNoPublisherHandler`, `cqrs.NewFacade`, `cqrs.NewCommandBus`, `cqrs.NewEventBus`, `cqrs.NewCommandProcessor`, `cqrs.NewEventProcessor`, `cqrs.ProtobufMarshaler`) and flags `message.NewMessage(...)` inside functions that already have a `ctx context.Context` parameter (use `message.NewMessageWithContext(ctx, ...)`). |

---

## 3. Network Performance & Transport Security Rules (`rules.NetworkSecurity()`)

| Rule | Risk Mitigated | Summary |
|---|---|---|
| `no_unbounded_http_server` | Slowloris & stuck-socket DoS | Rejects `http.ListenAndServe*`, Gin `(*Engine).Run*`, and `&http.Server{}` literals omitting `ReadHeaderTimeout` in non-test code. |
| `no_default_http_client` | Hung goroutines & connection churn (`MaxIdleConnsPerHost: 2`) | Rejects `http.DefaultClient`, `http.Get`/`Post`/`PostForm`/`Head`, and direct use of `http.DefaultTransport` (allows `http.DefaultTransport.(*http.Transport).Clone()`). |
| `no_insecure_grpc` | Plaintext RPC exposure | Rejects `insecure.NewCredentials()` and `grpc.WithInsecure()` in production code unless documented with `// SAFETY:` (e.g., localhost mTLS sidecar). |
| `no_runtime_perf_footgun` | Cgroup throttling, STW GC pauses, HTTP/2 breakage | Rejects `runtime.GOMAXPROCS(runtime.NumCPU())`, `runtime.ReadMemStats(...)` (use lock-free `runtime/metrics`), and manual `Transfer-Encoding: chunked` header writes (violates RFC 9113). |
| `no_insecure_tls_or_cors` | MITM & CORS credential theft | Rejects `tls.Config{InsecureSkipVerify: true}`, weak TLS `MinVersion` (`SSL30`/`TLS10`/`TLS11`), and combining `Access-Control-Allow-Origin: *` with `Access-Control-Allow-Credentials: true`. |
| `no_raw_error_response` | SQL/driver internal info leak | Rejects passing raw `err.Error()` into `http.Error(...)` or 5xx HTTP responses. Log wrapped errors server-side and return static safe messages or `SlugError` slugs. |

---

## 4. Violation & Idiomatic-Fix Examples

### `no_any_contract` & `no_unsafe_map_bag`

```go
// REJECTED
type EventPayload = any
func Publish(ctx context.Context, meta map[string]any, payload any) error { ... }

// ACCEPTED: typed contracts and generic constraints
type OrderPlaced struct {
	OrderID    string `json:"order_id"`
	TotalCents int64  `json:"total_cents"`
}

func Publish[E DomainEvent](ctx context.Context, meta map[string]string, event E) error { ... }
```

### `no_widen_then_assert` & `require_safety_comment`

```go
// REJECTED: discards concrete evidence then asserts back
var boxed any = order
restored := boxed.(Order)

// REJECTED: chained assertion
target := raw.(fmt.Stringer).(Order)

// REJECTED: unchecked single-value assertion without SAFETY invariant
val := raw.(Order)

// ACCEPTED: safe comma-ok at boundary
val, ok := raw.(Order)
if !ok {
	return ErrInvalidPayload
}

// ACCEPTED: unavoidable invariant documented immediately before assertion
// SAFETY: handler registry guarantees OrderHandler receives *Order from proto decoder.
val := raw.(*Order)
```

### `no_reflect_dispatch`

```go
// REJECTED: ad-hoc runtime type narrowing on any
func handle(raw any) error {
	switch v := raw.(type) {
	case string:
		return processName(v)
	}
	return nil
}

// ACCEPTED: decode at I/O boundary into concrete types or sealed domain interfaces
type DomainEvent interface {
	EventName() string
	isDomainEvent() // sealed within domain package
}
```

### `no_mock_framework`

```go
// REJECTED
import "github.com/stretchr/testify/mock"
import "go.uber.org/mock/gomock"

// ACCEPTED: faithful in-memory fake implementing a narrow consumer interface
type memoryOrderRepo struct {
	mu     sync.RWMutex
	orders map[string]domain.Order
}
```

### `no_slop_symbol_names`

```go
// REJECTED
package utils
type UserShape struct{}
type SessionManager struct{}
type DateHelper struct{}

// ACCEPTED: Ubiquitous Language role names
package session
type RefreshToken struct{}
type RotationPolicy struct{}
```

### `no_bare_error_compare` & `no_ignored_rows_err`

```go
// REJECTED
if err == pgx.ErrNoRows { return ErrNotFound }
if pgErr, ok := err.(*pgconn.PgError); ok { ... }

for rows.Next() {
	// missing rows.Err() check!
}

// ACCEPTED
if errors.Is(err, pgx.ErrNoRows) { return ErrNotFound }
var pgErr *pgconn.PgError
if errors.As(err, &pgErr) { ... }

for rows.Next() {
	if err := rows.Scan(&row.ID); err != nil {
		return nil, err
	}
}
if err := rows.Err(); err != nil {
	return nil, err
}
```

### `no_layer_violation`, `no_adapter_ctor_outside_composition`, & `no_http_status_in_inner_layer`

```go
// REJECTED inside internal/orders/app/command/place_order.go
import (
	"net/http"
	"myrepo/internal/orders/adapters/postgres"
)
func NewPlaceOrderHandler(pool *pgxpool.Pool) {
	repo := postgres.NewOrderRepository(pool) // adapter ctor outside composition root!
	_ = http.StatusConflict                   // HTTP status leaked into app layer!
}

// ACCEPTED: app depends on domain interface; wired only in internal/orders/service/application.go
func NewPlaceOrderHandler(repo domain.OrderRepository) decorator.CommandHandler[PlaceOrder] { ... }
```

### `no_deprecated_watermill`

```go
// REJECTED
router.AddNoPublisherHandler("on_order", "orders", sub, handleOrder)
facade, _ := cqrs.NewFacade(cfg)
msg := message.NewMessage(watermill.NewUUID(), payload) // when ctx context.Context is in scope!

// ACCEPTED
router.AddConsumerHandler("on_order", "orders", sub, handleOrder)
bus, _ := cqrs.NewEventBusWithConfig(pub, busCfg)
msg := message.NewMessageWithContext(ctx, watermill.NewUUID(), payload)
```

### `no_unbounded_http_server`, `no_default_http_client`, & `no_runtime_perf_footgun`

```go
// REJECTED
_ = http.ListenAndServe(":8080", handler)
_, _ = http.Get("https://api.example.com/items")
runtime.GOMAXPROCS(runtime.NumCPU())
runtime.ReadMemStats(&ms)
w.Header().Set("Transfer-Encoding", "chunked")

// ACCEPTED
srv := &http.Server{
	Addr:              ":8080",
	Handler:           handler,
	ReadHeaderTimeout: 5 * time.Second,
	ReadTimeout:       15 * time.Second,
	IdleTimeout:       90 * time.Second,
}
// SAFETY: net/http guarantees http.DefaultTransport is *http.Transport at package init.
transport := http.DefaultTransport.(*http.Transport).Clone()
transport.MaxIdleConnsPerHost = 64
client := &http.Client{Timeout: 10 * time.Second, Transport: transport}
```

### `no_insecure_grpc` & `no_insecure_tls_or_cors`

```go
// REJECTED
conn, _ := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
tlsCfg := &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS10}
w.Header().Set("Access-Control-Allow-Origin", "*")
w.Header().Set("Access-Control-Allow-Credentials", "true")

// ACCEPTED
tlsCfg := &tls.Config{MinVersion: tls.VersionTLS13}
conn, _ := grpc.NewClient(addr, grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg)))
w.Header().Add("Vary", "Origin")
w.Header().Set("Access-Control-Allow-Origin", allowedOrigin)
w.Header().Set("Access-Control-Allow-Credentials", "true")
```

---

## 5. Companion Formatting & `golangci-lint` Rules

Pair `antislop-go` with [`templates/.golangci.yml`](../templates/.golangci.yml) to cover readability spacing and Go-standard mechanical checks without duplicating existing tools:

- **Readable spacing (Go analog of `require-readable-spacing`)**: enforce `gofumpt` + `whitespace` + `nlreturn` (or `wsl_v5`) so block boundaries, early returns, and top-level declarations stay consistently spaced.
- **Exhaustiveness & resource safety**: `exhaustive`, `sqlclosecheck`, `bodyclose`, `rowserrcheck`, `nilnil`, `errcheck`, `errorlint`, `wrapcheck`.
- **No hidden global init**: `gochecknoinits` (composition roots wire everything explicitly).
- **Structured logging hygiene**: `sloglint` (enforce `log/slog` key-value discipline, context-aware `InfoContext`/`ErrorContext`).
- **Additional module-specific bans**: customize `depguard` and `forbidigo` in `.golangci.yml` to lock down your exact Go module prefix and banned legacy packages.
