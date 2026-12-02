package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/http"
	"os"
	"time"
)

type Local struct {
	URL, Token string
	server     *http.Server
}

func StartLocal(scratch string) (*Local, error) {
	if scratch == "" {
		scratch = os.TempDir()
	}
	if err := os.MkdirAll(scratch, 0700); err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	key := make([]byte, 32)
	rand.Read(key)
	token := hex.EncodeToString(key)
	s := &http.Server{Handler: Router(scratch, token, nil), ReadHeaderTimeout: 10 * time.Second}
	go s.Serve(ln)
	return &Local{"http://" + ln.Addr().String(), token, s}, nil
}
func (l *Local) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := l.server.Shutdown(ctx); err != nil {
		return l.server.Close()
	}
	return nil
}
