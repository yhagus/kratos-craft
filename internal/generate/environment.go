package generate

import (
	"bytes"
	"crypto/rand"
	"fmt"
)

func LocalEnvironment(example []byte) []byte {
	var env bytes.Buffer
	for {
		prefix, rest, found := bytes.Cut(example, []byte("=replace-me-with-32-random-bytes-in-hex"))
		env.Write(prefix)
		if !found {
			return env.Bytes()
		}
		var secret [32]byte
		rand.Read(secret[:])
		fmt.Fprintf(&env, "=%x", secret)
		example = rest
	}
}
