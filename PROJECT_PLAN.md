# Project Plan — Go gRPC Microservices Demo

A compact but production-shaped microservices project in Go, designed to demonstrate senior backend skills to recruiters: gRPC service-to-service communication, a REST gateway, protobuf contracts, containerization, tests, and CI.

## The domain (keep it recognizable)

A small **order fulfillment** system. It's instantly understandable in an interview and naturally justifies two services talking to each other.

- **order-service** (gRPC) — creates and retrieves orders. On order creation it calls inventory-service to reserve stock.
- **inventory-service** (gRPC) — tracks product stock; reserves and releases quantities.
- **api-gateway** (HTTP/REST → gRPC) — the only public entry point; translates JSON REST calls into gRPC calls to the services.

```
                 ┌─────────────┐
   HTTP/JSON      │             │   gRPC     ┌───────────────────┐
  client ───────▶ │ api-gateway │ ─────────▶ │   order-service   │
                 │             │            └─────────┬─────────┘
                 └─────────────┘                      │ gRPC
                                                       ▼
                                             ┌───────────────────┐
                                             │ inventory-service │
                                             └───────────────────┘
```

## Why this impresses recruiters

- **gRPC + protobuf** — shows fluency with modern service contracts, not just REST.
- **Service-to-service call** (order → inventory) — demonstrates real distributed-systems thinking: timeouts, context propagation, error handling across a boundary.
- **Gateway pattern** — a clean public/internal boundary, a recognized production pattern.
- **Operational maturity** — health checks, structured logging, graceful shutdown, Docker Compose, tests, CI. This is the seniority signal.

## Tech choices

| Concern | Choice | Why |
|---|---|---|
| Language | Go 1.22+ | Your target stack; great for services |
| RPC | gRPC + Protocol Buffers | Typed contracts, performance |
| Gateway | `grpc-gateway` **or** a thin hand-written REST handler | Either is fine; hand-written is simpler to explain |
| Storage | In-memory first, Postgres optional | Keep scope tight; note Postgres as a "next step" |
| Config | Env vars (12-factor) | Production convention |
| Logging | `slog` (stdlib structured logging) | Modern, no extra deps |
| Containers | Multi-stage Dockerfiles + docker-compose | One-command local run |
| CI | GitHub Actions (build, vet, test) | Shows discipline |

## Suggested repo layout

```
order-grpc-demo/
├── README.md
├── docker-compose.yml
├── Makefile                 # proto gen, build, test, run
├── proto/
│   ├── order/v1/order.proto
│   └── inventory/v1/inventory.proto
├── gen/                     # generated Go from protobuf (checked in or gitignored)
├── services/
│   ├── order/
│   │   ├── main.go
│   │   ├── server.go        # implements OrderService, calls inventory client
│   │   └── server_test.go
│   └── inventory/
│       ├── main.go
│       ├── server.go        # implements InventoryService (in-memory store)
│       └── server_test.go
├── gateway/
│   └── main.go              # REST → gRPC
└── .github/workflows/ci.yml
```

## API surface (minimal, complete)

REST (via gateway):

- `POST /orders` `{ "product_id": "sku-1", "qty": 2 }` → creates order, reserves stock
- `GET  /orders/{id}` → returns order
- `GET  /inventory/{product_id}` → returns available stock

gRPC (internal): `OrderService.CreateOrder`, `OrderService.GetOrder`, `InventoryService.CheckStock`, `InventoryService.Reserve`, `InventoryService.Release`.

## Milestones (each is a clean commit / PR)

1. **Contracts** — write `.proto` files, set up `Makefile` + `buf`/`protoc` to generate Go. Commit generated code or document regen.
2. **inventory-service** — in-memory store, implement gRPC server, unit tests for reserve/release edge cases (insufficient stock, negative qty).
3. **order-service** — implement gRPC server; wire a gRPC client to inventory with a context timeout; handle the "reservation failed" path cleanly.
4. **api-gateway** — REST endpoints mapping to gRPC; input validation; proper HTTP status codes from gRPC error codes.
5. **Ops polish** — health check endpoints, `slog` structured logging with request IDs, graceful shutdown on SIGTERM.
6. **Containerization** — multi-stage Dockerfiles, `docker-compose up` runs all three; document ports.
7. **CI** — GitHub Actions: `go vet`, `go test ./...`, build. Add a status badge to the README.
8. **README polish** — architecture diagram, run instructions, example `curl` calls, "design decisions" and "what I'd do next" sections.

## Talking points to prepare (interview value)

- Why gRPC between services but REST at the edge.
- How you propagate `context.Context` (deadlines, cancellation) across the order→inventory call.
- Mapping gRPC status codes to HTTP status codes at the gateway.
- What breaks at scale and how you'd fix it (idempotency keys on CreateOrder, a real DB with transactions, retries with backoff, tracing).

## Scope guardrails

Ship the in-memory version first and make it excellent. Postgres, auth, and tracing are explicitly listed in the README as "next steps" — that shows judgment (you scoped deliberately) rather than an unfinished project.
