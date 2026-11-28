# Ecommerce Project — Next.js + Go

A full-stack e-commerce platform: a Next.js storefront and admin on the frontend, and Go microservices (gRPC + GraphQL gateway) on the backend.

> Work in progress. Built in small, reviewable commits.

## Repository layout

```text
.
├── apps/
│   ├── storefront/   # Next.js 16 storefront (based on Saleor Paper, see its LICENSE)
│   └── admin/        # Next.js admin zone under /admin (orders, products, stock, customers)
├── services/         # Go microservices: account, catalog, order + GraphQL gateway (see services/README.md)
├── packages/         # planned: shared UI and API client
└── deploy/           # planned: reverse proxy, monitoring
```

## Running locally

**Storefront** (Node 24, pnpm 10). It runs on the Go backend below (`COMMERCE_BACKEND=go`):

```bash
cd apps/storefront
cp .env.example .env
pnpm install
pnpm dev            # http://localhost:3000/en/default
```

The UI is Saleor's Paper storefront, unchanged. An adapter in `src/lib/go-backend/` answers each Saleor
GraphQL operation from the Go gateway and returns data in Saleor's exact shape, so catalog, bag, sign-in,
account pages and the checkout app all run on Go. Unset `COMMERCE_BACKEND` to point it at Saleor again.

**Trying a real test payment.** The card form needs Stripe test keys (free account, test mode):
put `STRIPE_SECRET_KEY=sk_test_…` and `STRIPE_PUBLISHABLE_KEY=pk_test_…` in `services/.env`, set
`STRIPE_API_URL=` (empty) to bypass `stripe-mock`, run `stripe listen --forward-to localhost:8090/webhooks/stripe`
and put the `whsec_…` it prints in `STRIPE_WEBHOOK_SECRET`, then `docker compose up -d payment`.
Pay with card `4242 4242 4242 4242`, any future date and CVC. Checkout requires a signed-in account.

**Admin** (a separate Next.js app, served under `/admin`):

```bash
cd apps/admin
cp .env.example .env.local
pnpm install
pnpm dev            # http://localhost:3001/admin, or http://localhost:3000/admin through the storefront
```

Sign in with an account that has the ADMIN role (register with an email listed in `ADMIN_EMAILS`).
It shows revenue and orders by status, moves orders through their lifecycle, edits products, sets stock
per size, adds sizes and new sneakers, and lists customers. The storefront forwards `/admin/*` to it
when `ADMIN_URL` is set (Next.js Multi-Zones), so both run on one domain.

**Backend** (Docker):

```bash
cd services
cp .env.example .env        # then set JWT_SECRET (openssl rand -hex 32)
docker compose up --build   # GraphQL gateway on http://localhost:8080/playground
```

Auth is email + password, built in Go: `register` / `login` return a 15-minute access token
(send it as `Authorization: Bearer <token>`) and a rotating 30-day refresh token.
Emails listed in `ADMIN_EMAILS` become admins when they register.

The catalog is Postgres, seeded with 8 demo sneakers on first start. Each product has sizes
(variants with their own stock), images and a category; prices are stored in integer cents.
`products(filter: {category, query, ids})` does full-text search, and `product(slug:)` looks up one item.
To reseed, remove the volume: `docker compose rm -sfv catalog_db && docker compose up -d`.

Shopping: `cartCreate` → `cartAddItem(cartId, sku)` → `checkout(cartId)` (signed in). Carts live in Redis;
checkout reserves stock in one Postgres transaction, so two shoppers can never buy the same last pair.
Orders go `PENDING → PAID → SHIPPED → DELIVERED`, and cancelling puts the stock back.

Payments use Stripe test mode: `payOrder(orderId)` returns a client secret for Stripe.js, and the order turns
`PAID` only when a signed Stripe webhook confirms it. Unpaid orders are cancelled after 30 minutes. Out of the
box the stack uses `stripe-mock`, so no Stripe account is needed; see `services/.env.example` for real test keys.

Order emails (confirmed, shipped, delivered, cancelled) flow through Kafka and RabbitMQ to SMTP.
Locally every email lands in Mailpit: http://localhost:8025. See `services/README.md` for how it works.

There are no migrations yet: init scripts only run on an empty database. After pulling schema
changes, recreate the databases with `docker compose rm -sfv catalog_db order_db && docker compose up -d`.

## Roadmap

1. ~~Storefront skeleton and branding (sneaker store)~~
2. ~~Go backend moved into `services/` (history kept)~~, ~~email + password auth~~, ~~sneaker catalog on Postgres~~, ~~cart, stock reservations and order status~~
3. ~~Storefront wired to the Go GraphQL gateway~~ (adapter keeps the Saleor UI; guest checkout still to come)
4. ~~Payments (Stripe test mode) with webhooks~~
5. ~~Admin panel~~ (orders, products, stock, customers). Next: CMS content
6. ~~Events and notifications: Kafka order events (transactional outbox), RabbitMQ email worker~~
7. Observability: Prometheus metrics, Grafana dashboards
8. Deploy: frontend on Vercel, backend on a free VM

## Credits

The storefront in `apps/storefront` started from [Saleor's storefront](https://github.com/saleor/storefront), used under the Functional Source License 1.1 (see `apps/storefront/LICENSE`).
