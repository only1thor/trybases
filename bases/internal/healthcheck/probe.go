package healthcheck

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"
)

const probeTimeout = 5 * time.Second

// Probe checks whether a service is healthy.
// If healthPath is non-empty, performs an HTTP GET to http://ip:port/healthPath.
// Otherwise, performs a TCP connect to ip:port.
// Returns true if healthy, false otherwise.
func Probe(ctx context.Context, ip string, port int, healthPath string) bool {
	if ctx.Err() != nil {
		return false
	}
	if healthPath != "" {
		return probeHTTP(ctx, ip, port, healthPath)
	}
	return probeTCP(ctx, ip, port)
}

func probeTCP(ctx context.Context, ip string, port int) bool {
	addr := fmt.Sprintf("%s:%d", ip, port)
	d := net.Dialer{Timeout: probeTimeout}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func probeHTTP(ctx context.Context, ip string, port int, path string) bool {
	url := fmt.Sprintf("http://%s:%d%s", ip, port, path)
	client := &http.Client{Timeout: probeTimeout}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}
