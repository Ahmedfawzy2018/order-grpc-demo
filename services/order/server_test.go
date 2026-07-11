package main

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	inventoryv1 "github.com/Ahmedfawzy2018/order-grpc-demo/gen/inventory/v1"
	orderv1 "github.com/Ahmedfawzy2018/order-grpc-demo/gen/order/v1"
)

// fakeInventory is a test double for inventoryv1.InventoryServiceClient. Only
// Reserve is exercised by order-service; the other methods are stubbed.
type fakeInventory struct {
	reserveFn func(ctx context.Context, in *inventoryv1.ReserveRequest) (*inventoryv1.ReserveResponse, error)
}

func (f *fakeInventory) Reserve(ctx context.Context, in *inventoryv1.ReserveRequest, _ ...grpc.CallOption) (*inventoryv1.ReserveResponse, error) {
	return f.reserveFn(ctx, in)
}

func (f *fakeInventory) CheckStock(context.Context, *inventoryv1.CheckStockRequest, ...grpc.CallOption) (*inventoryv1.CheckStockResponse, error) {
	return nil, status.Error(codes.Unimplemented, "not used")
}

func (f *fakeInventory) Release(context.Context, *inventoryv1.ReleaseRequest, ...grpc.CallOption) (*inventoryv1.ReleaseResponse, error) {
	return nil, status.Error(codes.Unimplemented, "not used")
}

func newTestServer(inv inventoryv1.InventoryServiceClient, timeout time.Duration) *Server {
	return NewServer(slog.New(slog.NewTextHandler(io.Discard, nil)), inv, timeout)
}

func wantCode(t *testing.T, err error, want codes.Code) {
	t.Helper()
	if status.Code(err) != want {
		t.Fatalf("expected status code %v, got %v (err=%v)", want, status.Code(err), err)
	}
}

// reserveOK always succeeds and records what it was called with.
func reserveOK(calls *int, gotReq **inventoryv1.ReserveRequest) *fakeInventory {
	return &fakeInventory{reserveFn: func(_ context.Context, in *inventoryv1.ReserveRequest) (*inventoryv1.ReserveResponse, error) {
		*calls++
		*gotReq = in
		return &inventoryv1.ReserveResponse{ProductId: in.GetProductId(), Remaining: 0}, nil
	}}
}

func TestCreateOrder_Success(t *testing.T) {
	var calls int
	var gotReq *inventoryv1.ReserveRequest
	s := newTestServer(reserveOK(&calls, &gotReq), 0)

	resp, err := s.CreateOrder(context.Background(), &orderv1.CreateOrderRequest{ProductId: "sku-1", Quantity: 2})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	order := resp.GetOrder()
	if order.GetId() == "" {
		t.Fatal("expected a non-empty order id")
	}
	if order.GetProductId() != "sku-1" || order.GetQuantity() != 2 {
		t.Fatalf("order fields mismatch: %+v", order)
	}
	if order.GetStatus() != orderv1.OrderStatus_ORDER_STATUS_CONFIRMED {
		t.Fatalf("expected CONFIRMED status, got %v", order.GetStatus())
	}
	if calls != 1 {
		t.Fatalf("expected exactly 1 reserve call, got %d", calls)
	}
	if gotReq.GetProductId() != "sku-1" || gotReq.GetQuantity() != 2 {
		t.Fatalf("reserve called with wrong args: %+v", gotReq)
	}

	// The created order must be retrievable.
	got, err := s.GetOrder(context.Background(), &orderv1.GetOrderRequest{Id: order.GetId()})
	if err != nil {
		t.Fatalf("GetOrder failed: %v", err)
	}
	if got.GetOrder().GetId() != order.GetId() {
		t.Fatalf("GetOrder returned wrong order: %+v", got.GetOrder())
	}
}

func TestCreateOrder_InvalidInput(t *testing.T) {
	var calls int
	var gotReq *inventoryv1.ReserveRequest
	s := newTestServer(reserveOK(&calls, &gotReq), 0)

	cases := []struct {
		name string
		req  *orderv1.CreateOrderRequest
	}{
		{"empty product_id", &orderv1.CreateOrderRequest{ProductId: "", Quantity: 1}},
		{"zero quantity", &orderv1.CreateOrderRequest{ProductId: "sku-1", Quantity: 0}},
		{"negative quantity", &orderv1.CreateOrderRequest{ProductId: "sku-1", Quantity: -5}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.CreateOrder(context.Background(), tc.req)
			wantCode(t, err, codes.InvalidArgument)
		})
	}

	// Inventory must never be called when input validation fails.
	if calls != 0 {
		t.Fatalf("expected 0 reserve calls on invalid input, got %d", calls)
	}
}

// TestCreateOrder_ReservationFailed covers the clean "reservation failed" path:
// inventory rejects with FailedPrecondition, the code is preserved, and no
// order is recorded.
func TestCreateOrder_ReservationFailed(t *testing.T) {
	inv := &fakeInventory{reserveFn: func(context.Context, *inventoryv1.ReserveRequest) (*inventoryv1.ReserveResponse, error) {
		return nil, status.Error(codes.FailedPrecondition, "insufficient stock")
	}}
	s := newTestServer(inv, 0)

	resp, err := s.CreateOrder(context.Background(), &orderv1.CreateOrderRequest{ProductId: "sku-1", Quantity: 99})
	if resp != nil {
		t.Fatalf("expected nil response on failed reservation, got %+v", resp)
	}
	wantCode(t, err, codes.FailedPrecondition)

	// No order should have been stored — the map stays empty, so any GetOrder
	// with a plausible id returns NotFound.
	_, gErr := s.GetOrder(context.Background(), &orderv1.GetOrderRequest{Id: "ord_anything"})
	wantCode(t, gErr, codes.NotFound)
}

// TestCreateOrder_InventoryTimeout covers cross-service timeout handling: the
// reserve call outlives the order-service's reserve timeout, so the derived
// context is cancelled and the error surfaces as DeadlineExceeded.
func TestCreateOrder_InventoryTimeout(t *testing.T) {
	inv := &fakeInventory{reserveFn: func(ctx context.Context, _ *inventoryv1.ReserveRequest) (*inventoryv1.ReserveResponse, error) {
		// Simulate a slow inventory-service: block until the caller's context
		// deadline fires, then report that context error (as a real gRPC call
		// would surface DeadlineExceeded).
		<-ctx.Done()
		return nil, status.FromContextError(ctx.Err()).Err()
	}}
	// Very short timeout keeps the test fast.
	s := newTestServer(inv, 20*time.Millisecond)

	start := time.Now()
	_, err := s.CreateOrder(context.Background(), &orderv1.CreateOrderRequest{ProductId: "sku-1", Quantity: 1})
	elapsed := time.Since(start)

	wantCode(t, err, codes.DeadlineExceeded)
	if elapsed > time.Second {
		t.Fatalf("CreateOrder blocked too long (%v); timeout not enforced", elapsed)
	}
}

// TestCreateOrder_HonorsIncomingDeadline verifies the caller's already-expired
// context short-circuits the reserve call rather than the order-service's own
// timeout.
func TestCreateOrder_HonorsIncomingDeadline(t *testing.T) {
	inv := &fakeInventory{reserveFn: func(ctx context.Context, _ *inventoryv1.ReserveRequest) (*inventoryv1.ReserveResponse, error) {
		<-ctx.Done()
		return nil, status.FromContextError(ctx.Err()).Err()
	}}
	s := newTestServer(inv, 10*time.Second) // long service timeout...

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond) // ...short caller deadline
	defer cancel()

	start := time.Now()
	_, err := s.CreateOrder(ctx, &orderv1.CreateOrderRequest{ProductId: "sku-1", Quantity: 1})
	elapsed := time.Since(start)

	wantCode(t, err, codes.DeadlineExceeded)
	if elapsed > time.Second {
		t.Fatalf("CreateOrder ignored caller deadline (blocked %v)", elapsed)
	}
}

func TestGetOrder(t *testing.T) {
	var calls int
	var gotReq *inventoryv1.ReserveRequest
	s := newTestServer(reserveOK(&calls, &gotReq), 0)

	t.Run("empty id is invalid", func(t *testing.T) {
		_, err := s.GetOrder(context.Background(), &orderv1.GetOrderRequest{Id: ""})
		wantCode(t, err, codes.InvalidArgument)
	})

	t.Run("unknown id is not found", func(t *testing.T) {
		_, err := s.GetOrder(context.Background(), &orderv1.GetOrderRequest{Id: "ord_missing"})
		wantCode(t, err, codes.NotFound)
	})
}
