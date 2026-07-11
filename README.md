# Order Fulfillment — Go gRPC Microservices

[![CI](https://github.com/Ahmedfawzy2018/order-grpc-demo/actions/workflows/ci.yml/badge.svg)](https://github.com/Ahmedfawzy2018/order-grpc-demo/actions)
![Go](https://img.shields.io/badge/Go-1.22+-00ADD8?logo=go&logoColor=white)
![gRPC](https://img.shields.io/badge/gRPC-Protobuf-4285F4)
![License](https://img.shields.io/badge/license-MIT-green)

A small, production-shaped microservices system in Go demonstrating **gRPC** service-to-service communication behind a **REST gateway**. Two services (`order` and `inventory`) exchange typed protobuf messages; a gateway exposes clean JSON APIs to clients.

> Built to show real distributed-systems patterns — context propagation, timeouts, gRPC→HTTP error mapping, request-id correlation, health checks, and graceful shutdown — not just CRUD.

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

- **api-gateway** — the only public entry point; translates REST/JSON into gRPC, validates input, and maps gRPC status codes to HTTP.
- **order-service** — creates and reads orders; reserves stock via inventory-service under a bounded timeout.
- **inventory-service** — tracks product stock; reserves and releases quantities (in-memory).

A single client request is traced end-to-end by an `X-Request-Id` that flows gateway → order → inventory and appears in every service's structured logs.

## Tech stack

Go 1.22 · gRPC · Protocol Buffers · `slog` structured logging · Docker & Docker Compose · GitHub Actions CI

## Quick start (Docker)

```bash
# Prerequisites: Docker + Docker Compose
git clone https://github.com/Ahmedfawzy2018/order-grpc-demo.git
cd order-grpc-demo
docker compose up --build
```

Only the gateway is published — it's available at `http://localhost:8080`. The two gRPC services talk to each other over the private compose network and come up in dependency order (inventory → order → gateway) via health-gated `depends_on`.

### Example requests

```bash
# Check stock (seeded: sku-1=10, sku-2=5, sku-3=0)
curl http://localhost:8080/inventory/sku-1
# {"product_id":"sku-1","available":10}

# Create an order (reserves stock) — returns 201
curl -X POST http://localhost:8080/orders \
  -H 'Content-Type: application/json' \
  -d '{"product_id":"sku-1","qty":2}'
# {"id":"ord_838b27...","product_id":"sku-1","qty":2,"status":"CONFIRMED"}

# Fetch an order
curl http://localhost:8080/orders/ord_838b27...

# Trace a request end-to-end: supply your own id and grep the logs
curl -X POST http://localhost:8080/orders \
  -H 'X-Request-Id: trace-42' -H 'Content-Type: application/json' \
  -d '{"product_id":"sku-1","qty":1}'
# the same request_id=trace-42 appears in gateway, order, and inventory logs
```

Error behaviour (gRPC status → HTTP status):

```bash
curl -i -X POST localhost:8080/orders -d '{"product_id":"sku-2","qty":999}'  # 409 Conflict  (insufficient stock)
curl -i -X POST localhost:8080/orders -d '{"product_id":"sku-1","qty":0}'    # 400 Bad Request (validation)
curl -i localhost:8080/orders/ord_nope                                       # 404 Not Found
```

## Local development (without Docker)

```bash
make tools     # install protoc-gen-go / protoc-gen-go-grpc (once, for `make proto`)
make proto     # regenerate Go code from .proto files into gen/
make test      # go test ./...
make build     # go build ./...
make help      # list all targets
```

Run the three services in separate terminals (defaults shown):

```bash
make run-inventory   # gRPC :50052, health :8082
make run-order       # gRPC :50051, health :8081, dials inventory at localhost:50052
make run-gateway     # HTTP :8080, dials order/inventory
```

Every service also honors env-var overrides (`INVENTORY_GRPC_ADDR`, `ORDER_ADDR`, `GATEWAY_HTTP_ADDR`, …).

## API

| Method | Path | Description | Success | Notable errors |
|---|---|---|---|---|
| POST | `/orders` | Create an order and reserve stock | `201` | `400` invalid input · `409` insufficient stock · `504` reserve timeout |
| GET | `/orders/{id}` | Retrieve an order | `200` | `404` unknown id |
| GET | `/inventory/{product_id}` | Get available stock | `200` | — |
| GET | `/healthz`, `/readyz` | Liveness/readiness | `200` | — |

Internal gRPC services: `OrderService` (`CreateOrder`, `GetOrder`) and `InventoryService` (`CheckStock`, `Reserve`, `Release`) — see `proto/`. Each gRPC service also implements the standard `grpc.health.v1` health service.

### Ports

| Service | gRPC | HTTP |
|---|---|---|
| inventory-service | 50052 | 8082 (health) |
| order-service | 50051 | 8081 (health) |
| api-gateway | — | 8080 (public) |

## Project structure

```
order-grpc-demo/
├── proto/                  # protobuf contracts (order/v1, inventory/v1)
├── gen/                    # generated Go (checked in; regenerate with `make proto`)
├── services/
│   ├── inventory/          # in-memory stock store + gRPC server
│   └── order/              # order server + inventory gRPC client
├── gateway/                # REST → gRPC translation
├── internal/
│   ├── reqid/              # request-id type (HTTP header ↔ gRPC metadata)
│   └── mw/                 # gRPC interceptors, HTTP middleware, health handler
├── Dockerfile              # shared multi-stage build (SERVICE build arg)
├── docker-compose.yml
└── .github/workflows/ci.yml
```

## Testing

```bash
go test ./...            # unit tests
go test -race ./...      # with the race detector
```

Tests cover the tricky paths deliberately: insufficient stock (`FailedPrecondition`), negative/zero quantity, empty ids, reserve/release round-trip, a **race-tested concurrent no-oversell** case, **cross-service timeout handling**, honoring the caller's deadline, and the full gRPC-code → HTTP-status mapping table.

## Design decisions

- **gRPC internally, REST at the edge** — typed, fast contracts between services; friendly JSON for clients.
- **Context propagation & timeouts** — the gateway bounds each downstream call, and order-service wraps the inventory `Reserve` in its own deadline while still honoring any deadline the caller already set, so a slow dependency can't hang a request.
- **Error mapping** — gRPC status codes are preserved across the order→inventory boundary and translated to HTTP at the gateway (`FailedPrecondition`→`409`, `NotFound`→`404`, `InvalidArgument`→`400`, `DeadlineExceeded`→`504`, `Unavailable`→`503`).
- **Request-id correlation** — one id per request flows across HTTP and gRPC (metadata) and tags every structured log line, so a single request is traceable across all three services.
- **Operational maturity** — dual health surface (gRPC `grpc.health.v1` for gRPC callers + HTTP `/healthz` for orchestrators), and graceful shutdown on SIGTERM (drain in-flight RPCs, flip health to `NOT_SERVING`).
- **In-memory storage** — deliberately kept simple to keep the focus on service-communication patterns. Stores are mutex-guarded and concurrency-safe.
- **Deliberate dependency pinning** — grpc `v1.68` / protobuf `v1.34` are the newest pair that still support Go 1.22, so the stated "Go 1.22+" floor is honest.

## Roadmap / next steps

Scoped out on purpose to keep this focused and finishable — each is a natural next increment:

- [ ] Postgres persistence with transactional stock reservation
- [ ] Idempotency keys on `CreateOrder` (safe retries)
- [ ] Retries with exponential backoff + `Release` compensation on partial failure
- [ ] OpenTelemetry tracing across services (the request-id plumbing is already in place)
- [ ] Authentication at the gateway (JWT)

## License

MIT © Ahmed Fawzy
