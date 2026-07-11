package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	inventoryv1 "github.com/Ahmedfawzy2018/order-grpc-demo/gen/inventory/v1"
	orderv1 "github.com/Ahmedfawzy2018/order-grpc-demo/gen/order/v1"
	"github.com/Ahmedfawzy2018/order-grpc-demo/internal/mw"
)

const shutdownTimeout = 10 * time.Second

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	httpAddr := envOr("GATEWAY_HTTP_ADDR", ":8080")
	orderAddr := envOr("ORDER_ADDR", "localhost:50051")
	inventoryAddr := envOr("INVENTORY_ADDR", "localhost:50052")

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	dialOpts := []grpc.DialOption{
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithChainUnaryInterceptor(mw.UnaryClientInterceptor()),
	}

	orderConn, err := grpc.NewClient(orderAddr, dialOpts...)
	if err != nil {
		log.Error("failed to create order client", "addr", orderAddr, "err", err)
		os.Exit(1)
	}
	defer orderConn.Close()

	inventoryConn, err := grpc.NewClient(inventoryAddr, dialOpts...)
	if err != nil {
		log.Error("failed to create inventory client", "addr", inventoryAddr, "err", err)
		os.Exit(1)
	}
	defer inventoryConn.Close()

	gw := NewGateway(
		log,
		orderv1.NewOrderServiceClient(orderConn),
		inventoryv1.NewInventoryServiceClient(inventoryConn),
		defaultRequestTimeout,
	)

	srv := &http.Server{
		Addr:    httpAddr,
		Handler: mw.RequestLogger(log)(gw.Routes()),
	}

	serveErr := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
	}()

	log.Info("api-gateway started", "addr", httpAddr, "order_addr", orderAddr, "inventory_addr", inventoryAddr)

	select {
	case err := <-serveErr:
		log.Error("http server error", "err", err)
	case <-ctx.Done():
		log.Info("shutdown signal received")
	}

	shCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shCtx); err != nil {
		log.Warn("graceful shutdown timed out; closing", "err", err)
		_ = srv.Close()
	} else {
		log.Info("graceful shutdown complete")
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
