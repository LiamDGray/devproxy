package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"testing"
)

func routeToServerPort(t *testing.T, serverURL string) int {
	t.Helper()
	u, err := url.Parse(serverURL)
	if err != nil {
		t.Fatalf("parse server URL: %v", err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatalf("parse server port: %v", err)
	}
	return port
}

func TestForwardAuthDoesNotFollowRedirects(t *testing.T) {
	backendHits := 0
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		backendHits++
		w.WriteHeader(http.StatusOK)
	}))
	defer backend.Close()

	authServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/verify" {
			http.Redirect(w, r, "/login", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("login page"))
	}))
	defer authServer.Close()

	reg, err := NewRegistry(filepath.Join(t.TempDir(), "routes.json"))
	if err != nil {
		t.Fatal(err)
	}
	err = reg.Upsert(RouteEntry{
		Name:        "protected",
		Port:        routeToServerPort(t, backend.URL),
		ForwardAuth: authServer.URL + "/verify",
	})
	if err != nil {
		t.Fatal(err)
	}

	handler := NewProxyHandler(reg, 8000)
	req := httptest.NewRequest(http.MethodGet, "http://localhost:8000/protected/demo", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if backendHits != 0 {
		t.Fatalf("auth redirect was followed and backend was reached")
	}
	if w.Code == http.StatusOK {
		t.Fatalf("redirecting auth response was treated as allowed (status 200)")
	}
}

func TestForwardAuthDoesNotTrustSpoofedClientHeaders(t *testing.T) {
	var gotXFF, gotCF string
	authServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotXFF = r.Header.Get("X-Forwarded-For")
		gotCF = r.Header.Get("CF-Connecting-IP")
		w.WriteHeader(http.StatusOK)
	}))
	defer authServer.Close()

	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer backend.Close()

	reg, err := NewRegistry(filepath.Join(t.TempDir(), "routes.json"))
	if err != nil {
		t.Fatal(err)
	}
	err = reg.Upsert(RouteEntry{
		Name:        "protected",
		Port:        routeToServerPort(t, backend.URL),
		ForwardAuth: authServer.URL + "/verify",
	})
	if err != nil {
		t.Fatal(err)
	}

	handler := NewProxyHandler(reg, 8000)
	req := httptest.NewRequest(http.MethodGet, "http://localhost:8000/protected/demo", nil)
	req.RemoteAddr = "192.0.2.10:12345"
	req.Header.Set("X-Forwarded-For", "1.2.3.4")
	req.Header.Set("CF-Connecting-IP", "5.6.7.8")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected allowed request, got %d: %s", w.Code, w.Body.String())
	}
	if gotXFF == "1.2.3.4" {
		t.Fatalf("spoofed X-Forwarded-For was forwarded to auth service: %q", gotXFF)
	}
	if gotXFF != "192.0.2.10" {
		t.Fatalf("auth service X-Forwarded-For = %q, want peer IP %q", gotXFF, "192.0.2.10")
	}
	if gotCF != "" {
		t.Fatalf("untrusted CF-Connecting-IP was forwarded to auth service: %q", gotCF)
	}
}
