package mw

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	"github.com/Ahmedfawzy2018/order-grpc-demo/internal/reqid"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestUnaryServerInterceptor_UsesIncomingID(t *testing.T) {
	interceptor := UnaryServerInterceptor(discardLogger())
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs(reqid.MetadataKey, "incoming-123"))

	var seen string
	handler := func(ctx context.Context, _ any) (any, error) {
		seen, _ = reqid.FromContext(ctx)
		return "ok", nil
	}
	_, err := interceptor(ctx, nil, &grpc.UnaryServerInfo{FullMethod: "/svc/M"}, handler)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if seen != "incoming-123" {
		t.Fatalf("expected handler to see incoming id, got %q", seen)
	}
}

func TestUnaryServerInterceptor_GeneratesIDAndLogger(t *testing.T) {
	interceptor := UnaryServerInterceptor(discardLogger())
	sentinel := discardLogger()

	var seenID string
	var loggerInjected bool
	handler := func(ctx context.Context, _ any) (any, error) {
		seenID, _ = reqid.FromContext(ctx)
		loggerInjected = LoggerOr(ctx, sentinel) != sentinel
		return "ok", nil
	}
	_, err := interceptor(context.Background(), nil, &grpc.UnaryServerInfo{FullMethod: "/svc/M"}, handler)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if seenID == "" {
		t.Fatal("expected a generated request id in context")
	}
	if !loggerInjected {
		t.Fatal("expected a scoped logger injected into context")
	}
}

func TestUnaryClientInterceptor_PropagatesID(t *testing.T) {
	interceptor := UnaryClientInterceptor()
	ctx := reqid.NewContext(context.Background(), "propagate-me")

	var got []string
	invoker := func(ctx context.Context, _ string, _, _ any, _ *grpc.ClientConn, _ ...grpc.CallOption) error {
		md, _ := metadata.FromOutgoingContext(ctx)
		got = md.Get(reqid.MetadataKey)
		return nil
	}
	if err := interceptor(ctx, "/svc/M", nil, nil, nil, invoker); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 || got[0] != "propagate-me" {
		t.Fatalf("expected outgoing metadata to carry the id, got %v", got)
	}
}

func TestRequestLogger_SetsHeaderAndContext(t *testing.T) {
	var ctxID string
	inner := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		ctxID, _ = reqid.FromContext(r.Context())
	})
	h := RequestLogger(discardLogger())(inner)

	t.Run("generates id when absent", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
		if rec.Header().Get(reqid.Header) == "" {
			t.Fatal("expected response to carry a request id header")
		}
		if ctxID == "" {
			t.Fatal("expected request id in handler context")
		}
	})

	t.Run("preserves incoming id", func(t *testing.T) {
		rec := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/x", nil)
		r.Header.Set(reqid.Header, "client-abc")
		h.ServeHTTP(rec, r)
		if got := rec.Header().Get(reqid.Header); got != "client-abc" {
			t.Fatalf("expected echoed id client-abc, got %q", got)
		}
		if ctxID != "client-abc" {
			t.Fatalf("expected handler to see client-abc, got %q", ctxID)
		}
	})
}

func TestHealthHandler(t *testing.T) {
	h := HealthHandler()
	for _, path := range []string{"/healthz", "/readyz"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d", path, rec.Code)
		}
	}
}
