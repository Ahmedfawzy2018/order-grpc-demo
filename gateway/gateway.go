package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	inventoryv1 "github.com/Ahmedfawzy2018/order-grpc-demo/gen/inventory/v1"
	orderv1 "github.com/Ahmedfawzy2018/order-grpc-demo/gen/order/v1"
)

// defaultRequestTimeout bounds each downstream gRPC call the gateway makes.
const defaultRequestTimeout = 5 * time.Second

// Gateway translates REST/JSON requests into gRPC calls against order-service
// and inventory-service. Both clients are interfaces so tests can inject fakes.
type Gateway struct {
	log            *slog.Logger
	order          orderv1.OrderServiceClient
	inventory      inventoryv1.InventoryServiceClient
	requestTimeout time.Duration
}

// NewGateway builds a Gateway. requestTimeout <= 0 falls back to the default.
func NewGateway(log *slog.Logger, order orderv1.OrderServiceClient, inventory inventoryv1.InventoryServiceClient, requestTimeout time.Duration) *Gateway {
	if log == nil {
		log = slog.Default()
	}
	if requestTimeout <= 0 {
		requestTimeout = defaultRequestTimeout
	}
	return &Gateway{log: log, order: order, inventory: inventory, requestTimeout: requestTimeout}
}

// Routes returns the HTTP handler with all REST endpoints registered. It uses
// the Go 1.22 method+wildcard mux, so no third-party router is needed.
func (g *Gateway) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /orders", g.handleCreateOrder)
	mux.HandleFunc("GET /orders/{id}", g.handleGetOrder)
	mux.HandleFunc("GET /inventory/{product_id}", g.handleCheckStock)
	mux.HandleFunc("GET /healthz", g.handleHealth)
	mux.HandleFunc("GET /readyz", g.handleHealth)
	return mux
}

// ---- Wire (JSON) types ----------------------------------------------------

type createOrderRequest struct {
	ProductID string `json:"product_id"`
	Qty       int32  `json:"qty"`
}

type orderResponse struct {
	ID        string `json:"id"`
	ProductID string `json:"product_id"`
	Qty       int32  `json:"qty"`
	Status    string `json:"status"`
}

type stockResponse struct {
	ProductID string `json:"product_id"`
	Available int32  `json:"available"`
}

type errorResponse struct {
	Error string `json:"error"`
	Code  string `json:"code,omitempty"`
}

// ---- Handlers -------------------------------------------------------------

func (g *Gateway) handleCreateOrder(w http.ResponseWriter, r *http.Request) {
	var body createOrderRequest
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20)) // cap body at 1 MiB
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "invalid JSON body: "+err.Error())
		return
	}

	// Edge validation at the gateway, before spending a network hop.
	if body.ProductID == "" {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "product_id is required")
		return
	}
	if body.Qty <= 0 {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "qty must be a positive integer")
		return
	}

	ctx, cancel := g.callContext(r)
	defer cancel()

	resp, err := g.order.CreateOrder(ctx, &orderv1.CreateOrderRequest{
		ProductId: body.ProductID,
		Quantity:  body.Qty,
	})
	if err != nil {
		g.writeGRPCError(w, "create order", err)
		return
	}

	writeJSON(w, http.StatusCreated, toOrderResponse(resp.GetOrder()))
}

func (g *Gateway) handleGetOrder(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "order id is required")
		return
	}

	ctx, cancel := g.callContext(r)
	defer cancel()

	resp, err := g.order.GetOrder(ctx, &orderv1.GetOrderRequest{Id: id})
	if err != nil {
		g.writeGRPCError(w, "get order", err)
		return
	}

	writeJSON(w, http.StatusOK, toOrderResponse(resp.GetOrder()))
}

func (g *Gateway) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (g *Gateway) handleCheckStock(w http.ResponseWriter, r *http.Request) {
	productID := r.PathValue("product_id")
	if productID == "" {
		writeError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "product_id is required")
		return
	}

	ctx, cancel := g.callContext(r)
	defer cancel()

	resp, err := g.inventory.CheckStock(ctx, &inventoryv1.CheckStockRequest{ProductId: productID})
	if err != nil {
		g.writeGRPCError(w, "check stock", err)
		return
	}

	writeJSON(w, http.StatusOK, stockResponse{
		ProductID: resp.GetProductId(),
		Available: resp.GetAvailable(),
	})
}

// ---- Helpers --------------------------------------------------------------

// callContext derives a bounded context from the incoming request, so a slow
// downstream service can't hold an HTTP connection open indefinitely and the
// client's cancellation propagates through to gRPC.
func (g *Gateway) callContext(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), g.requestTimeout)
}

func toOrderResponse(o *orderv1.Order) orderResponse {
	return orderResponse{
		ID:        o.GetId(),
		ProductID: o.GetProductId(),
		Qty:       o.GetQuantity(),
		Status:    orderStatusString(o.GetStatus()),
	}
}

func orderStatusString(s orderv1.OrderStatus) string {
	switch s {
	case orderv1.OrderStatus_ORDER_STATUS_CONFIRMED:
		return "CONFIRMED"
	case orderv1.OrderStatus_ORDER_STATUS_FAILED:
		return "FAILED"
	default:
		return "UNSPECIFIED"
	}
}

// writeGRPCError maps a gRPC status onto an HTTP response.
func (g *Gateway) writeGRPCError(w http.ResponseWriter, op string, err error) {
	st := status.Convert(err)
	httpStatus := httpStatusFromGRPC(st.Code())
	if httpStatus >= 500 {
		g.log.Error("downstream call failed", "op", op, "code", st.Code().String(), "err", st.Message())
	} else {
		g.log.Warn("request rejected", "op", op, "code", st.Code().String(), "err", st.Message())
	}
	writeError(w, httpStatus, st.Code().String(), st.Message())
}

// httpStatusFromGRPC maps gRPC status codes to HTTP status codes.
func httpStatusFromGRPC(c codes.Code) int {
	switch c {
	case codes.OK:
		return http.StatusOK
	case codes.InvalidArgument, codes.OutOfRange:
		return http.StatusBadRequest
	case codes.Unauthenticated:
		return http.StatusUnauthorized
	case codes.PermissionDenied:
		return http.StatusForbidden
	case codes.NotFound:
		return http.StatusNotFound
	case codes.AlreadyExists, codes.Aborted, codes.FailedPrecondition:
		return http.StatusConflict
	case codes.ResourceExhausted:
		return http.StatusTooManyRequests
	case codes.Unimplemented:
		return http.StatusNotImplemented
	case codes.Unavailable:
		return http.StatusServiceUnavailable
	case codes.DeadlineExceeded:
		return http.StatusGatewayTimeout
	case codes.Canceled:
		// 499 Client Closed Request (nginx convention).
		return 499
	default:
		return http.StatusInternalServerError
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, errorResponse{Error: msg, Code: code})
}
