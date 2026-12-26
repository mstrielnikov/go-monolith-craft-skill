# Standardized Event-Driven Architecture & Pub/Sub Contracts (Watermill)

This guide defines the mandatory contracts, message envelopes, topic conventions, middleware pipelines, CQRS wiring, and Transactional Outbox guarantees for Go event-driven backends built on `github.com/ThreeDotsLabs/watermill`.

---

## 1. Core Pub/Sub Contracts

All messaging infrastructure MUST depend on Watermill's minimal broker-agnostic interfaces (`message.Publisher`, `message.Subscriber`) rather than broker SDKs (Kafka, RabbitMQ, NATS, Redis Streams, SQL Pub/Sub):

```go
type Publisher interface {
	Publish(topic string, messages ...*message.Message) error
	Close() error
}

type Subscriber interface {
	Subscribe(ctx context.Context, topic string) (<-chan *message.Message, error)
	Close() error
}
```

### Message Contract Rules
1. **Context propagation is mandatory**: always construct outbound messages with `message.NewMessageWithContext(ctx, watermill.NewUUID(), payload)` (or `watermill.NewULID()` when time-sortable IDs help debugging) — **never** `message.NewMessage(...)` when a `ctx` is in scope, or OpenTelemetry spans and cancellation deadlines are lost.
2. **Single-publish immutability**: publishers may mutate `msg.Metadata`. Never reuse a `*message.Message` across multiple `Publish` calls; clone via `msg.CopyWithContext()` (or `msg.Copy()` when intentionally detaching context).
3. **At-least-once delivery is the baseline assumption**: Watermill subscribers advance offsets only after `msg.Ack()`. Every consumer MUST be **idempotent** (safe to receive the exact same event UUID/payload multiple times).
4. **Never use `InstantAck` on state-mutating consumers**: `middleware.InstantAck` acks *before* handler execution, sacrificing ordering and durability on crash. Reserve it strictly for best-effort fire-and-forget telemetry.
5. **Do not assume multi-message `Publish` atomicity**: calling `Publish(topic, m1, m2)` is not atomic across most brokers. When multiple events must commit atomically with DB state, use the Transactional Outbox (`forwarder`).

---

## 2. Standardized Event & Command Contracts

### Naming & Schema Rules
- **Events** describe immutable facts in **past tense**: `OrderPlaced`, `TrainingScheduled`, `PaymentCaptured`, `SessionRevoked`.
- **Commands** express single-owner intent in **imperative tense**: `ReserveInventory`, `ScheduleTraining`, `SendWelcomeEmail`.
- **Explicit Event/Command Structs (No `map[string]any`)**: define versioned, strongly typed Go structs (JSON) or Protobuf messages (`google.golang.org/protobuf`) with explicit schema headers:

```go
type EventHeader struct {
	ID            string    `json:"id"`
	PublishedAt   time.Time `json:"published_at"`
	IdempotencyKey string   `json:"idempotency_key,omitempty"`
}

type OrderPlaced struct {
	Header     EventHeader `json:"header"`
	OrderID    string      `json:"order_id"`
	CustomerID string      `json:"customer_id"`
	TotalCents int64       `json:"total_cents"`
	Currency   string      `json:"currency"`
}
```

### Standardized Metadata Keys
Stamp and propagate a consistent metadata contract across every message hop:

| Metadata Key | Owner / Setter | Purpose |
|---|---|---|
| `name` | `cqrs.CommandEventMarshaler` | Canonical event/command type name for routing without decoding payload |
| `correlation_id` | HTTP/gRPC entry point + `middleware.CorrelationID` | End-to-end distributed trace/correlation across sync + async hops |
| `causation_id` | `OnPublish` / `OnSend` hook | Immediate parent message UUID that triggered this event/command |
| `published_at` | `OnPublish` / `OnSend` hook (RFC3339Nano UTC) | Audit/lag observability |
| `partition_key` | `CommandEventMarshalerDecorator` (optional) | Aggregate ID for ordered Kafka/NATS partitioning |
| `reason_poisoned`, `topic_poisoned`, `handler_poisoned`, `subscriber_poisoned` | `middleware.PoisonQueue` | Dead-letter diagnostics and automated requeue routing |
| `_watermill_delayed_until`, `_watermill_delayed_for`, `_watermill_requeuer_retries` | `components/delay` & `components/requeuer` | Delayed retry scheduling |

### Standardized Topic & Consumer Group Naming
Choose **one** of two explicit topologies per bounded context and enforce it via `GeneratePublishTopic` / `GenerateSubscribeTopic`:

1. **Topic-per-event / Topic-per-command** (default when strict cross-event ordering is not required):
   - Events: `events.<bounded_context>.<EventName>` (or `events.<EventName>` with `cqrs.NamedStruct` / `cqrs.StructName`).
   - Commands: `commands.<bounded_context>.<CommandName>`.
   - Poison queue: `poison.<service_name>` (or `events.poison`).
   - Use `cqrs.EventProcessor` (each handler gets its own consumer group named after `HandlerName()`).
2. **Single Aggregate-Stream Topic for Strict Ordering** (e.g., `OrderCreated` must always be processed before `OrderPaid` and `OrderShipped`):
   - Publish all aggregate events to one topic (`events.<bounded_context>.<aggregate>`) partitioned by `AggregateID` (stamped via `cqrs.CommandEventMarshalerDecorator`).
   - Consume with **`cqrs.EventGroupProcessor`** (`AddHandlersGroup(groupName, handlers...)`) so one consumer group processes all event types in partition order!
   - **Rule**: never register two handlers for the *same* event type inside one `EventGroupProcessor` group (if the second fails, the message nacks and re-runs the first).
   - **Rule**: treat `HandlerName()` / `groupName` as a **permanent infrastructure identifier** — renaming it creates a brand-new consumer group and triggers redelivery.

---

## 3. Canonical Watermill Router & Middleware Ordering

In Watermill, the **first** middleware registered executes **outermost** (first before handler, last after handler). Register router middlewares in this exact canonical order unless a documented exception applies:

```go
router, err := message.NewRouter(message.RouterConfig{
	CloseTimeout: 30 * time.Second,
}, logger)
if err != nil {
	return nil, err
}

// 1. Outermost: propagate correlation_id from incoming to all produced messages
router.AddMiddleware(middleware.CorrelationID)

// 2. Metrics: measure final end-to-end handler outcome & latency (always pass a non-global prometheus.NewRegistry())
metricsBuilder := metrics.NewPrometheusMetricsBuilder(customRegistry, serviceName, "watermill")
metricsBuilder.AddPrometheusRouterMetrics(router)

// 3. PoisonQueue: catches errors ONLY AFTER Retry exhausts (or Permanent errors)
poisonQueue, err := middleware.PoisonQueue(poisonPublisher, "poison."+serviceName)
if err != nil {
	return nil, err
}
router.AddMiddleware(poisonQueue)

// 4. Retry: exponential backoff for transient errors; resets child Timeout ctx per attempt
// Skip immediate retries when a per-handler circuit breaker is already open (gobreaker.ErrOpenState).
router.AddMiddleware(middleware.Retry{
	MaxRetries:          3,
	InitialInterval:     200 * time.Millisecond,
	MaxInterval:         5 * time.Second,
	Multiplier:          2,
	RandomizationFactor: 0.2,
	ResetContextOnRetry: true, // REQUIRED whenever Timeout is inner to Retry!
	ShouldRetry: func(params middleware.RetryParams) bool {
		return !errors.Is(params.Err, gobreaker.ErrOpenState)
	},
	Logger: logger,
}.Middleware)

// 5. Per-handler CircuitBreaker (attach on individual handlers via handler.AddMiddleware, NOT globally,
// so one failing downstream cannot trip unrelated handlers; configure IsSuccessful to ignore domain/Permanent errors).

// 6. Timeout: bound each single handler attempt
router.AddMiddleware(middleware.Timeout(10 * time.Second))

// 7. Recoverer: convert panics into Returned Errors so Retry/PoisonQueue/Metrics observe them
router.AddMiddleware(middleware.Recoverer)

// 8. Innermost (optional): Deduplicator backed by distributed ExpiringKeyRepository (Postgres/SQLite/Redis)
// NEVER use NewMapExpiringKeyRepository in multi-node production deployments!
```

### Flow-Control Error Rules Inside Handlers
- **Non-retryable / malformed / domain-impossible error**: wrap with `middleware.Permanent(err)` so `Retry` aborts immediately and sends directly to `PoisonQueue` (do not waste retries on invalid payloads).
- **Rate-limited downstream (HTTP 429 / Retry-After)**: wrap with `middleware.RetryAfter(err, delay)` to honor explicit backoff.
- **Router shutdown**: register `plugin.SignalsHandler` or tie `router.Run(ctx)` to `signal.NotifyContext`. Always wait for `<-router.Running()` before treating the worker as ready (`/health/ready`).
- **Use modern Router registration**: always call `router.AddConsumerHandler(...)` for handlers without outbound messages — never deprecated `AddNoPublisherHandler`.

---

## 4. Modern Watermill CQRS Setup (No Deprecated APIs)

Never use `cqrs.NewFacade`, `cqrs.NewCommandBus`, `cqrs.NewEventBus`, `cqrs.NewCommandProcessor`, `cqrs.NewEventProcessor`, or `cqrs.ProtobufMarshaler` (gogo). Always construct components explicitly using `*WithConfig` constructors and generic typed handlers:

```go
marshaler := cqrs.JSONMarshaler{
	GenerateName: cqrs.StructName, // or cqrs.NamedStruct(cqrs.StructName) for explicit versioned names
}
// For Protobuf contracts, use cqrs.ProtoMarshaler (google.golang.org/protobuf).

eventBus, err := cqrs.NewEventBusWithConfig(outboxPublisher, cqrs.EventBusConfig{
	GeneratePublishTopic: func(params cqrs.GenerateEventPublishTopicParams) (string, error) {
		return "events." + params.EventName, nil
	},
	OnPublish: func(params cqrs.OnEventSendParams) error {
		params.Message.Metadata.Set("published_at", time.Now().UTC().Format(time.RFC3339Nano))
		if corrID := correlationIDFromCtx(params.Message.Context()); corrID != "" {
			middleware.SetCorrelationID(corrID, params.Message)
		}
		return nil
	},
	Marshaler: marshaler,
	Logger:    logger,
})
```

Register consumers with **type-safe generic handlers** (`cqrs.NewCommandHandler[T]`, `cqrs.NewEventHandler[T]`, `cqrs.NewGroupEventHandler[T]`) so handler functions never accept `any`:

```go
handler := cqrs.NewEventHandler(
	"billing.on_order_placed",
	func(ctx context.Context, event *OrderPlaced) error {
		rawMsg := cqrs.OriginalMessageFromCtx(ctx) // access UUID/Metadata when needed
		_ = rawMsg
		return app.Commands.CreateInvoice.Handle(ctx, command.CreateInvoice{
			OrderID:    event.OrderID,
			TotalCents: event.TotalCents,
		})
	},
)
```

### `OnHandle` Hook Invariant
When configuring `CommandProcessorConfig.OnHandle`, `EventProcessorConfig.OnHandle`, or `EventGroupProcessorConfig.OnHandle`:
- `OnHandle` acts as a middleware wrapper: it **MUST** explicitly invoke `return params.Handler.Handle(params.Message.Context(), params.Event)` (or `params.Command`). Forgetting to call `Handle` silently drops every message.

---

## 5. Transactional Outbox Pattern (`components/forwarder`)

**Rule**: NEVER update a database and publish directly to Kafka/RabbitMQ/NATS/PubSub in the same use case ("dual-write bug"). Either DB commit succeeds and broker publish fails (lost event), or broker publish succeeds and DB rolls back (phantom event).

### Mandatory Transactional Outbox Architecture
Use Watermill's `components/forwarder` paired with a transactional SQL publisher (`watermill-sql`):

```text
[Command Handler]
   │
   ├── BEGIN SQL TX
   │     ├── UPDATE domain_table ...
   │     └── EventBus (wrapping forwarder.NewPublisher(sqlTxPublisher))
   │           └── INSERT INTO watermill_outbox (envelope{dest_topic, uuid, payload, metadata})
   └── COMMIT SQL TX   <── Atomic! Both state & event commit or rollback together.
                            │
                            ▼ (Background Daemon: forwarder.Forwarder)
                   [SQL Outbox Subscriber] ──► unwrap envelope ──► [External Broker Publisher]
                                                                    (Kafka / NATS / RabbitMQ / GCP PubSub)
```

### Implementation Rules
1. Wrap the transaction-scoped SQL publisher inside `forwarder.NewPublisher(sqlTxPub, forwarder.PublisherConfig{ForwarderTopic: "outbox_events"})`.
2. Pass that decorated publisher into `cqrs.EventBus` so application/command code remains 100% unaware of the outbox envelope.
3. Run `forwarder.NewForwarder(sqlOutboxSub, externalBrokerPub, logger, forwarder.Config{ForwarderTopic: "outbox_events", HandlerName: "outbox_forwarder"})` as a managed component in your service lifecycle (or dedicated worker binary).
4. Ensure both `forwarder.PublisherConfig.Marshaler` and `forwarder.Config.Marshaler` match (default JSON).
5. Because the outbox row is acked only *after* `externalBrokerPub.Publish` succeeds, delivery is **at-least-once**; downstream consumers still enforce idempotency (e.g., `INSERT ... ON CONFLICT (event_id) DO NOTHING` in a processed-events table inside the consumer's transaction).

---

## 6. Non-Blocking Delayed Requeueing (Avoiding Head-of-Line Blocking)

In-process `middleware.Retry` should handle only **short** transient blips (milliseconds to a few seconds). Long backoff sleeps inside a consumer block partition progress and starve healthy messages.

For longer retries (minutes to hours), combine:
1. `middleware.PoisonQueue` (routes exhausted messages off the hot path),
2. `middleware.DelayOnError` (stamps exponentially growing `_watermill_delayed_until` / `_watermill_delayed_for` metadata), and
3. `components/requeuer.Requeuer` backed by a delay-capable SQL Pub/Sub (PostgreSQL/MySQL via `watermill-sql`), reading `middleware.PoisonedTopicKey` to republish back to the original topic once the delay elapses, with a hard ceiling on `_watermill_requeuer_retries` before parking in a permanent dead-letter topic.

For choosing between Watermill Outbox + Requeuer, **`riverqueue/river`** transactional jobs, crash-durable auth ceremonies, and **`dbos-transact-golang`** for notifications, MFA/OIDC flows, and long-running sagas, see [references/caching-auth-durable-go.md](./caching-auth-durable-go.md). For circuit breakers, bulkheads, and isolated-port Prometheus/OTel metric exporting, see [references/resilience-observability-go.md](./resilience-observability-go.md).
