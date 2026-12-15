package server

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	khttp "github.com/go-kratos/kratos/v3/transport/http"
	"github.com/gorilla/mux"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"example.com/starter/internal/biz"
)

const badRequest biz.Failure = "BAD_REQUEST"

func decodeVars(r *http.Request, v any) error {
	if err := khttp.DefaultRequestVars(r, v); err != nil {
		return badRequest
	}
	return nil
}

func decodeBody(r *http.Request, v any) error {
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return badRequest
	}
	if len(data) == 0 {
		data = []byte("{}")
	}
	var obj map[string]any
	if json.Unmarshal(data, &obj) != nil || obj == nil {
		return badRequest
	}
	msg := v.(proto.Message)
	failures := violations{}
	for key := range r.URL.Query() {
		failures.add(key, "Unknown query parameter")
	}
	for key := range mux.Vars(r) {
		if _, ok := obj[key]; ok {
			failures.add(key, "Unexpected body field")
			delete(obj, key)
		}
	}
	checkKeys(obj, msg.ProtoReflect().Descriptor(), "", failures)
	data, err = json.Marshal(obj)
	if err != nil || protojson.Unmarshal(data, msg) != nil {
		return badRequest
	}
	return recordFailures(r, failures)
}

func checkKeys(obj map[string]any, desc protoreflect.MessageDescriptor, prefix string, failures violations) {
	for key, value := range obj {
		fd := desc.Fields().ByJSONName(key)
		path := prefix + key
		if fd == nil {
			failures.add(path, "Unknown field")
			delete(obj, key)
			continue
		}
		if fd.Message() == nil || fd.Message().ParentFile().Package() == "google.protobuf" {
			continue
		}
		if listWrapper(fd.Message()) {
			items, ok := value.([]any)
			if !ok {
				failures.add(path, "Expected an array")
				delete(obj, key)
				continue
			}
			obj[key] = map[string]any{"values": items}
			continue
		}
		if fd.IsList() {
			items, _ := value.([]any)
			for i, item := range items {
				child, _ := item.(map[string]any)
				checkKeys(child, fd.Message(), path+"."+strconv.Itoa(i)+".", failures)
			}
		} else if child, ok := value.(map[string]any); ok {
			checkKeys(child, fd.Message(), path+".", failures)
		}
	}
}

func decodeQuery(r *http.Request, v any) error {
	msg := v.(proto.Message)
	failures := violations{}
	fields := msg.ProtoReflect().Descriptor().Fields()
	for key, values := range r.URL.Query() {
		fd := fields.ByJSONName(key)
		if fd == nil || mux.Vars(r)[key] != "" {
			failures.add(key, "Unknown query parameter")
			continue
		}
		if len(values) != 1 {
			failures.add(key, "Expected one value")
			continue
		}
		switch fd.Kind() {
		case protoreflect.Int32Kind:
			n, err := strconv.ParseInt(values[0], 10, 32)
			if err != nil {
				failures.add(key, "Expected an integer")
				continue
			}
			msg.ProtoReflect().Set(fd, protoreflect.ValueOfInt32(int32(n)))
		case protoreflect.StringKind:
			msg.ProtoReflect().Set(fd, protoreflect.ValueOfString(values[0]))
		default:
			failures.add(key, "Unsupported query parameter")
		}
	}
	return recordFailures(r, failures)
}
