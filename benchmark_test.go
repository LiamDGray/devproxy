package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"testing"
)

func benchmarkUpstreamPort(b *testing.B, rawURL string) int {
	b.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		b.Fatalf("parse upstream URL: %v", err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		b.Fatalf("parse upstream port: %v", err)
	}
	return port
}

func BenchmarkReverseProxyGET(b *testing.B) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer upstream.Close()

	port := benchmarkUpstreamPort(b, upstream.URL)
	handler := NewProxyHandler(&Registry{}, 8000)
	proxy := handler.getReverseProxy(port)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodGet, "http://localhost:8000/data", nil)
		rec := httptest.NewRecorder()
		proxy.ServeHTTP(rec, req)
	}
}

func BenchmarkServeHTTPWithHealthCheck(b *testing.B) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.WriteHeader(http.StatusOK)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer upstream.Close()

	reg, err := NewRegistry(filepath.Join(b.TempDir(), "routes.json"))
	if err != nil {
		b.Fatal(err)
	}
	if err := reg.Upsert(RouteEntry{
		Name:       "bench-app",
		Port:       benchmarkUpstreamPort(b, upstream.URL),
		HealthPath: "/health",
	}); err != nil {
		b.Fatal(err)
	}
	handler := NewProxyHandler(reg, 8000)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodGet, "http://localhost:8000/bench-app/data", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
	}
}

func BenchmarkRegistryUpsert(b *testing.B) {
	reg, err := NewRegistry(filepath.Join(b.TempDir(), "routes.json"))
	if err != nil {
		b.Fatal(err)
	}
	entry := RouteEntry{
		Name:        "bench-app",
		Port:        18001,
		Description: "benchmark route",
		HealthPath:  "/health",
		LaunchCmd:   "true",
		StopCmd:     "true",
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := reg.Upsert(entry); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRegistryGet(b *testing.B) {
	reg, err := NewRegistry(filepath.Join(b.TempDir(), "routes.json"))
	if err != nil {
		b.Fatal(err)
	}
	if err := reg.Upsert(RouteEntry{Name: "bench-app", Port: 18001, HealthPath: "/health"}); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, found := reg.Get("bench-app"); !found {
			b.Fatal("registered route not found")
		}
	}
}

func BenchmarkRenderMarkdown(b *testing.B) {
	md := `# Service Architecture

This is a **benchmark** with a [link](https://example.com) and *emphasis*.

- First item
- Second item with ` + "`code`" + `

` + "```mermaid" + `
flowchart LR
    Client --> Proxy
    Proxy --> App
` + "```" + `
`

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = renderMarkdownToHTML(md)
	}
}
