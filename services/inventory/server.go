package main

import (
	"context"
	"log/slog"
	"sync"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	inventoryv1 "github.com/Ahmedfawzy2018/order-grpc-demo/gen/inventory/v1"
	"github.com/Ahmedfawzy2018/order-grpc-demo/internal/mw"
)

// Server implements the InventoryService gRPC interface backed by an in-memory
// store. Stock is a simple map guarded by a mutex; every RPC is safe to call
// concurrently. Persistence (Postgres) is a documented roadmap item.
type Server struct {
	inventoryv1.UnimplementedInventoryServiceServer

	log *slog.Logger

	mu    sync.Mutex
	stock map[string]int32
}

// NewServer returns an inventory Server seeded with the given product stock.
// The seed map is copied so callers cannot mutate internal state afterwards.
func NewServer(log *slog.Logger, seed map[string]int32) *Server {
	if log == nil {
		log = slog.Default()
	}
	stock := make(map[string]int32, len(seed))
	for product, qty := range seed {
		stock[product] = qty
	}
	return &Server{log: log, stock: stock}
}

// CheckStock returns the currently available quantity for a product. Unknown
// products report zero available rather than an error, so the read is total.
func (s *Server) CheckStock(_ context.Context, req *inventoryv1.CheckStockRequest) (*inventoryv1.CheckStockResponse, error) {
	if req.GetProductId() == "" {
		return nil, status.Error(codes.InvalidArgument, "product_id is required")
	}

	s.mu.Lock()
	available := s.stock[req.GetProductId()]
	s.mu.Unlock()

	return &inventoryv1.CheckStockResponse{
		ProductId: req.GetProductId(),
		Available: available,
	}, nil
}

// Reserve decrements available stock for a product. It fails with
// InvalidArgument for bad input and FailedPrecondition when there is not
// enough stock to satisfy the request.
func (s *Server) Reserve(ctx context.Context, req *inventoryv1.ReserveRequest) (*inventoryv1.ReserveResponse, error) {
	if req.GetProductId() == "" {
		return nil, status.Error(codes.InvalidArgument, "product_id is required")
	}
	if req.GetQuantity() <= 0 {
		return nil, status.Errorf(codes.InvalidArgument, "quantity must be positive, got %d", req.GetQuantity())
	}

	log := mw.LoggerOr(ctx, s.log)

	s.mu.Lock()
	defer s.mu.Unlock()

	available := s.stock[req.GetProductId()]
	if available < req.GetQuantity() {
		log.Warn("reserve rejected: insufficient stock",
			"product_id", req.GetProductId(),
			"requested", req.GetQuantity(),
			"available", available,
		)
		return nil, status.Errorf(codes.FailedPrecondition,
			"insufficient stock for %q: requested %d, available %d",
			req.GetProductId(), req.GetQuantity(), available)
	}

	remaining := available - req.GetQuantity()
	s.stock[req.GetProductId()] = remaining
	log.Info("reserved stock",
		"product_id", req.GetProductId(),
		"quantity", req.GetQuantity(),
		"remaining", remaining,
	)

	return &inventoryv1.ReserveResponse{
		ProductId: req.GetProductId(),
		Remaining: remaining,
	}, nil
}

// Release returns previously reserved stock for a product, incrementing its
// available quantity. Releasing to an unknown product creates it — this makes
// Release a safe undo for a Reserve regardless of seed state.
func (s *Server) Release(ctx context.Context, req *inventoryv1.ReleaseRequest) (*inventoryv1.ReleaseResponse, error) {
	if req.GetProductId() == "" {
		return nil, status.Error(codes.InvalidArgument, "product_id is required")
	}
	if req.GetQuantity() <= 0 {
		return nil, status.Errorf(codes.InvalidArgument, "quantity must be positive, got %d", req.GetQuantity())
	}

	s.mu.Lock()
	available := s.stock[req.GetProductId()] + req.GetQuantity()
	s.stock[req.GetProductId()] = available
	s.mu.Unlock()

	mw.LoggerOr(ctx, s.log).Info("released stock",
		"product_id", req.GetProductId(),
		"quantity", req.GetQuantity(),
		"available", available,
	)

	return &inventoryv1.ReleaseResponse{
		ProductId: req.GetProductId(),
		Available: available,
	}, nil
}
