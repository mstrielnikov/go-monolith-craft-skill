# antislop-go

Opinionated `go/analysis` static analyzers that reject low-evidence Go types, reflection/mocking shortcuts, silent database/error bugs, and Clean/Hexagonal/DDD/Watermill architectural violations.

**Vendored ownership:** copy this directory into your repository (e.g., `tools/antislop-go/`), read the rules, run its test suite, and tailor rules to your team's policy.

## Quick Start

Run the analyzer's own test suite:

```bash
go test -race ./...
```

Run all rules (generic + architecture) against your target module using Go's native `-vettool` (fastest, uses Go's build cache) or directly:

```bash
go build -o ../../bin/antislop ./cmd/antislop
(cd ../.. && go vet -vettool=./bin/antislop ./...)
```

Or run directly with rule-group filtering (`all`, `generic`, `architecture`, or `netsec`):

```bash
../../bin/antislop -group=netsec ../../...
```

## Rule Groups

### Generic (`rules.Generic()`)
- `no_any_contract` — rejects `any`/`interface{}` in function signatures, struct fields, and type aliases (generic `[T any]` constraints and `sql.Scanner` remain allowed).
- `no_unsafe_map_bag` — rejects `map[K]any`, `map[K]interface{}`, and `map[any]V`.
- `no_widen_then_assert` — rejects widening a concrete local value to `any` and later asserting it back.
- `require_safety_comment` — bans chained type assertions (`x.(A).(B)`) and requires `// SAFETY:` or `// INVARIANT:` on single-value (panicking) type assertions and `unsafe.*` operations.
- `no_reflect_dispatch` — rejects `reflect` imports in non-test code (unless justified with `// SAFETY:`) and ad-hoc `switch v.(type)` over `any`.
- `no_mock_framework` — rejects `gomock`, `testify/mock`, and monkey-patching packages in favor of real interface seams and in-memory fakes.
- `no_slop_symbol_names` — rejects `shape` in locally owned identifiers, vague placeholder type suffixes (`Helper`, `Util`, `Manager`, `Misc`), and junk package names (`utils`, `helpers`, `misc`).
- `no_bare_error_compare` — rejects `err == ErrX` / `err != ErrX` and `err.(*MyErr)` in favor of `errors.Is` and `errors.As`.
- `no_ignored_rows_err` — rejects `for rows.Next()` loops that never check `rows.Err()`.

### Architecture, DDD & Watermill EDA (`rules.Architecture()`)
- `no_layer_violation` — enforces Clean/Hexagonal inward dependencies (`domain` pure, `app`/`usecase` isolated from transports & DB drivers, `ports`/`interface` isolated from `adapters`/`infrastructure`).
- `no_adapter_ctor_outside_composition` — restricts concrete `adapters`/`infrastructure` `New*` calls to composition roots (`cmd/`, `service/`, `bootstrap/`, `wire/`, `main`, tests).
- `no_context_in_struct` — rejects storing `context.Context` as a struct field.
- `no_http_status_in_inner_layer` — rejects HTTP status codes or `HTTPStatus` helpers inside `domain`, `app`, or `usecase`.
- `no_deprecated_watermill` — rejects deprecated Watermill APIs (`AddNoPublisherHandler`, `cqrs.NewFacade`, non-`WithConfig` CQRS constructors, `ProtobufMarshaler`) and `message.NewMessage` where a `context.Context` is in scope.

### Network Performance & Transport Security (`rules.NetworkSecurity()`)
- `no_unbounded_http_server` — rejects `http.ListenAndServe*`, Gin `(*Engine).Run*`, and `http.Server{}` literals missing `ReadHeaderTimeout`.
- `no_default_http_client` — rejects `http.DefaultClient`, package-level `http.Get`/`Post`/`PostForm`/`Head`, and uncloned `http.DefaultTransport`.
- `no_insecure_grpc` — rejects `insecure.NewCredentials()` and `grpc.WithInsecure()` unless justified with `// SAFETY:`.
- `no_runtime_perf_footgun` — rejects `runtime.GOMAXPROCS(runtime.NumCPU())`, `runtime.ReadMemStats(...)`, and manual `Transfer-Encoding: chunked` headers.
- `no_insecure_tls_or_cors` — rejects `tls.Config{InsecureSkipVerify: true}`, weak TLS `MinVersion` (`< TLS 1.2`), and wildcard `Access-Control-Allow-Origin: *` paired with `Access-Control-Allow-Credentials: true`.
- `no_raw_error_response` — rejects leaking raw `err.Error()` strings into `http.Error` or 5xx HTTP error responses.
