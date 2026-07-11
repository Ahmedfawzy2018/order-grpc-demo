package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"

	inventoryv1 "github.com/Ahmedfawzy2018/order-grpc-demo/gen/inventory/v1"
	"github.com/Ahmedfawzy2018/order-grpc-demo/internal/mw"
)

// defaultSeed is the demo stock the service starts with. Replaced by a real
// data store (Postgres) in the roadmap.
var defaultSeed = map[string]int32{
	"sku-1": 10,
	"sku-2": 5,
	"sku-3": 0,
}

const shutdownTimeout = 10 * time.Second

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	addr := envOr("INVENTORY_GRPC_ADDR", ":50052")
	healthAddr := envOr("INVENTORY_HEALTH_ADDR", ":8082")

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	lis, err := net.Listen("tcp", addr)
	if err != nil {
		log.Error("failed to listen", "addr", addr, "err", err)
		os.Exit(1)
	}

	grpcServer := grpc.NewServer(grpc.ChainUnaryInterceptor(mw.UnaryServerInterceptor(log)))
	inventoryv1.RegisterInventoryServiceServer(grpcServer, NewServer(log, defaultSeed))

	// Standard gRPC health service for gRPC-native callers.
	healthSrv := health.NewServer()
	healthpb.RegisterHealthServer(grpcServer, healthSrv)
	healthSrv.SetServingStatus(inventoryv1.InventoryService_ServiceDesc.ServiceName, healthpb.HealthCheckResponse_SERVING)
	healthSrv.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)

	// Plain HTTP health endpoint for orchestrators (docker-compose, k8s).
	healthHTTP := &http.Server{Addr: healthAddr, Handler: mw.HealthHandler()}

	serveErr := make(chan error, 2)
	go func() { serveErr <- grpcServer.Serve(lis) }()
	go func() {
		if err := healthHTTP.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
	}()

	log.Info("inventory-service started", "grpc_addr", addr, "health_addr", healthAddr)

	select {
	case err := <-serveErr:
		log.Error("server error", "err", err)
	case <-ctx.Done():
		log.Info("shutdown signal received")
	}

	gracefulShutdown(log, grpcServer, healthSrv, healthHTTP)
}

// gracefulShutdown flips health to NOT_SERVING, drains in-flight RPCs, and
// stops the HTTP health server, bounded by shutdownTimeout.
func gracefulShutdown(log *slog.Logger, grpcServer *grpc.Server, healthSrv *health.Server, healthHTTP *http.Server) {
	healthSrv.SetServingStatus("", healthpb.HealthCheckResponse_NOT_SERVING)

	shCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	_ = healthHTTP.Shutdown(shCtx)

	stopped := make(chan struct{})
	go func() {
		grpcServer.GracefulStop()
		close(stopped)
	}()

	select {
	case <-stopped:
		log.Info("graceful shutdown complete")
	case <-shCtx.Done():
		log.Warn("graceful shutdown timed out; forcing stop")
		grpcServer.Stop()
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
