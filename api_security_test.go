package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newAPITestHandler(t *testing.T) *ProxyHandler {
	t.Helper()
	reg, err := NewRegistry(t.TempDir() + "/routes.json")
	if err != nil {
		t.Fatal(err)
	}
	return NewProxyHandler(reg, 8000)
}

func TestAPIRejectsCrossOriginStateChange(t *testing.T) {
	handler := newAPITestHandler(t)
	payload := []byte(`{"name":"dynamic-app"}`)
	req := httptest.NewRequest(http.MethodPost, "http://localhost:8000/api/alloc", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin POST, got %d: %s", w.Code, w.Body.String())
	}
}

func TestAPIRejectsCrossSiteFetchMetadata(t *testing.T) {
	handler := newAPITestHandler(t)
	req := httptest.NewRequest(http.MethodPost, "http://localhost:8000/api/alloc", strings.NewReader(`{"name":"dynamic-app"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-site fetch metadata, got %d", w.Code)
	}
}

func TestAPIRejectsNonJSONContentType(t *testing.T) {
	handler := newAPITestHandler(t)
	req := httptest.NewRequest(http.MethodPost, "http://localhost:8000/api/alloc", strings.NewReader(`{"name":"dynamic-app"}`))
	req.Header.Set("Content-Type", "text/plain")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 for text/plain POST, got %d", w.Code)
	}
}

func TestAPIRejectsOversizedBody(t *testing.T) {
	handler := newAPITestHandler(t)
	body := strings.Repeat(" ", 2<<20) + `{}`
	req := httptest.NewRequest(http.MethodPost, "http://localhost:8000/api/alloc", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for oversized body, got %d", w.Code)
	}
}

func TestAPIRoutesHidesCommandMetadata(t *testing.T) {
	handler := newAPITestHandler(t)
	err := handler.reg.Upsert(RouteEntry{
		Name:        "secret-app",
		Port:        18080,
		LaunchCmd:   "echo secret-command",
		LaunchDir:   "/secret/dir",
		StopCmd:     "echo stop-secret",
		ForwardAuth: "http://auth.example/verify",
	})
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "http://localhost:8000/api/routes", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var routes []map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &routes); err != nil {
		t.Fatalf("decode routes: %v", err)
	}
	if len(routes) != 1 {
		t.Fatalf("expected one route, got %d", len(routes))
	}
	for _, field := range []string{"launch_cmd", "launch_dir", "stop_cmd", "forward_auth"} {
		if _, present := routes[0][field]; present {
			t.Fatalf("API response leaked sensitive route field %q: %v", field, routes[0])
		}
	}
	if routes[0]["name"] != "secret-app" {
		t.Fatalf("safe route fields missing: %v", routes[0])
	}
}

func TestManagementAuthToken(t *testing.T) {
	handler := newAPITestHandler(t)
	handler.SetAuthToken("correct-horse-battery-staple")

	req := httptest.NewRequest(http.MethodGet, "http://localhost:8000/api/routes", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", w.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "http://localhost:8000/api/routes", nil)
	req.Header.Set("Authorization", "Bearer correct-horse-battery-staple")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 with bearer token, got %d", w.Code)
	}
}

func TestUnknownHostIsRejected(t *testing.T) {
	handler := newAPITestHandler(t)
	req := httptest.NewRequest(http.MethodGet, "http://evil.example:8000/", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unknown Host, got %d", w.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "http://localhost:8000/", nil)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for localhost Host, got %d", w.Code)
	}
}

func TestAllowedHostCanBeConfigured(t *testing.T) {
	handler := newAPITestHandler(t)
	handler.SetAllowedHosts([]string{"node.tailnet.ts.net"})
	req := httptest.NewRequest(http.MethodGet, "http://node.tailnet.ts.net:8000/", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for explicitly allowed Host, got %d", w.Code)
	}
}

func TestIsLoopbackBind(t *testing.T) {
	for _, bind := range []string{"127.0.0.1", "localhost", "::1"} {
		if !isLoopbackBind(bind) {
			t.Errorf("expected %q to be loopback", bind)
		}
	}
	for _, bind := range []string{"0.0.0.0", "", "192.168.1.10", "node.tailnet.ts.net"} {
		if isLoopbackBind(bind) {
			t.Errorf("expected %q to be non-loopback", bind)
		}
	}
}

func TestReverseProxyStripsAdditionalForwardingHeaders(t *testing.T) {
	var got http.Header
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	h := NewProxyHandler(&Registry{}, 8000)
	proxy := h.getReverseProxy(extractTestPort(t, upstream.URL))
	req := httptest.NewRequest(http.MethodGet, "http://localhost:8000/app/", nil)
	for _, header := range []string{"X-Real-IP", "X-Forwarded-Port", "X-Forwarded-Prefix", "CF-Connecting-IP", "True-Client-IP"} {
		req.Header.Set(header, "1.2.3.4")
	}
	w := httptest.NewRecorder()
	proxy.ServeHTTP(w, req)

	for _, header := range []string{"X-Real-IP", "X-Forwarded-Port", "X-Forwarded-Prefix", "CF-Connecting-IP", "True-Client-IP"} {
		if got.Get(header) != "" {
			t.Errorf("untrusted forwarding header %s leaked upstream: %q", header, got.Get(header))
		}
	}
}
