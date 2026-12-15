package server

import (
	_ "embed"
	"net/http"

	swagger "github.com/alexliesenfeld/go-swagger-ui"
	khttp "github.com/go-kratos/kratos/v3/transport/http"
)

//go:embed openapi.swagger.json
var spec []byte

func registerDocs(srv *khttp.Server) {
	ui := swagger.NewHandler(swagger.WithBasePath("/docs"), swagger.WithSpecURL("/openapi.json"), swagger.WithValidatorURL(false, ""))
	srv.Handle("/docs", ui)
	srv.HandlePrefix("/docs/", ui)
	srv.HandleFunc("/openapi.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(spec) // the client went away
	})
}
