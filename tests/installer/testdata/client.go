package main

import (
	"context"
	"log"
	"os"
	"time"

	healthv1 "example.org/acme/accounts/api/health/v1"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

func main() {
	conn, err := grpc.NewClient(os.Args[1], grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	client := healthv1.NewHealthServiceClient(conn)
	live, err := client.Live(ctx, &healthv1.LiveRequest{})
	if err != nil || live.GetStatus() != "ok" {
		log.Fatalf("Live: %v %v", live, err)
	}
	// A transport failure can also be Unavailable. Require the application
	// error that identifies a request served with a missing dependency.
	_, err = client.Check(ctx, &healthv1.CheckRequest{})
	if status.Code(err) != codes.Unavailable {
		log.Fatalf("Check: %v", err)
	}
	for _, detail := range status.Convert(err).Details() {
		if info, ok := detail.(*errdetails.ErrorInfo); ok && info.Reason == "SERVICE_UNAVAILABLE" {
			return
		}
	}
	log.Fatalf("Check lacks SERVICE_UNAVAILABLE: %v", err)
}
