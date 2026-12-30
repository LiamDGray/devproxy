package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInspectRepoMetadataReflectsEntryFields(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Docs"), 0600); err != nil {
		t.Fatal(err)
	}
	readmeOnly := inspectRepoMetadata(dir, RouteEntry{Name: "x", Description: "docs", NoFrontend: true})
	interactive := inspectRepoMetadata(dir, RouteEntry{Name: "x", Description: "mcp", LaunchCmd: "echo run"})
	if readmeOnly.Kind != "readme_only" {
		t.Fatalf("expected readme_only, got %q", readmeOnly.Kind)
	}
	if interactive.Kind != "interactive_demo" {
		t.Fatalf("metadata cache returned stale entry-dependent result: got %q", interactive.Kind)
	}
}

func TestNewLauncherDoesNotFallbackToCWD(t *testing.T) {
	cwd := t.TempDir()
	oldWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(cwd); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldWD) })
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")

	reg := newTestRegistry(t)
	launcher := NewLauncher(reg)
	if launcher.initErr == nil {
		t.Fatal("expected NewLauncher to report a missing config directory")
	}
	if _, err := os.Stat(filepath.Join(cwd, ".config")); !os.IsNotExist(err) {
		t.Fatalf("NewLauncher created a CWD-relative config directory: %v", err)
	}
}

func TestNewLauncherReportsMkdirFailure(t *testing.T) {
	xdg := t.TempDir()
	if err := os.WriteFile(filepath.Join(xdg, "devproxy"), []byte("blocker"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", xdg)
	reg := newTestRegistry(t)
	launcher := NewLauncher(reg)
	if launcher.initErr == nil {
		t.Fatal("expected NewLauncher to report a directory creation failure")
	}
}

func TestOnDemandLaunchErrorIsReported(t *testing.T) {
	reg := newTestRegistry(t)
	err := reg.Upsert(RouteEntry{
		Name:       "broken-app",
		Port:       getFreeTestPort(t),
		HealthPath: "/",
		LaunchCmd:  "true",
		LaunchDir:  filepath.Join(t.TempDir(), "missing-dir"),
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := NewProxyHandler(reg, 8000)
	req := httptest.NewRequest(http.MethodGet, "http://localhost:8000/broken-app/health", nil)
	req.Header.Set("Accept", "application/json")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Failed to launch") {
		t.Fatalf("launch failure was not surfaced to the API client: %s", w.Body.String())
	}
}

func TestPrintUsageDocumentsFlagsAndAliases(t *testing.T) {
	var buf bytes.Buffer
	printUsage(&buf)
	out := buf.String()
	for _, want := range []string{
		"--idle-timeout", "--no-frontend", "--config", "--auth-token", "--allowed-host",
		"register", "start", "rm", "delete", "ls",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("printUsage did not document %q", want)
		}
	}
}

type trackingBody struct {
	read bool
}

func (b *trackingBody) Read(p []byte) (int, error) {
	if b.read {
		return 0, io.EOF
	}
	b.read = true
	return copy(p, "ok"), nil
}

func (b *trackingBody) Close() error { return nil }

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCheckServiceHealthDrainsBody(t *testing.T) {
	body := &trackingBody{}
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       body,
			Header:     make(http.Header),
			Request:    req,
		}, nil
	})}
	if !checkServiceHealthWithClient(client, 18999, "/") {
		t.Fatal("expected health check to succeed")
	}
	if !body.read {
		t.Fatal("health check closed the response body without draining it")
	}
}
