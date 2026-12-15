package main

import (
	"context"
	"log"
	"os"
	"time"

	healthv1 "example.org/acme/accounts/api/health/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func main() {
	conn, err := grpc.NewClient(os.Args[1], grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	result, err := healthv1.NewHealthServiceClient(conn).Check(ctx, &healthv1.CheckRequest{})
	if err != nil || result.GetStatus() != "ok" {
		log.Fatalf("Check: %v %v", result, err)
	}
}
