package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadmeDocsDoNotReadSymlink(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("SECRET-CONTENT"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "README.md")); err != nil {
		t.Skipf("cannot create symlink on this platform: %v", err)
	}

	reg, err := NewRegistry(filepath.Join(t.TempDir(), "routes.json"))
	if err != nil {
		t.Fatal(err)
	}
	err = reg.Upsert(RouteEntry{
		Name:       "demo",
		Port:       getFreeTestPort(t),
		LaunchDir:  dir,
		NoFrontend: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	handler := NewProxyHandler(reg, 8000)
	req := httptest.NewRequest(http.MethodGet, "http://localhost:8000/demo/", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	body := w.Body.String()
	if strings.Contains(body, "SECRET-CONTENT") {
		t.Fatalf("README symlink content was served: %s", body)
	}
	if !strings.Contains(body, "No README.md was found") {
		t.Fatalf("expected fallback when README is not a regular file, got: %s", body)
	}
}
