// Package reqid carries a correlation/request id across HTTP and gRPC
// boundaries so a single client request can be traced through the gateway,
// order-service, and inventory-service in structured logs.
package reqid

import (
	"context"
	"crypto/rand"
	"encoding/hex"
)

// Header is the HTTP header clients may set (and the gateway echoes back).
const Header = "X-Request-Id"

// MetadataKey is the gRPC metadata key the id travels under between services.
// gRPC metadata keys are lowercase by convention.
const MetadataKey = "x-request-id"

type ctxKey struct{}

// New returns a random 128-bit hex request id.
func New() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// NewContext returns a copy of ctx carrying id.
func NewContext(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, ctxKey{}, id)
}

// FromContext returns the request id stored in ctx, if any.
func FromContext(ctx context.Context) (string, bool) {
	id, ok := ctx.Value(ctxKey{}).(string)
	return id, ok
}
