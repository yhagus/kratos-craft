package server

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"buf.build/go/protovalidate"
	"github.com/go-kratos/kratos/v3/middleware"
	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

type violations map[string][]string

func (v violations) Error() string            { return "Validation failed" }
func (v violations) add(path, message string) { v[path] = append(v[path], message) }

type detail struct {
	Field  string   `json:"field"`
	Errors []string `json:"errors"`
}

func comparePaths(a, b string) int {
	left, right := strings.Split(a, "."), strings.Split(b, ".")
	return slices.CompareFunc(left, right, func(x, y string) int {
		i, e := strconv.Atoi(x)
		j, f := strconv.Atoi(y)
		if e == nil && f != nil {
			return -1
		}
		if e != nil && f == nil {
			return 1
		}
		if e == nil && f == nil && i != j {
			if i < j {
				return -1
			}
			return 1
		}
		return strings.Compare(x, y)
	})
}

func (v violations) details() []detail {
	result := make([]detail, 0, len(v))
	for path, messages := range v {
		result = append(result, detail{path, messages})
	}
	slices.SortFunc(result, func(a, b detail) int { return comparePaths(a.Field, b.Field) })
	return result
}

// Carry binding failures through path binding so validation can report all fields at once.
type bindingKey struct{}

func recordFailures(r *http.Request, v violations) error {
	if len(v) > 0 {
		*r = *r.WithContext(context.WithValue(r.Context(), bindingKey{}, v))
	}
	return nil
}

func validate(next middleware.Handler) middleware.Handler {
	return func(ctx context.Context, req any) (any, error) {
		msg := req.(proto.Message)
		failures, _ := ctx.Value(bindingKey{}).(violations)
		if failures == nil {
			failures = violations{}
		}
		if err := prepare(msg.ProtoReflect()); err != nil {
			return nil, err
		}
		if err := protovalidate.Validate(msg); err != nil {
			var ve *protovalidate.ValidationError
			if !errors.As(err, &ve) {
				return nil, err
			}

			for _, v := range ve.Violations {
				var path []string
				desc := msg.ProtoReflect().Descriptor()
				for _, el := range v.Proto.GetField().GetElements() {
					fd := desc.Fields().ByNumber(protoreflect.FieldNumber(el.GetFieldNumber()))
					if fd == nil {
						break
					}
					path = append(path, fd.JSONName())
					desc = fd.Message()
					if desc == nil || listWrapper(desc) {
						break
					}
					if el.HasIndex() {
						path = append(path, strconv.FormatUint(el.GetIndex(), 10))
					}
				}
				failures.add(strings.Join(path, "."), v.Proto.GetMessage())
			}
		}
		if len(failures) > 0 {
			return nil, failures
		}
		return next(ctx, req)
	}
}

// A single repeated values field gives updates native list presence in Protobuf.
func listWrapper(desc protoreflect.MessageDescriptor) bool {
	fields := desc.Fields()
	return fields.Len() == 1 && fields.Get(0).Name() == "values" && fields.Get(0).IsList()
}

func normalize(msg protoreflect.Message) {
	msg.Range(func(fd protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		switch {
		case fd.IsMap():
			return true
		case fd.IsList():
			if fd.Message() != nil {
				list := value.List()
				for i := 0; i < list.Len(); i++ {
					normalize(list.Get(i).Message())
				}
			}
		case fd.Message() != nil:
			normalize(value.Message())
		case fd.Kind() == protoreflect.StringKind:
			switch fd.Name() {
			case "email":
				msg.Set(fd, protoreflect.ValueOfString(strings.ToLower(strings.TrimSpace(value.String()))))
			case "name", "description", "search":
				msg.Set(fd, protoreflect.ValueOfString(strings.TrimSpace(value.String())))
			}
		}
		return true
	})
}

// Apply defaults only to absent fields. Explicit zeroes must reach Protovalidate.
func prepare(msg protoreflect.Message) error {
	fields := msg.Descriptor().Fields()
	for _, name := range []protoreflect.Name{"id", "session_id"} {
		if fd := fields.ByName(name); fd != nil && fd.Kind() == protoreflect.StringKind {
			value := msg.Get(fd).String()
			if len(value) != 36 || uuid.Validate(value) != nil {
				return badRequest
			}
		}
	}
	for name, n := range map[protoreflect.Name]int32{"page": 1, "limit": 20} {
		if fd := fields.ByName(name); fd != nil && fd.Kind() == protoreflect.Int32Kind && fd.HasPresence() && !msg.Has(fd) {
			msg.Set(fd, protoreflect.ValueOfInt32(n))
		}
	}
	normalize(msg)
	return nil
}
