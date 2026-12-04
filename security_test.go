package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNewHTTPServerTimeoutsAndLimits(t *testing.T) {
	srv := newHTTPServer("127.0.0.1:0", http.NewServeMux())
	if srv.ReadHeaderTimeout <= 0 || srv.ReadHeaderTimeout > 10*time.Second {
		t.Fatalf("expected bounded ReadHeaderTimeout, got %v", srv.ReadHeaderTimeout)
	}
	if srv.IdleTimeout <= 0 {
		t.Fatalf("expected positive IdleTimeout, got %v", srv.IdleTimeout)
	}
	if srv.MaxHeaderBytes <= 0 || srv.MaxHeaderBytes > 2<<20 {
		t.Fatalf("expected bounded MaxHeaderBytes, got %d", srv.MaxHeaderBytes)
	}
}

func TestReverseProxyStripsSpoofedForwardedHeaders(t *testing.T) {
	var gotXFF, gotXFH string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotXFF = r.Header.Get("X-Forwarded-For")
		gotXFH = r.Header.Get("X-Forwarded-Host")
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	port := extractTestPort(t, upstream.URL)
	h := NewProxyHandler(&Registry{}, 8000)
	proxy := h.getReverseProxy(port)

	req := httptest.NewRequest(http.MethodGet, "http://app.localhost/hello", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("X-Forwarded-For", "1.2.3.4, 5.6.7.8")
	req.Header.Set("X-Forwarded-Host", "evil.example.com")
	rr := httptest.NewRecorder()

	proxy.ServeHTTP(rr, req)

	if strings.Contains(gotXFF, "1.2.3.4") {
		t.Fatalf("spoofed X-Forwarded-For leaked to upstream: %q", gotXFF)
	}
	if gotXFH != "app.localhost" {
		t.Fatalf("expected X-Forwarded-Host=app.localhost, got %q", gotXFH)
	}
}

func TestSecurityHeadersPresentOnDirectory(t *testing.T) {
	reg := newTestRegistry(t)
	h := NewProxyHandler(reg, 8000)

	req := httptest.NewRequest(http.MethodGet, "http://localhost:8000/", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if got := rr.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("expected X-Content-Type-Options=nosniff, got %q", got)
	}
	if got := rr.Header().Get("Referrer-Policy"); got == "" {
		t.Fatalf("expected non-empty Referrer-Policy header")
	}
}

func extractTestPort(t *testing.T, rawURL string) int {
	t.Helper()
	parts := strings.Split(rawURL, ":")
	var port int
	for _, c := range parts[len(parts)-1] {
		port = port*10 + int(c-'0')
	}
	return port
}

func newTestRegistry(t *testing.T) *Registry {
	t.Helper()
	r, err := NewRegistry(t.TempDir() + "/routes.json")
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	return r
}
