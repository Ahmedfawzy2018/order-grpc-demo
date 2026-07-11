package main

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	inventoryv1 "github.com/Ahmedfawzy2018/order-grpc-demo/gen/inventory/v1"
)

// newTestServer returns a Server with a silent logger and the given seed.
func newTestServer(seed map[string]int32) *Server {
	return NewServer(slog.New(slog.NewTextHandler(io.Discard, nil)), seed)
}

// wantCode asserts that err carries the expected gRPC status code.
func wantCode(t *testing.T, err error, want codes.Code) {
	t.Helper()
	if status.Code(err) != want {
		t.Fatalf("expected status code %v, got %v (err=%v)", want, status.Code(err), err)
	}
}

func TestCheckStock(t *testing.T) {
	s := newTestServer(map[string]int32{"sku-1": 7})

	t.Run("known product", func(t *testing.T) {
		resp, err := s.CheckStock(context.Background(), &inventoryv1.CheckStockRequest{ProductId: "sku-1"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.GetAvailable() != 7 {
			t.Fatalf("expected available 7, got %d", resp.GetAvailable())
		}
	})

	t.Run("unknown product reports zero", func(t *testing.T) {
		resp, err := s.CheckStock(context.Background(), &inventoryv1.CheckStockRequest{ProductId: "nope"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.GetAvailable() != 0 {
			t.Fatalf("expected available 0, got %d", resp.GetAvailable())
		}
	})

	t.Run("empty product_id is invalid", func(t *testing.T) {
		_, err := s.CheckStock(context.Background(), &inventoryv1.CheckStockRequest{ProductId: ""})
		wantCode(t, err, codes.InvalidArgument)
	})
}

func TestReserve(t *testing.T) {
	t.Run("success decrements stock", func(t *testing.T) {
		s := newTestServer(map[string]int32{"sku-1": 10})
		resp, err := s.Reserve(context.Background(), &inventoryv1.ReserveRequest{ProductId: "sku-1", Quantity: 3})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.GetRemaining() != 7 {
			t.Fatalf("expected remaining 7, got %d", resp.GetRemaining())
		}
		// Confirm the store actually changed.
		check, _ := s.CheckStock(context.Background(), &inventoryv1.CheckStockRequest{ProductId: "sku-1"})
		if check.GetAvailable() != 7 {
			t.Fatalf("expected available 7 after reserve, got %d", check.GetAvailable())
		}
	})

	t.Run("exact stock reserves to zero", func(t *testing.T) {
		s := newTestServer(map[string]int32{"sku-1": 4})
		resp, err := s.Reserve(context.Background(), &inventoryv1.ReserveRequest{ProductId: "sku-1", Quantity: 4})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.GetRemaining() != 0 {
			t.Fatalf("expected remaining 0, got %d", resp.GetRemaining())
		}
	})

	t.Run("insufficient stock fails FailedPrecondition", func(t *testing.T) {
		s := newTestServer(map[string]int32{"sku-1": 2})
		_, err := s.Reserve(context.Background(), &inventoryv1.ReserveRequest{ProductId: "sku-1", Quantity: 5})
		wantCode(t, err, codes.FailedPrecondition)

		// Failed reservation must not mutate stock.
		check, _ := s.CheckStock(context.Background(), &inventoryv1.CheckStockRequest{ProductId: "sku-1"})
		if check.GetAvailable() != 2 {
			t.Fatalf("stock changed after failed reserve: got %d, want 2", check.GetAvailable())
		}
	})

	t.Run("unknown product has zero stock", func(t *testing.T) {
		s := newTestServer(nil)
		_, err := s.Reserve(context.Background(), &inventoryv1.ReserveRequest{ProductId: "ghost", Quantity: 1})
		wantCode(t, err, codes.FailedPrecondition)
	})

	t.Run("negative quantity is invalid", func(t *testing.T) {
		s := newTestServer(map[string]int32{"sku-1": 10})
		_, err := s.Reserve(context.Background(), &inventoryv1.ReserveRequest{ProductId: "sku-1", Quantity: -3})
		wantCode(t, err, codes.InvalidArgument)
	})

	t.Run("zero quantity is invalid", func(t *testing.T) {
		s := newTestServer(map[string]int32{"sku-1": 10})
		_, err := s.Reserve(context.Background(), &inventoryv1.ReserveRequest{ProductId: "sku-1", Quantity: 0})
		wantCode(t, err, codes.InvalidArgument)
	})

	t.Run("empty product_id is invalid", func(t *testing.T) {
		s := newTestServer(map[string]int32{"sku-1": 10})
		_, err := s.Reserve(context.Background(), &inventoryv1.ReserveRequest{ProductId: "", Quantity: 1})
		wantCode(t, err, codes.InvalidArgument)
	})
}

func TestRelease(t *testing.T) {
	t.Run("increments available stock", func(t *testing.T) {
		s := newTestServer(map[string]int32{"sku-1": 2})
		resp, err := s.Release(context.Background(), &inventoryv1.ReleaseRequest{ProductId: "sku-1", Quantity: 3})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.GetAvailable() != 5 {
			t.Fatalf("expected available 5, got %d", resp.GetAvailable())
		}
	})

	t.Run("release to unknown product creates stock", func(t *testing.T) {
		s := newTestServer(nil)
		resp, err := s.Release(context.Background(), &inventoryv1.ReleaseRequest{ProductId: "new-sku", Quantity: 4})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.GetAvailable() != 4 {
			t.Fatalf("expected available 4, got %d", resp.GetAvailable())
		}
	})

	t.Run("negative quantity is invalid", func(t *testing.T) {
		s := newTestServer(map[string]int32{"sku-1": 2})
		_, err := s.Release(context.Background(), &inventoryv1.ReleaseRequest{ProductId: "sku-1", Quantity: -1})
		wantCode(t, err, codes.InvalidArgument)
	})

	t.Run("empty product_id is invalid", func(t *testing.T) {
		s := newTestServer(nil)
		_, err := s.Release(context.Background(), &inventoryv1.ReleaseRequest{ProductId: "", Quantity: 1})
		wantCode(t, err, codes.InvalidArgument)
	})
}

// TestReserveRelease_RoundTrip verifies a reserve followed by a release
// restores the original stock level — the undo path order-service relies on.
func TestReserveRelease_RoundTrip(t *testing.T) {
	s := newTestServer(map[string]int32{"sku-1": 10})

	if _, err := s.Reserve(context.Background(), &inventoryv1.ReserveRequest{ProductId: "sku-1", Quantity: 6}); err != nil {
		t.Fatalf("reserve failed: %v", err)
	}
	if _, err := s.Release(context.Background(), &inventoryv1.ReleaseRequest{ProductId: "sku-1", Quantity: 6}); err != nil {
		t.Fatalf("release failed: %v", err)
	}

	check, _ := s.CheckStock(context.Background(), &inventoryv1.CheckStockRequest{ProductId: "sku-1"})
	if check.GetAvailable() != 10 {
		t.Fatalf("expected stock restored to 10, got %d", check.GetAvailable())
	}
}

// TestReserve_Concurrent ensures the mutex prevents overselling: with 100 units
// and 100 concurrent single-unit reservations, exactly 100 succeed and stock
// never goes negative.
func TestReserve_Concurrent(t *testing.T) {
	const total = 100
	s := newTestServer(map[string]int32{"sku-1": total})

	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0

	for i := 0; i < total+50; i++ { // 50 requests beyond available stock
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.Reserve(context.Background(), &inventoryv1.ReserveRequest{ProductId: "sku-1", Quantity: 1})
			if err == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if successes != total {
		t.Fatalf("expected exactly %d successful reservations, got %d", total, successes)
	}
	check, _ := s.CheckStock(context.Background(), &inventoryv1.CheckStockRequest{ProductId: "sku-1"})
	if check.GetAvailable() != 0 {
		t.Fatalf("expected 0 stock remaining, got %d", check.GetAvailable())
	}
}
