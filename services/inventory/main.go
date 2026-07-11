package main

import (
	"log/slog"
	"net"
	"os"

	"google.golang.org/grpc"

	inventoryv1 "github.com/Ahmedfawzy2018/order-grpc-demo/gen/inventory/v1"
)

// defaultSeed is the demo stock the service starts with. Replaced by a real
// data store (Postgres) in the roadmap.
var defaultSeed = map[string]int32{
	"sku-1": 10,
	"sku-2": 5,
	"sku-3": 0,
}

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	addr := envOr("INVENTORY_GRPC_ADDR", ":50052")

	lis, err := net.Listen("tcp", addr)
	if err != nil {
		log.Error("failed to listen", "addr", addr, "err", err)
		os.Exit(1)
	}

	grpcServer := grpc.NewServer()
	inventoryv1.RegisterInventoryServiceServer(grpcServer, NewServer(log, defaultSeed))

	log.Info("inventory-service listening", "addr", addr)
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
