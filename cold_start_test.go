package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestColdStartAPIRequestReturns503RetryAfterJSON(t *testing.T) {
	reg, err := NewRegistry(filepath.Join(t.TempDir(), "routes.json"))
	if err != nil {
		t.Fatal(err)
	}
	err = reg.Upsert(RouteEntry{
		Name:       "qwen4-uncensored",
		Port:       getFreeTestPort(t),
		HealthPath: "/health",
		LaunchCmd:  "true",
		NoFrontend: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	h := NewProxyHandler(reg, 8000)

	// POST JSON API request should get 503 + Retry-After + JSON (not 200 HTML splash)
	req := httptest.NewRequest(http.MethodPost, "http://localhost:8000/qwen4-uncensored/v1/chat/completions", strings.NewReader(`{"messages":[]}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 Service Unavailable, got %d (body=%s)", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Retry-After"); got == "" {
		t.Fatalf("expected Retry-After header to be set")
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("expected application/json Content-Type, got %q", ct)
	}
	var payload map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("expected valid JSON body, got error %v (body=%s)", err, rec.Body.String())
	}
	if payload["status"] != "starting" {
		t.Fatalf("expected status=starting, got %v", payload["status"])
	}
	if payload["service"] != "qwen4-uncensored" {
		t.Fatalf("expected service=qwen4-uncensored, got %v", payload["service"])
	}
}

func TestColdStartGETAcceptJSONReturns503(t *testing.T) {
	reg, err := NewRegistry(filepath.Join(t.TempDir(), "routes.json"))
	if err != nil {
		t.Fatal(err)
	}
	mustUpsert(t, reg, RouteEntry{
		Name:       "api-svc",
		Port:       getFreeTestPort(t),
		HealthPath: "/health",
		LaunchCmd:  "true",
	})

	h := NewProxyHandler(reg, 8000)
	req := httptest.NewRequest(http.MethodGet, "http://localhost:8000/api-svc/health", nil)
	req.Header.Set("Accept", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for Accept: application/json GET, got %d", rec.Code)
	}
}

func TestIdleReaperStopsOnlyIdleServices(t *testing.T) {
	reg, err := NewRegistry(filepath.Join(t.TempDir(), "routes.json"))
	if err != nil {
		t.Fatal(err)
	}
	mustUpsert(t, reg, RouteEntry{
		Name:           "idle-svc",
		Port:           18993,
		HealthPath:     "/health",
		LaunchCmd:      "true",
		StopCmd:        "true",
		IdleTimeoutSec: 60,
	})
	mustUpsert(t, reg, RouteEntry{
		Name:           "busy-svc",
		Port:           18994,
		HealthPath:     "/health",
		LaunchCmd:      "true",
		StopCmd:        "true",
		IdleTimeoutSec: 60,
	})
	mustUpsert(t, reg, RouteEntry{
		Name:           "pinned-svc",
		Port:           18995,
		HealthPath:     "/health",
		LaunchCmd:      "true",
		StopCmd:        "true",
		IdleTimeoutSec: 0, // disabled
	})

	l := NewLauncher(reg)
	now := time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return now }

	// Seed initial activity
	l.Touch("idle-svc")
	l.Touch("busy-svc")
	l.Touch("pinned-svc")

	// Advance 45s and touch busy-svc
	now = now.Add(45 * time.Second)
	l.Touch("busy-svc")

	// Advance 20s more (idle-svc=65s idle, busy-svc=20s idle, pinned-svc=65s but disabled)
	now = now.Add(20 * time.Second)

	var stopped []string
	reaped := l.ReapIdle(
		func(port int, path string) bool { return true },
		func(name string) error {
			stopped = append(stopped, name)
			return nil
		},
	)

	if len(reaped) != 1 || reaped[0] != "idle-svc" {
		t.Fatalf("expected only idle-svc to be reaped, got reaped=%v stopped=%v", reaped, stopped)
	}
}

func TestIdleReaperSeedsUnknownRunningServiceWithoutKilling(t *testing.T) {
	reg, err := NewRegistry(filepath.Join(t.TempDir(), "routes.json"))
	if err != nil {
		t.Fatal(err)
	}
	mustUpsert(t, reg, RouteEntry{
		Name:           "seeded-svc",
		Port:           18996,
		HealthPath:     "/health",
		LaunchCmd:      "true",
		StopCmd:        "true",
		IdleTimeoutSec: 60,
	})

	l := NewLauncher(reg)
	now := time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return now }

	// First check seeds lastSeen instead of immediately killing
	reaped := l.ReapIdle(
		func(port int, path string) bool { return true },
		func(name string) error { return nil },
	)
	if len(reaped) != 0 {
		t.Fatalf("expected 0 reaped on initial seed pass, got %v", reaped)
	}

	// After timeout elapses, it should be reaped
	now = now.Add(61 * time.Second)
	reaped = l.ReapIdle(
		func(port int, path string) bool { return true },
		func(name string) error { return nil },
	)
	if len(reaped) != 1 || reaped[0] != "seeded-svc" {
		t.Fatalf("expected seeded-svc to be reaped after timeout, got %v", reaped)
	}
}
