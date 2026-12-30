package main

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPprofServerRejectsNonLoopback(t *testing.T) {
	if _, err := startPprofServer("0.0.0.0:0"); err == nil {
		t.Fatal("expected non-loopback pprof address to be rejected")
	}
}

func TestPprofServerServesLoopbackDebugPage(t *testing.T) {
	ln, err := startPprofServer("127.0.0.1:0")
	if err != nil {
		t.Fatalf("start pprof server: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + ln.Addr().String() + "/debug/pprof/")
	if err != nil {
		t.Fatalf("fetch pprof index: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read pprof index: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pprof index status = %d, want 200", resp.StatusCode)
	}
	if !strings.Contains(string(body), "Types of profiles available") {
		t.Fatalf("pprof index did not look like the profiling index: %q", string(body))
	}
}
