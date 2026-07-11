package main

import (
	"log/slog"
	"net"
	"os"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	inventoryv1 "github.com/Ahmedfawzy2018/order-grpc-demo/gen/inventory/v1"
	orderv1 "github.com/Ahmedfawzy2018/order-grpc-demo/gen/order/v1"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	addr := envOr("ORDER_GRPC_ADDR", ":50051")
	inventoryAddr := envOr("INVENTORY_ADDR", "localhost:50052")

	// Lazy client to inventory-service; the connection is established on first
	// use. Insecure transport is fine on a private network / compose network.
	conn, err := grpc.NewClient(inventoryAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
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

	grpcServer := grpc.NewServer()
	orderv1.RegisterOrderServiceServer(grpcServer, NewServer(log, inventoryClient, defaultReserveTimeout))

	log.Info("order-service listening", "addr", addr, "inventory_addr", inventoryAddr)
	if err := grpcServer.Serve(lis); err != nil {
		log.Error("gRPC server stopped", "err", err)
		os.Exit(1)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
