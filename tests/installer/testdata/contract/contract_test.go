package contract_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"

	v1 "example.com/contract/api/probe/v1"
)

const id = "0190c69b-5145-77ac-a247-708f931ce9b1"

// TestTransport drives the probe operations of the running server over HTTP
// and gRPC.
func TestTransport(t *testing.T) {
	base, rpcAddr := startServer(t)
	request := func(path, body string, want int, out any) {
		t.Helper()
		req, err := http.NewRequest("PATCH", base+"/api/v1/probes/"+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("%s: got %d want %d", path, res.StatusCode, want)
		}
		if err := json.NewDecoder(res.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}
	var p struct {
		StatusCode         int
		ErrorCode, Message string
		Details            []struct {
			Field  string
			Errors []string
		}
	}
	request(id, "", 400, &p)
	if p.StatusCode != 400 || p.ErrorCode != "VALIDATION_FAILED" || len(p.Details) != 1 || p.Details[0].Field != "email" {
		t.Fatalf("%+v", p)
	}
	conn, err := grpc.NewClient(rpcAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	client := v1.NewProbeServiceClient(conn)
	raw := `{"email":"bad","permissions":["",""],"items":[{"quantity":1},{"quantity":1},{},{"quantity":1},{"quantity":1},{"quantity":1},{"quantity":1},{"quantity":1},{"quantity":1},{"quantity":1},{}]}`
	request(id, raw, 400, &p)
	var fields []string
	for _, d := range p.Details {
		if len(d.Errors) == 0 {
			t.Fatal(d)
		}
		fields = append(fields, d.Field)
	}
	want := []string{"email", "items.2.quantity", "items.10.quantity", "permissions"}
	if !slices.Equal(fields, want) {
		t.Fatalf("HTTP: %+v", p)
	}
	in := &v1.UpdateRequest{}
	if err := protojson.Unmarshal([]byte(raw), in); err != nil {
		t.Fatal(err)
	}
	in.Id = id
	_, err = client.Update(t.Context(), in)
	s := status.Convert(err)
	if s.Code() != codes.InvalidArgument || len(s.Details()) != 2 {
		t.Fatalf("RPC: %v", s)
	}
	if s.Details()[0].(*errdetails.ErrorInfo).Reason != "VALIDATION_FAILED" {
		t.Fatal(s)
	}
	fields = nil
	for _, v := range s.Details()[1].(*errdetails.BadRequest).FieldViolations {
		fields = append(fields, v.Field)
	}
	if !slices.Equal(fields, want) {
		t.Fatalf("RPC: %+v", fields)
	}
	for _, tc := range []struct {
		code string
		http int
		rpc  codes.Code
	}{
		{"BAD_REQUEST", 400, codes.InvalidArgument},
		{"AUTH_UNAUTHENTICATED", 401, codes.Unauthenticated},
		{"AUTH_FORBIDDEN", 403, codes.PermissionDenied},
		{"NOT_FOUND", 404, codes.NotFound},
		{"ROLE_NAME_TAKEN", 409, codes.AlreadyExists},
		{"USER_EMAIL_TAKEN", 409, codes.AlreadyExists},
		{"ROLE_PROTECTED", 409, codes.FailedPrecondition},
		{"RATE_LIMITED", 429, codes.ResourceExhausted},
		{"INTERNAL_ERROR", 500, codes.Internal},
		{"SERVICE_UNAVAILABLE", 503, codes.Unavailable},
	} {
		name := "fail:" + tc.code
		p.Details = nil
		request(id, `{"email":"a@example.com","name":"`+name+`"}`, tc.http, &p)
		if p.ErrorCode != tc.code || p.StatusCode != tc.http || p.Details != nil || strings.Contains(p.Message, "private") {
			t.Fatalf("HTTP: %+v", p)
		}
		_, err := client.Update(t.Context(), &v1.UpdateRequest{Id: id, Email: "a@example.com", Name: &name})
		s := status.Convert(err)
		if s.Code() != tc.rpc || strings.Contains(s.Message(), "private") || len(s.Details()) != 1 || s.Details()[0].(*errdetails.ErrorInfo).Reason != tc.code {
			t.Fatalf("%s: %v", tc.code, s)
		}
	}
	for _, bad := range []struct{ path, body string }{{id, "{"}, {"wrong", "{}"}} {
		request(bad.path, bad.body, 400, &p)
		if p.ErrorCode != "BAD_REQUEST" || p.Details != nil {
			t.Fatal(p)
		}
	}
	request(id+"?extra=1", `{"bad":1,"email":"x","items":[{"unknown":1}]}`, 400, &p)
	fields = nil
	for _, d := range p.Details {
		fields = append(fields, d.Field)
	}
	if !slices.Equal(fields, []string{"bad", "email", "extra", "items.0.quantity", "items.0.unknown"}) {
		t.Fatal(p)
	}
	for _, present := range []bool{false, true} {
		raw := `{"email":"  Me@Example.com "}`
		if present {
			raw = `{"email":" Me@Example.com ","roleIds":[],"name":"  "}`
		}
		var result []map[string]any
		request(id, raw, 200, &result)
		if len(result) != 1 {
			t.Fatal(result)
		}
		view := result[0]
		if ip, ok := view["ip"]; !ok || ip != nil || view["id"] != id || view["email"] != "me@example.com" || view["namePresent"] != present || view["rolesPresent"] != present || view["name"] != "" {
			t.Fatal(view)
		}
		in := &v1.UpdateRequest{}
		if present {
			in.RoleIds = &v1.RoleIDs{}
			name := "  "
			in.Name = &name
		}
		in.Email = "  Me@Example.com "
		in.Id = id
		out, err := client.Update(t.Context(), in)
		if err != nil || len(out.Items) != 1 || out.Items[0].RolesPresent != present || out.Items[0].NamePresent != present || out.Items[0].Email != "me@example.com" || out.Items[0].Name != "" {
			t.Fatalf("%v %v", out, err)
		}
	}
	request(id, `{"roleIds":["invalid"],"email":"a@example.com"}`, 400, &p)
	if len(p.Details) != 1 || p.Details[0].Field != "roleIds" {
		t.Fatal(p)
	}
	_, err = client.Update(t.Context(), &v1.UpdateRequest{Id: "invalid"})
	s = status.Convert(err)
	if s.Code() != codes.InvalidArgument || len(s.Details()) != 1 || s.Details()[0].(*errdetails.ErrorInfo).Reason != "BAD_REQUEST" {
		t.Fatal(s)
	}
	for _, tc := range []struct {
		query       string
		page, limit int32
		search      string
	}{
		{"", 1, 20, ""}, {"?page=3&limit=99&search=%20Ann%20", 3, 99, "Ann"},
	} {
		res, err := http.DefaultClient.Get(base + "/api/v1/probes" + tc.query)
		if err != nil {
			t.Fatal(err)
		}
		var result struct {
			Page, Limit int32
			Search      string
			Items       []any
		}
		err = json.NewDecoder(res.Body).Decode(&result)
		res.Body.Close()
		if err != nil || res.StatusCode != 200 || result.Page != tc.page || result.Limit != tc.limit || result.Search != tc.search || result.Items == nil {
			t.Fatalf("HTTP list: %+v %v", result, err)
		}
	}
	res, err := http.DefaultClient.Get(base + "/api/v1/probes?limit=101&page=bad&unknown=1")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if err := json.NewDecoder(res.Body).Decode(&p); err != nil || res.StatusCode != 400 || len(p.Details) != 3 || p.Details[0].Field != "limit" || p.Details[1].Field != "page" || p.Details[2].Field != "unknown" {
		t.Fatalf("query: %+v %v", p, err)
	}
	list, err := client.List(t.Context(), &v1.ListRequest{Search: " Ann "})
	if err != nil || list.Page != 1 || list.Limit != 20 || list.Search != "Ann" {
		t.Fatalf("RPC list: %v %v", list, err)
	}
}

// startServer builds the project's server and runs its API without a
// database or Redis, which the probe operations do not need.
func startServer(t *testing.T) (base, rpcAddr string) {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "server.exe")
	if out, err := exec.Command("go", "build", "-mod=readonly", "-o", binary, "./cmd/server").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	addr, rpcAddr := freeAddr(t), freeAddr(t)
	ctx, cancel := context.WithCancel(context.Background())
	run := exec.CommandContext(ctx, binary, "api")
	run.Env = []string{"APP_ENV=development", "HTTP_ADDR=" + addr, "GRPC_ADDR=" + rpcAddr, "DB_ADDR=127.0.0.1:0", "REDIS_ADDR=127.0.0.1:0"}
	var logs bytes.Buffer
	run.Stdout, run.Stderr = &logs, &logs
	if err := run.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		_ = run.Wait() // the cancelled context kills the server
		if t.Failed() {
			t.Logf("server logs:\n%s", logs.String())
		}
	})
	base = "http://" + addr
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		res, err := http.Get(base + "/livez")
		if err == nil {
			res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return base, rpcAddr
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not start: %v", err)
		}
	}
}

func freeAddr(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().String()
}
