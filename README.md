# Ecommerce Project — Next.js + Go

A full-stack e-commerce platform: a Next.js storefront and admin on the frontend, and Go microservices (gRPC + GraphQL gateway) on the backend.

> Work in progress. Built in small, reviewable commits.

## Repository layout

```text
.
├── apps/
│   ├── storefront/   # Next.js 16 storefront (based on Saleor Paper, see its LICENSE)
│   └── admin/        # planned: admin panel / CMS
├── services/         # planned: Go microservices (account, catalog, order, gateway, payment, ...)
├── packages/         # planned: shared UI and API client
└── deploy/           # planned: docker compose, reverse proxy, monitoring
```

## Roadmap

1. Storefront skeleton and branding (sneaker store)
2. Go backend moved into `services/`: auth, catalog on Postgres, cart, order status
3. Storefront wired to the Go GraphQL gateway
4. Payments (Stripe test mode) with webhooks
5. Admin panel and CMS content
6. Events and notifications: Kafka `order.placed`, RabbitMQ email worker
7. Observability: Prometheus metrics, Grafana dashboards
8. Deploy: frontend on Vercel, backend on a free VM

## Credits

The storefront in `apps/storefront` started from [Saleor's storefront](https://github.com/saleor/storefront), used under the Functional Source License 1.1 (see `apps/storefront/LICENSE`).
