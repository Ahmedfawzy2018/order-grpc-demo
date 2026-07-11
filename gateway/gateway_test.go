package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	inventoryv1 "github.com/Ahmedfawzy2018/order-grpc-demo/gen/inventory/v1"
	orderv1 "github.com/Ahmedfawzy2018/order-grpc-demo/gen/order/v1"
)

// ---- Fakes ----------------------------------------------------------------

type fakeOrder struct {
	createFn func(*orderv1.CreateOrderRequest) (*orderv1.CreateOrderResponse, error)
	getFn    func(*orderv1.GetOrderRequest) (*orderv1.GetOrderResponse, error)
	created  int
}

func (f *fakeOrder) CreateOrder(_ context.Context, in *orderv1.CreateOrderRequest, _ ...grpc.CallOption) (*orderv1.CreateOrderResponse, error) {
	f.created++
	return f.createFn(in)
}

func (f *fakeOrder) GetOrder(_ context.Context, in *orderv1.GetOrderRequest, _ ...grpc.CallOption) (*orderv1.GetOrderResponse, error) {
	return f.getFn(in)
}

type fakeInventory struct {
	checkFn func(*inventoryv1.CheckStockRequest) (*inventoryv1.CheckStockResponse, error)
}

func (f *fakeInventory) CheckStock(_ context.Context, in *inventoryv1.CheckStockRequest, _ ...grpc.CallOption) (*inventoryv1.CheckStockResponse, error) {
	return f.checkFn(in)
}

func (f *fakeInventory) Reserve(context.Context, *inventoryv1.ReserveRequest, ...grpc.CallOption) (*inventoryv1.ReserveResponse, error) {
	return nil, status.Error(codes.Unimplemented, "not used")
}

func (f *fakeInventory) Release(context.Context, *inventoryv1.ReleaseRequest, ...grpc.CallOption) (*inventoryv1.ReleaseResponse, error) {
	return nil, status.Error(codes.Unimplemented, "not used")
}

// ---- Harness --------------------------------------------------------------

func newTestGateway(order orderv1.OrderServiceClient, inv inventoryv1.InventoryServiceClient) http.Handler {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return NewGateway(log, order, inv, 0).Routes()
}

func doRequest(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, path, nil)
	} else {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func decodeBody[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("failed to decode body %q: %v", rec.Body.String(), err)
	}
	return v
}

// ---- Tests: httpStatusFromGRPC mapping ------------------------------------

func TestHTTPStatusFromGRPC(t *testing.T) {
	cases := []struct {
		code codes.Code
		want int
	}{
		{codes.OK, 200},
		{codes.InvalidArgument, 400},
		{codes.NotFound, 404},
		{codes.FailedPrecondition, 409},
		{codes.AlreadyExists, 409},
		{codes.ResourceExhausted, 429},
		{codes.Unauthenticated, 401},
		{codes.PermissionDenied, 403},
		{codes.Unimplemented, 501},
		{codes.Unavailable, 503},
		{codes.DeadlineExceeded, 504},
		{codes.Internal, 500},
		{codes.Unknown, 500},
	}
	for _, tc := range cases {
		if got := httpStatusFromGRPC(tc.code); got != tc.want {
			t.Errorf("httpStatusFromGRPC(%v) = %d, want %d", tc.code, got, tc.want)
		}
	}
}

// ---- Tests: POST /orders --------------------------------------------------

func TestCreateOrder_Created(t *testing.T) {
	order := &fakeOrder{createFn: func(in *orderv1.CreateOrderRequest) (*orderv1.CreateOrderResponse, error) {
		return &orderv1.CreateOrderResponse{Order: &orderv1.Order{
			Id: "ord_abc", ProductId: in.GetProductId(), Quantity: in.GetQuantity(),
			Status: orderv1.OrderStatus_ORDER_STATUS_CONFIRMED,
		}}, nil
	}}
	h := newTestGateway(order, &fakeInventory{})

	rec := doRequest(t, h, http.MethodPost, "/orders", `{"product_id":"sku-1","qty":2}`)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d (%s)", rec.Code, rec.Body.String())
	}
	got := decodeBody[orderResponse](t, rec)
	if got.ID != "ord_abc" || got.ProductID != "sku-1" || got.Qty != 2 || got.Status != "CONFIRMED" {
		t.Fatalf("unexpected order response: %+v", got)
	}
}

func TestCreateOrder_ValidationReturns400(t *testing.T) {
	order := &fakeOrder{createFn: func(*orderv1.CreateOrderRequest) (*orderv1.CreateOrderResponse, error) {
		t.Fatal("order-service must not be called on invalid input")
		return nil, nil
	}}
	h := newTestGateway(order, &fakeInventory{})

	cases := []struct{ name, body string }{
		{"malformed json", `{"product_id":`},
		{"unknown field", `{"product_id":"sku-1","qty":2,"nope":true}`},
		{"missing product_id", `{"qty":2}`},
		{"zero qty", `{"product_id":"sku-1","qty":0}`},
		{"negative qty", `{"product_id":"sku-1","qty":-1}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequest(t, h, http.MethodPost, "/orders", tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d (%s)", rec.Code, rec.Body.String())
			}
		})
	}
	if order.created != 0 {
		t.Fatalf("order-service called %d times on invalid input", order.created)
	}
}

func TestCreateOrder_InsufficientStockReturns409(t *testing.T) {
	order := &fakeOrder{createFn: func(*orderv1.CreateOrderRequest) (*orderv1.CreateOrderResponse, error) {
		return nil, status.Error(codes.FailedPrecondition, "insufficient stock for \"sku-1\"")
	}}
	h := newTestGateway(order, &fakeInventory{})

	rec := doRequest(t, h, http.MethodPost, "/orders", `{"product_id":"sku-1","qty":999}`)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d (%s)", rec.Code, rec.Body.String())
	}
	got := decodeBody[errorResponse](t, rec)
	if got.Code != "FailedPrecondition" {
		t.Fatalf("expected code FailedPrecondition, got %q", got.Code)
	}
}

func TestCreateOrder_TimeoutReturns504(t *testing.T) {
	order := &fakeOrder{createFn: func(*orderv1.CreateOrderRequest) (*orderv1.CreateOrderResponse, error) {
		return nil, status.Error(codes.DeadlineExceeded, "reserve stock: context deadline exceeded")
	}}
	h := newTestGateway(order, &fakeInventory{})

	rec := doRequest(t, h, http.MethodPost, "/orders", `{"product_id":"sku-1","qty":1}`)

	if rec.Code != http.StatusGatewayTimeout {
		t.Fatalf("expected 504, got %d (%s)", rec.Code, rec.Body.String())
	}
}

// ---- Tests: GET /orders/{id} ----------------------------------------------

func TestGetOrder_OKAndNotFound(t *testing.T) {
	order := &fakeOrder{getFn: func(in *orderv1.GetOrderRequest) (*orderv1.GetOrderResponse, error) {
		if in.GetId() == "ord_known" {
			return &orderv1.GetOrderResponse{Order: &orderv1.Order{
				Id: "ord_known", ProductId: "sku-1", Quantity: 3,
				Status: orderv1.OrderStatus_ORDER_STATUS_CONFIRMED,
			}}, nil
		}
		return nil, status.Errorf(codes.NotFound, "order %q not found", in.GetId())
	}}
	h := newTestGateway(order, &fakeInventory{})

	t.Run("found returns 200", func(t *testing.T) {
		rec := doRequest(t, h, http.MethodGet, "/orders/ord_known", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d (%s)", rec.Code, rec.Body.String())
		}
		got := decodeBody[orderResponse](t, rec)
		if got.ID != "ord_known" || got.Qty != 3 {
			t.Fatalf("unexpected order: %+v", got)
		}
	})

	t.Run("missing returns 404", func(t *testing.T) {
		rec := doRequest(t, h, http.MethodGet, "/orders/ord_missing", "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404, got %d (%s)", rec.Code, rec.Body.String())
		}
	})
}

// ---- Tests: GET /inventory/{product_id} -----------------------------------

func TestCheckStock_OK(t *testing.T) {
	inv := &fakeInventory{checkFn: func(in *inventoryv1.CheckStockRequest) (*inventoryv1.CheckStockResponse, error) {
		return &inventoryv1.CheckStockResponse{ProductId: in.GetProductId(), Available: 10}, nil
	}}
	h := newTestGateway(&fakeOrder{}, inv)

	rec := doRequest(t, h, http.MethodGet, "/inventory/sku-1", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	got := decodeBody[stockResponse](t, rec)
	if got.ProductID != "sku-1" || got.Available != 10 {
		t.Fatalf("unexpected stock response: %+v", got)
	}
}

func TestCheckStock_Unavailable503(t *testing.T) {
	inv := &fakeInventory{checkFn: func(*inventoryv1.CheckStockRequest) (*inventoryv1.CheckStockResponse, error) {
		return nil, status.Error(codes.Unavailable, "connection refused")
	}}
	h := newTestGateway(&fakeOrder{}, inv)

	rec := doRequest(t, h, http.MethodGet, "/inventory/sku-1", "")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d (%s)", rec.Code, rec.Body.String())
	}
}
