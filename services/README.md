# Go gRPC GraphQL Microservices

> A service-oriented e-commerce backend built with Go, gRPC, GraphQL, and independently owned data stores.

It is being rebuilt and extended as a practical microservices system: GraphQL provides one client-friendly API, while each business capability runs as an independently deployable Go service.

## What we are building

We are building the backend for a small e-commerce platform with three core domains:

- **Accounts** — create and retrieve customers.
- **Catalog** — manage and search products.
- **Orders** — create orders for an account, validate products, and calculate totals.

The system deliberately separates business ownership. An account service owns account data; a catalog service owns product data; and an order service owns order data. Services do not reach into one another’s databases. They communicate through explicit gRPC contracts.

GraphQL acts as the system’s API gateway. It translates client queries and mutations into gRPC calls and combines responses when a request crosses service boundaries. This keeps the public API convenient without coupling clients to internal service implementations.

## Architecture

```mermaid
---
config:
  theme: dark
  layout: dagre
  fontFamily: "'Merriweather Variable', serif"
---
flowchart TD
  Client[Client] --> Gateway[GraphQL Gateway]
  Gateway -->|gRPC| Account[Account Service]
  Gateway -->|gRPC| Catalog[Catalog Service]
  Gateway -->|gRPC| Order[Order Service]
  Gateway -->|gRPC| Cart[Cart Service]
  Cart --> RedisCart[(Redis carts)]
  Gateway -->|gRPC| Payment[Payment Service]
  Payment --> PGP[(Postgres payments)]
  Payment -->|PaymentIntents API| Stripe[Stripe]
  Stripe -->|signed webhook| Payment
  Payment -->|gRPC mark paid| Order

  Order -->|gRPC verify user| Account
  Order -->|gRPC reserve / release stock| Catalog

  Account --> PGA[(Postgres accounts)]
  Catalog --> Redis[(Redis cache)]
  Redis -.->|on cache miss| PGC[(Postgres catalog)]
  Order --> PGO[(Postgres orders)]

  Order -->|outbox relay| KafkaTopic{{Kafka topic orders}}
  KafkaTopic --> NotifConsumer[Notification Consumer]

  NotifConsumer -->|enqueue task| RMQ{{RabbitMQ send-email queue}}
  RMQ --> EmailWorker[Email Worker]
  EmailWorker -->|SMTP| Mail[SMTP: Mailpit locally]

  Account -.->|/metrics| Prometheus[(Prometheus)]
  Catalog -.->|/metrics| Prometheus
  Order -.->|/metrics| Prometheus
  Prometheus --> Grafana[Grafana Dashboards]
```

## Request flow

### Reading data

1. A client sends a GraphQL query to the gateway.
2. The gateway calls the appropriate service over gRPC.
3. The service reads from its own datastore, using Redis to accelerate catalog reads.
4. The gateway maps the gRPC response into the GraphQL response shape.

For example, a `products` query is handled by the catalog service. A cache hit returns quickly from Redis; a cache miss reads from Postgres (full-text search via a `tsvector` column) and can then refresh the cache.

### Shopping and checkout

1. The client creates a cart (`cartCreate`) and keeps its ID, e.g. in a cookie. Carts live in Redis and expire 30 days after last use.
2. `cartAddItem` adds a size (SKU). The gateway checks the size exists and has stock, as an early, friendly check.
3. `checkout` (signed in) sends the cart lines to the order service.
4. The order service verifies the account, then asks the catalog to **reserve stock** for a new order ID.
5. The catalog locks each size row (`SELECT ... FOR UPDATE`, in SKU order to avoid deadlocks), checks stock, decrements it and records the reservation with the price, all in one transaction. Either every line is reserved or none is. Reserving again with the same order ID returns the original reservation, so retries never take stock twice.
6. The order is saved as `PENDING` with prices in cents. If saving fails, the stock is released again.
7. The gateway deletes the cart.

### Paying

1. `payOrder(orderId)` asks the payment service for a Stripe PaymentIntent for the order total (idempotency key `order-<id>`, so retries never create a second one). The browser gets the client secret and publishable key for Stripe.js.
2. Stripe.js collects the card. The browser never tells us "it worked": only Stripe can.
3. Stripe calls `POST /webhooks/stripe` (port 8090). The signature (HMAC-SHA256 of the raw body with the endpoint secret, 5-minute window) is checked before anything is trusted.
4. On `payment_intent.succeeded` the amount and currency are compared with the order; a mismatch is never fulfilled. Then the order is marked `PAID`. Each event ID is recorded, so Stripe's repeated deliveries are harmless; if the order service is down the webhook returns 500 and Stripe retries.
5. Orders not paid within 30 minutes are cancelled and their stock released. If money arrives for an order that was already cancelled, it is refunded automatically.

Locally, `stripe-mock` (Stripe's official API mock) stands in for Stripe, so no account is needed. To use real Stripe test mode, put your test keys in `.env` and forward webhooks with the Stripe CLI (see `.env.example`). Live keys are refused.

Orders move `PENDING -> PAID -> SHIPPED -> DELIVERED`. `PENDING` and `PAID` orders can be cancelled, which releases their stock (also idempotent). Status changes are compare-and-set on the old status, so two concurrent updates cannot both apply.

### Email notifications

1. Every order change writes an event to an `outbox` table **in the same transaction** as the change (transactional outbox), so an event exists exactly when its change was committed.
2. A relay in the order service publishes outbox rows to the Kafka topic `orders` (keyed by order ID, so one order's events stay in order) and marks them published. If Kafka is down, events wait in the table and go out when it is back.
3. The notification consumer (Kafka consumer group `notifications`) decides which events deserve an email: paid, shipped, delivered, and cancelled-after-payment. It puts an email task on the RabbitMQ quorum queue `send-email` and commits the Kafka offset only after RabbitMQ confirmed the task.
4. The email worker renders HTML + text from templates and sends over SMTP. It acks only after sending; failures are retried, and after 5 deliveries a task moves to `send-email.dead`.

Every hop is at-least-once. The worker skips task IDs it already sent while running; across restarts a rare duplicate email is possible. Locally, Mailpit catches all mail at http://localhost:8025 and RabbitMQ's UI is at http://localhost:15672.

## Service responsibilities

| Component | Responsibility | Data/API boundary |
| --- | --- | --- |
| GraphQL Gateway | Public API, validation, response composition | GraphQL over HTTP; gRPC clients internally |
| Account Service | Account creation and account lookup | Account gRPC API; PostgreSQL accounts |
| Catalog Service | Sneakers with sizes, stock and images; categories; full-text search and pagination | Catalog gRPC API; Redis and PostgreSQL catalog |
| Order Service | Checkout, totals in cents, order history and status lifecycle | Order gRPC API; PostgreSQL orders |
| Payment Service | Stripe PaymentIntents, signed webhooks, refunds for cancelled orders | Payment gRPC API + webhook HTTP; PostgreSQL payments |
| Cart Service | Guest carts (SKU -> quantity) with expiry and limits | Cart gRPC API; Redis |
| Notification Consumer | Turn order events into email tasks | Kafka consumer group; RabbitMQ producer with confirms |
| Email Worker | Render and deliver queued emails | RabbitMQ consumer (manual ack, dead-letter after 5 tries); SMTP |
| Prometheus/Grafana | Metrics collection and dashboards | `/metrics` endpoints |

## Repository structure

```text
.
├── account/                 # Account microservice
├── catalog/                 # Catalog microservice
├── cart/                    # Cart microservice (Redis)
├── order/                   # Order microservice
├── payment/                 # Payment microservice (Stripe)
├── graphql/                 # GraphQL gateway and resolvers
│   ├── cmd/main.go          # Gateway process entry point
│   ├── schema.graphql       # Public GraphQL contract
│   └── *_resolver.go        # GraphQL-to-gRPC orchestration
├── docker-compose.yaml      # Local infrastructure and services
├── go.mod
└── README.md
```

Each service folder represents a separate runtime boundary. It may live in the same repository for convenient development, but it must be buildable, testable, deployable, and restartable independently.

## Current implementation status

The repository currently contains the core synchronous order path:

- The GraphQL schema defines accounts, products, orders, pagination, and mutations.
- The gateway process is defined under `graphql/cmd` and listens on port `8080`.
- Account and catalog services provide the gRPC dependencies used by the order service.
- The order service includes its protobuf contract, gRPC server/client, PostgreSQL repository, migration, validation, and total calculation.
- The GraphQL gateway is wired to account, catalog, and order clients for the account/product queries and create mutations.

The architecture diagram describes the intended complete system. Redis, Kafka, RabbitMQ, Prometheus, Grafana, inventory processing, notifications, and the email worker are still planned platform components. The current order implementation persists a price snapshot so later catalog changes do not rewrite order history; event publishing and stock reservation remain future work.

## Design principles

- **Database ownership:** a service never reads another service’s database directly.
- **Explicit contracts:** gRPC protobuf definitions are the boundary between services.
- **Thin gateway:** GraphQL translates and composes; domain rules remain inside services.
- **Synchronous core, asynchronous side effects:** order validation and persistence happen in the request; inventory and notifications react to events.
- **Independent operation:** every microservice should have its own configuration, server lifecycle, health checks, tests, and deployable image.
- **Observable behavior:** services expose metrics so latency, errors, cache performance, and event processing can be monitored.

## Reference


- [GraphQL](https://graphql.org/)
- [gRPC](https://grpc.io/)
- [Protocol Buffers](https://protobuf.dev/)
