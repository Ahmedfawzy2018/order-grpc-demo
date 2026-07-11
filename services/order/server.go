package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	inventoryv1 "github.com/Ahmedfawzy2018/order-grpc-demo/gen/inventory/v1"
	orderv1 "github.com/Ahmedfawzy2018/order-grpc-demo/gen/order/v1"
	"github.com/Ahmedfawzy2018/order-grpc-demo/internal/mw"
)

// defaultReserveTimeout bounds the order→inventory Reserve call so a slow or
// unresponsive inventory-service can't hang an order request indefinitely.
const defaultReserveTimeout = 2 * time.Second

// Server implements the OrderService gRPC interface. Orders are kept in an
// in-memory, mutex-guarded map. On CreateOrder it reserves stock through the
// injected inventory client; if the reservation fails, no order is recorded.
type Server struct {
	orderv1.UnimplementedOrderServiceServer

	log            *slog.Logger
	inventory      inventoryv1.InventoryServiceClient
	reserveTimeout time.Duration

	mu     sync.Mutex
	orders map[string]*orderv1.Order
}

// NewServer builds an order Server. reserveTimeout <= 0 falls back to the
// default. The inventory client is an interface so tests can inject a fake.
func NewServer(log *slog.Logger, inventory inventoryv1.InventoryServiceClient, reserveTimeout time.Duration) *Server {
	if log == nil {
		log = slog.Default()
	}
	if reserveTimeout <= 0 {
		reserveTimeout = defaultReserveTimeout
	}
	return &Server{
		log:            log,
		inventory:      inventory,
		reserveTimeout: reserveTimeout,
		orders:         make(map[string]*orderv1.Order),
	}
}

// CreateOrder validates input, reserves stock via inventory-service under a
// bounded timeout, and records the order only if the reservation succeeds.
// Reservation failures are surfaced with the inventory status code preserved
// (e.g. FailedPrecondition for insufficient stock, DeadlineExceeded on timeout).
func (s *Server) CreateOrder(ctx context.Context, req *orderv1.CreateOrderRequest) (*orderv1.CreateOrderResponse, error) {
	if req.GetProductId() == "" {
		return nil, status.Error(codes.InvalidArgument, "product_id is required")
	}
	if req.GetQuantity() <= 0 {
		return nil, status.Errorf(codes.InvalidArgument, "quantity must be positive, got %d", req.GetQuantity())
	}

	log := mw.LoggerOr(ctx, s.log)

	// Derive a child context with our own deadline while still honoring any
	// deadline/cancellation already carried by the incoming request.
	rctx, cancel := context.WithTimeout(ctx, s.reserveTimeout)
	defer cancel()

	if _, err := s.inventory.Reserve(rctx, &inventoryv1.ReserveRequest{
		ProductId: req.GetProductId(),
		Quantity:  req.GetQuantity(),
	}); err != nil {
		st := status.Convert(err)
		log.Warn("stock reservation failed; order not created",
			"product_id", req.GetProductId(),
			"quantity", req.GetQuantity(),
			"code", st.Code().String(),
			"reason", st.Message(),
		)
		return nil, status.Errorf(st.Code(), "reserve stock: %s", st.Message())
	}

	order := &orderv1.Order{
		Id:        newOrderID(),
		ProductId: req.GetProductId(),
		Quantity:  req.GetQuantity(),
		Status:    orderv1.OrderStatus_ORDER_STATUS_CONFIRMED,
	}

	s.mu.Lock()
	s.orders[order.GetId()] = order
	s.mu.Unlock()

	log.Info("order created",
		"order_id", order.GetId(),
		"product_id", order.GetProductId(),
		"quantity", order.GetQuantity(),
	)

	return &orderv1.CreateOrderResponse{Order: order}, nil
}

// GetOrder returns an order by id, or NotFound if it does not exist.
func (s *Server) GetOrder(_ context.Context, req *orderv1.GetOrderRequest) (*orderv1.GetOrderResponse, error) {
	if req.GetId() == "" {
		return nil, status.Error(codes.InvalidArgument, "id is required")
	}

	s.mu.Lock()
	order, ok := s.orders[req.GetId()]
	s.mu.Unlock()

	if !ok {
		return nil, status.Errorf(codes.NotFound, "order %q not found", req.GetId())
	}
	return &orderv1.GetOrderResponse{Order: order}, nil
}

// newOrderID returns a random, URL-safe order identifier.
func newOrderID() string {
	var b [12]byte
	// crypto/rand.Read never returns an error on the platforms we target, but
	// even a partial read yields a unique-enough demo id; ids are opaque.
	_, _ = rand.Read(b[:])
	return "ord_" + hex.EncodeToString(b[:])
}
