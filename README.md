# Order Fulfillment — Go gRPC Microservices

[![CI](https://github.com/Ahmedfawzy2018/order-grpc-demo/actions/workflows/ci.yml/badge.svg)](https://github.com/Ahmedfawzy2018/order-grpc-demo/actions)
![Go](https://img.shields.io/badge/Go-1.22+-00ADD8?logo=go&logoColor=white)
![gRPC](https://img.shields.io/badge/gRPC-Protobuf-4285F4)
![License](https://img.shields.io/badge/license-MIT-green)

A small, production-shaped microservices system in Go demonstrating **gRPC** service-to-service communication behind a **REST gateway**. Two services (`order` and `inventory`) exchange typed protobuf messages; a gateway exposes clean JSON APIs to clients.

> Built to show real distributed-systems patterns — context propagation, timeouts, error mapping, health checks, and graceful shutdown — not just CRUD.

## Architecture

```
                 ┌─────────────┐
  HTTP/JSON       │             │   gRPC     ┌───────────────────┐
 client ────────▶ │ api-gateway │ ─────────▶ │   order-service   │
                 │             │            └─────────┬─────────┘
                 └─────────────┘                      │ gRPC
                                                       ▼
                                             ┌───────────────────┐
                                             │ inventory-service │
                                             └───────────────────┘
```

- **api-gateway** — the only public entry point; translates REST/JSON into gRPC.
- **order-service** — creates and reads orders; reserves stock via inventory-service.
- **inventory-service** — tracks product stock; reserves and releases quantities.

## Tech stack

Go 1.22 · gRPC · Protocol Buffers · `slog` structured logging · Docker & Docker Compose · GitHub Actions CI

## Quick start

```bash
# Prerequisites: Docker + Docker Compose
git clone https://github.com/Ahmedfawzy2018/order-grpc-demo.git
cd order-grpc-demo
docker compose up --build
```

Gateway is available at `http://localhost:8080`.

### Example requests

```bash
# Check stock
curl http://localhost:8080/inventory/sku-1

# Create an order (reserves stock)
curl -X POST http://localhost:8080/orders \
  -H 'Content-Type: application/json' \
  -d '{"product_id":"sku-1","qty":2}'

# Fetch an order
curl http://localhost:8080/orders/{id}
```

## Local development

```bash
make proto     # regenerate Go code from .proto files
make test      # go test ./...
make run       # run all services locally (without Docker)
```

## API

| Method | Path | Description |
|---|---|---|
| POST | `/orders` | Create an order and reserve stock |
| GET | `/orders/{id}` | Retrieve an order |
| GET | `/inventory/{product_id}` | Get available stock for a product |

Internal gRPC services: `OrderService`, `InventoryService` (see `proto/`).

## Design decisions

- **gRPC internally, REST at the edge** — typed, fast contracts between services; friendly JSON for clients.
- **Context propagation** — deadlines and cancellation flow from the gateway through to the inventory call, so a slow dependency can't hang a request.
- **Error mapping** — gRPC status codes are translated to appropriate HTTP status codes at the gateway (e.g. `FailedPrecondition` → `409`).
- **In-memory storage** — deliberately kept simple to keep the focus on service communication patterns.

## Roadmap / next steps

- [ ] Postgres persistence with transactional stock reservation
- [ ] Idempotency keys on `CreateOrder`
- [ ] Retries with exponential backoff on the inter-service call
- [ ] OpenTelemetry tracing across services
- [ ] Authentication at the gateway (JWT)

## License

MIT © Ahmed Fawzy
