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
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"

	inventoryv1 "github.com/Ahmedfawzy2018/order-grpc-demo/gen/inventory/v1"
	orderv1 "github.com/Ahmedfawzy2018/order-grpc-demo/gen/order/v1"
	"github.com/Ahmedfawzy2018/order-grpc-demo/internal/mw"
)

const shutdownTimeout = 10 * time.Second

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	addr := envOr("ORDER_GRPC_ADDR", ":50051")
	healthAddr := envOr("ORDER_HEALTH_ADDR", ":8081")
	inventoryAddr := envOr("INVENTORY_ADDR", "localhost:50052")

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Lazy client to inventory-service; the request-id client interceptor
	// propagates the correlation id downstream.
	conn, err := grpc.NewClient(inventoryAddr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithChainUnaryInterceptor(mw.UnaryClientInterceptor()),
	)
	if err != nil {
		log.Error("failed to create inventory client", "addr", inventoryAddr, "err", err)
		os.Exit(1)
	}
	defer conn.Close()
	inventoryClient := inventoryv1.NewInventoryServiceClient(conn)

	lis, err := net.Listen("tcp", addr)
	if err != nil {
		log.Error("failed to listen", "addr", addr, "err", err)
		os.Exit(1)
	}

	grpcServer := grpc.NewServer(grpc.ChainUnaryInterceptor(mw.UnaryServerInterceptor(log)))
	orderv1.RegisterOrderServiceServer(grpcServer, NewServer(log, inventoryClient, defaultReserveTimeout))

	healthSrv := health.NewServer()
	healthpb.RegisterHealthServer(grpcServer, healthSrv)
	healthSrv.SetServingStatus(orderv1.OrderService_ServiceDesc.ServiceName, healthpb.HealthCheckResponse_SERVING)
	healthSrv.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)

	healthHTTP := &http.Server{Addr: healthAddr, Handler: mw.HealthHandler()}

	serveErr := make(chan error, 2)
	go func() { serveErr <- grpcServer.Serve(lis) }()
	go func() {
		if err := healthHTTP.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
	}()

	log.Info("order-service started", "grpc_addr", addr, "health_addr", healthAddr, "inventory_addr", inventoryAddr)

	select {
	case err := <-serveErr:
		log.Error("server error", "err", err)
	case <-ctx.Done():
		log.Info("shutdown signal received")
	}

	gracefulShutdown(log, grpcServer, healthSrv, healthHTTP)
}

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
