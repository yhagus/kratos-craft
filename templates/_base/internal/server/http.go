package server

import (
	"encoding/json"
	"net/http"

	khttp "github.com/go-kratos/kratos/v3/transport/http"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	healthv1 "example.com/starter/api/health/v1"
	"example.com/starter/internal/biz"
)

func NewHTTPServer(addr string, health healthv1.HealthServiceHTTPServer, docsEnabled bool) *khttp.Server {
	missing := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { encodeError(w, r, biz.Failure("NOT_FOUND")) })
	srv := khttp.NewServer(
		khttp.Address(addr), khttp.Middleware(validate), khttp.ErrorEncoder(encodeError), khttp.ResponseEncoder(encodeResponse),
		khttp.RequestDecoder(decodeBody), khttp.RequestVarsDecoder(decodeVars), khttp.RequestQueryDecoder(decodeQuery),
		khttp.NotFoundHandler(missing), khttp.MethodNotAllowedHandler(missing),
	)
	healthv1.RegisterHealthServiceHTTPServer(srv, health)
	if docsEnabled {
		registerDocs(srv)
	}
	return srv
}

func encodeResponse(w http.ResponseWriter, _ *http.Request, value any) error {
	msg := value.(proto.Message)
	data, err := (protojson.MarshalOptions{EmitUnpopulated: true}).Marshal(msg)
	if err != nil {
		return err
	}
	// Only non-paginated list responses use bare arrays.
	fields := msg.ProtoReflect().Descriptor().Fields()
	if fields.Len() == 1 && fields.Get(0).Name() == "items" && fields.Get(0).IsList() {
		var wrapper struct{ Items json.RawMessage }
		if err := json.Unmarshal(data, &wrapper); err != nil {
			return err
		}
		data = wrapper.Items
	}
	w.Header().Set("Content-Type", "application/json")
	_, err = w.Write(data)
	return err
}
