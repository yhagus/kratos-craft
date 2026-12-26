package support

import (
	"bytes"
	"regexp"
	"strings"
	"sync"
)

// AnyPort is the environment that makes a server listen on free ports of the
// system's choice, which ServerLog.Addr then tells. A port that the test picks
// beforehand can be taken by another program before the server listens on it.
var AnyPort = []string{"HTTP_ADDR=127.0.0.1:0", "GRPC_ADDR=127.0.0.1:0"}

// listenAddr finds the address in a text or JSON log line.
var listenAddr = regexp.MustCompile(`\baddr"?[=:]"?([\d.]+:\d+)`)

// ServerLog collects the output of a server that may still be writing. The
// zero value is ready to use.
type ServerLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *ServerLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *ServerLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

// Addr returns the address on which the server listens for transport, "HTTP"
// or "gRPC". It is empty until the server listens.
func (l *ServerLog) Addr(transport string) string {
	for line := range strings.Lines(l.String()) {
		if !strings.Contains(line, "["+transport+"] server listening") {
			continue
		}
		if m := listenAddr.FindStringSubmatch(line); m != nil {
			return m[1]
		}
	}
	return ""
}
