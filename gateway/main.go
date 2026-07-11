package main

import (
	"log/slog"
	"net/http"
	"os"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	inventoryv1 "github.com/Ahmedfawzy2018/order-grpc-demo/gen/inventory/v1"
	orderv1 "github.com/Ahmedfawzy2018/order-grpc-demo/gen/order/v1"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	httpAddr := envOr("GATEWAY_HTTP_ADDR", ":8080")
	orderAddr := envOr("ORDER_ADDR", "localhost:50051")
	inventoryAddr := envOr("INVENTORY_ADDR", "localhost:50052")

	orderConn, err := grpc.NewClient(orderAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Error("failed to create order client", "addr", orderAddr, "err", err)
		os.Exit(1)
	}
	defer orderConn.Close()

	inventoryConn, err := grpc.NewClient(inventoryAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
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

	log.Info("api-gateway listening", "addr", httpAddr, "order_addr", orderAddr, "inventory_addr", inventoryAddr)
	if err := http.ListenAndServe(httpAddr, gw.Routes()); err != nil {
		log.Error("http server stopped", "err", err)
		os.Exit(1)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
