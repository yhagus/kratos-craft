package main

import (
	"log"
	"os"

	"github.com/go-kratos/kratos/v3"

	"example.com/starter/internal/server"
)

func main() {
	httpServer := server.NewHTTPServer(os.Getenv("HTTP_ADDR"))
	grpcServer := server.NewGRPCServer(os.Getenv("GRPC_ADDR"))
	app := kratos.New(kratos.Name("starter"), kratos.Server(httpServer, grpcServer))
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
