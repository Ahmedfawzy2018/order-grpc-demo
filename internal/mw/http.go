package mw

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/Ahmedfawzy2018/order-grpc-demo/internal/reqid"
)

// statusRecorder captures the response status code for access logging.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// RequestLogger is HTTP middleware that assigns/propagates a request id (echoed
// in the response header), injects a scoped logger into the request context,
// and logs one structured line per request.
func RequestLogger(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := r.Header.Get(reqid.Header)
			if id == "" {
				id = reqid.New()
			}
			l := log.With("request_id", id)
			ctx := withLogger(reqid.NewContext(r.Context(), id), l)
			w.Header().Set(reqid.Header, id)

			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			start := time.Now()
			next.ServeHTTP(rec, r.WithContext(ctx))

			l.Info("http request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"duration_ms", time.Since(start).Milliseconds(),
			)
		})
	}
}

// HealthHandler serves liveness/readiness on /healthz and /readyz. Used by the
// gRPC services (which have no HTTP surface of their own) so orchestrators can
// probe them over plain HTTP.
func HealthHandler() http.Handler {
	mux := http.NewServeMux()
	ok := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}
	mux.HandleFunc("/healthz", ok)
	mux.HandleFunc("/readyz", ok)
	return mux
}
