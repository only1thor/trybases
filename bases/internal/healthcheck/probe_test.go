package healthcheck_test

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"bases/internal/healthcheck"
)

func TestProbe_TCP_Healthy(t *testing.T) {
	t.Parallel()
	lc := net.ListenConfig{}
	ln, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()
	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatal("expected *net.TCPAddr")
	}
	port := tcpAddr.Port

	got := healthcheck.Probe(context.Background(), "127.0.0.1", port, "")
	if !got {
		t.Error("Probe: got false, want true for listening port")
	}
}

func TestProbe_TCP_Unhealthy(t *testing.T) {
	t.Parallel()
	got := healthcheck.Probe(context.Background(), "127.0.0.1", 1, "")
	if got {
		t.Error("Probe: got true, want false for closed port")
	}
}

func TestProbe_HTTP_Healthy(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	host, portStr, _ := net.SplitHostPort(srv.Listener.Addr().String())
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatal(err)
	}

	got := healthcheck.Probe(context.Background(), host, port, "/healthz")
	if !got {
		t.Error("Probe: got false, want true for 200 health endpoint")
	}
}

func TestProbe_HTTP_Unhealthy(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	host, portStr, _ := net.SplitHostPort(srv.Listener.Addr().String())
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatal(err)
	}

	got := healthcheck.Probe(context.Background(), host, port, "/healthz")
	if got {
		t.Error("Probe: got true, want false for 500 health endpoint")
	}
}

func TestProbe_ContextCancelled(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got := healthcheck.Probe(ctx, "127.0.0.1", 1, "")
	if got {
		t.Error("Probe: got true, want false for cancelled context")
	}
}
