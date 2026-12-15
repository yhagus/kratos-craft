package server

import (
	"net/http"

	khttp "github.com/go-kratos/kratos/v3/transport/http"
)

func NewHTTPServer(addr string) *khttp.Server {
	if addr == "" {
		addr = ":8000"
	}
	srv := khttp.NewServer(khttp.Address(addr))
	srv.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok"}`))
	})
	return srv
}
