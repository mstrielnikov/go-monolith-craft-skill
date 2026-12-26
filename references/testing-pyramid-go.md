# Testing Pyramid for Go DDD & Event-Driven Backends

Never rely on mocking frameworks (`gomock`, `testify/mock`, `gomonkey`) or brittle `time.Sleep` waits. Build fast, deterministic, parallel, `-race`-clean tests across four well-defined layers.

---

## 1. Test Pyramid & Parallelism Discipline

Every test package MUST pass under:

```bash
go test -race -count=1 ./...
```

Call `t.Parallel()` by default in unit, repository contract, and isolated event tests. Isolate parallel DB tests by generating unique per-test IDs (`uuid.NewString()` / `RelativeDate`) rather than truncating shared tables.

**Ponytail KISS Testing Rule:** every new non-trivial change (a branch, loop, parser, money calculation, auth/security check, data write, or bug fix) leaves **at least one focused test that fails when it breaks**. Optimize for high-signal regression protection, never filler tests on trivial getters or arbitrary coverage percentages.

---

## 2. Layer 1: Pure Domain & Application Unit Tests

### Domain Tests (`internal/<context>/domain/<aggregate>/*_test.go`)
- Test all aggregate invariants, state transitions, closed struct-enum parsers, `IsZero()` guards, and domain error types with **zero** mocks, **zero** database, and **zero** network.
- Verify **immutability on failure**: when a method like `UpdateContent` or `ScheduleTraining` returns an error, assert the aggregate's prior fields were NOT mutated.
- Verify **no pointer aliasing**: after `Publish(now)` followed by `UpdateContent(..., later)`, assert `*PublishedAt` still equals `now`.
- When asserting equality on aggregates with unexported fields, use `google/go-cmp` with `cmp.AllowUnexported(domain.Training{})` (or assert via getters).

### Application / Command Handler Tests (`internal/<context>/app/command/*_test.go`)
- Inject tiny, hand-written **in-memory fakes** or stubs implementing the narrow consumer interfaces (e.g., `memoryHourRepo`, `fixedClock`, `fixedIDGenerator`, `recordingEventPublisher`).
- Test security-critical transaction boundaries explicitly: e.g., if a token-reuse handler revokes a session family and returns `ErrUnauthorized`, assert the **successor token is actually revoked** in the fake/DB after the call returns!

---

## 3. Layer 2: Repository Behavioral Contract Tests

Whenever you maintain both an in-memory fake (`adapters/memory`) and a production repository (`adapters/postgres` / `adapters/mysql` / `adapters/firestore`), run the **exact same contract test suite** against every implementation (pattern from `wild-workouts-go-ddd-example/internal/trainer/adapters/hour_repository_test.go`):

```go
func TestHourRepositoryContract(t *testing.T) {
	t.Parallel()
	repos := []struct {
		name string
		new  func(t *testing.T) hour.Repository
	}{
		{name: "memory", new: newMemoryHourRepo},
		{name: "postgres", new: newPostgresHourRepo}, // skips only if TEST_DATABASE_URL unset in local fast mode
	}

	for _, tc := range repos {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			t.Run("update_and_rehydrate", func(t *testing.T) { testUpdateHour(t, tc.new(t)) })
			t.Run("rollback_on_callback_error", func(t *testing.T) { testRollbackOnError(t, tc.new(t)) })
			t.Run("concurrent_update_exactly_one_wins", func(t *testing.T) { testConcurrentUpdate(t, tc.new(t)) })
		})
	}
}
```

### Mandatory Repository Contract Cases
1. **Round-trip persistence & rehydration** (`Unmarshal*FromDatabase` preserves every field, timestamp truncated to DB precision).
2. **Rollback on callback error** (returning an error from `updateFn` leaves persisted state unchanged).
3. **Concurrency / race safety**: spawn 20 concurrent goroutines attempting to claim/schedule the same aggregate slot; assert **exactly 1** succeeds and 19 fail with the domain conflict error.
4. **Authorization / anti-IDOR** (when repository takes an actor `User`, verify unauthorized actors receive `ForbiddenError`).
5. **Normalization parity** (memory and Postgres behave identically on email case-folding, conflict error mapping, and `ErrNotFound`).

---

## 4. Layer 3: Event-Driven & Watermill Testing

### Deterministic In-Process CQRS / Router Tests (`pubsub/gochannel`)
Use `gochannel.NewGoChannel` with `BlockPublishUntilSubscriberAck: true` for deterministic, sleep-free functional tests of event flows:

```go
pubSub := gochannel.NewGoChannel(gochannel.Config{
	BlockPublishUntilSubscriberAck: true,
	Persistent:                     true,
}, watermill.NewCaptureLogger())
```

*(Warning: with `BlockPublishUntilSubscriberAck: true`, a handler must never publish back to its own subscribe topic before returning, or it will deadlock.)*

### Watermill Testing Rules
1. **Never use `time.Sleep` to wait for router startup**: launch `go router.Run(ctx)` (or `go fwd.Run(ctx)`) and block on `<-router.Running()` / `<-fwd.Running()` before publishing test messages.
2. **Verify Ack/Nack explicitly in processor unit tests**: push a constructed `*message.Message` through a stub subscriber and `select` on `<-msg.Acked()` / `<-msg.Nacked()` with a bounded timeout.
3. **Verify bus contracts without a router**: inject a mutex-protected recording `Publisher` stub into `CommandBus` / `EventBus` and assert topic naming, `name` metadata, `correlation_id`, `published_at`, and `msg.Context()`.
4. **Prove idempotency with `middleware.Duplicator`**: wrap event handlers in `middleware.Duplicator` in test pipelines so every message executes twice — catching non-idempotent side effects immediately.
5. **Verify resilience with `middleware.RandomFail` & `PoisonQueue`**: assert that transient errors retry, `middleware.Permanent(err)` skips retries straight to poison queue, and panics are caught by `middleware.Recoverer` and routed properly.
6. **Test custom Pub/Sub adapters with `pubsub/tests.TestPubSub`**: any custom `Publisher`/`Subscriber` implementation MUST pass Watermill's standard compliance suite (`TestPubSub`) and `-race` stress mode (`TestPubSubStressTest`).
7. **Test Transactional Outbox (`forwarder`)**: pair two independent `GoChannel` instances (`in` simulating SQL outbox, `out` simulating broker) or a real Postgres `watermill-sql` container; verify rolled-back DB transactions emit **zero** messages and committed transactions forward an exact `receivedMsg.Equals(expectedMsg)` payload with preserved metadata and UUID.

---

## 5. Layer 4: Black-Box Service Component Tests & HTTP Contracts

- Expose `service.NewComponentTestApplication(ctx, ...)` alongside `service.NewApplication(ctx, ...)` so component tests wire real HTTP/gRPC ports, real CQRS handlers, real domain logic, real (or containerized) DB, and in-memory fakes only for external sibling services (`TrainerServiceFake`, `UserServiceFake`).
- Test HTTP error responses (`httperr`) with a real **`httptest.NewServer`** (not only `httptest.ResponseRecorder`) when verifying header/status ordering (`Content-Type: application/json` must not be frozen before status code is set).
- Keep full multi-service E2E tests as a thin smoke layer (1–3 happy-path flows verifying auth, network wiring, and cross-service contracts).
