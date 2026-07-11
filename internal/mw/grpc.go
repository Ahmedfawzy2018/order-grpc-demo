// Package mw holds cross-cutting middleware shared by the services: request-id
// propagation, structured access logging, and a health HTTP handler.
package mw

import (
	"context"
	"log/slog"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/Ahmedfawzy2018/order-grpc-demo/internal/reqid"
)

type loggerCtxKey struct{}

// LoggerOr returns the request-scoped logger stashed in ctx by the server
// interceptor / HTTP middleware, or fallback if none is present. Handlers use
// it so their log lines automatically carry the request id.
func LoggerOr(ctx context.Context, fallback *slog.Logger) *slog.Logger {
	if l, ok := ctx.Value(loggerCtxKey{}).(*slog.Logger); ok {
		return l
	}
	return fallback
}

func withLogger(ctx context.Context, l *slog.Logger) context.Context {
	return context.WithValue(ctx, loggerCtxKey{}, l)
}

// UnaryServerInterceptor derives (or accepts) a request id, injects a scoped
// logger into the handler context, and writes one structured access-log line
// per RPC with the resulting status code and duration.
func UnaryServerInterceptor(log *slog.Logger) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		id := requestIDFromMetadata(ctx)
		if id == "" {
			id = reqid.New()
		}
		ctx = reqid.NewContext(ctx, id)
		l := log.With("request_id", id, "method", info.FullMethod)
		ctx = withLogger(ctx, l)

		start := time.Now()
		resp, err := handler(ctx, req)
		code := status.Code(err)

		attrs := []any{"code", code.String(), "duration_ms", time.Since(start).Milliseconds()}
		if err != nil {
			attrs = append(attrs, "error", status.Convert(err).Message())
		}
		switch {
		case code == codes.OK:
			l.Info("grpc request", attrs...)
		case isClientError(code):
			l.Warn("grpc request", attrs...)
		default:
			l.Error("grpc request", attrs...)
		}
		return resp, err
	}
}

// UnaryClientInterceptor forwards the request id from ctx into outgoing gRPC
// metadata so downstream services log under the same id.
func UnaryClientInterceptor() grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		if id, ok := reqid.FromContext(ctx); ok && id != "" {
			ctx = metadata.AppendToOutgoingContext(ctx, reqid.MetadataKey, id)
		}
		return invoker(ctx, method, req, reply, cc, opts...)
	}
}

func requestIDFromMetadata(ctx context.Context) string {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ""
	}
	if vals := md.Get(reqid.MetadataKey); len(vals) > 0 {
		return vals[0]
	}
	return ""
}

// isClientError reports whether code represents a caller-side problem (logged
// at warn) versus a server/dependency failure (logged at error).
func isClientError(code codes.Code) bool {
	switch code {
	case codes.InvalidArgument, codes.NotFound, codes.AlreadyExists,
		codes.FailedPrecondition, codes.OutOfRange, codes.Unauthenticated,
		codes.PermissionDenied, codes.Canceled:
		return true
	default:
		return false
	}
}
