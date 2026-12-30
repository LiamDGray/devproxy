package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	// The test binary doubles as a small HTTP server for launcher tests, so
	// those tests do not depend on python3 being installed.
	if port := os.Getenv("DEVPROXY_TEST_HELPER_PORT"); port != "" {
		mux := http.NewServeMux()
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok"))
		})
		if err := http.ListenAndServe("127.0.0.1:"+port, mux); err != nil {
			fmt.Fprintf(os.Stderr, "devproxy test helper server: %v\n", err)
			os.Exit(1)
		}
		return
	}

	// Keep every test run away from the real user's home, config and cache.
	tmp, err := os.MkdirTemp("", "devproxy-test-home-")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create isolated test home: %v\n", err)
		os.Exit(1)
	}
	os.Setenv("HOME", tmp)
	os.Setenv("USERPROFILE", tmp)
	os.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, ".config"))

	code := m.Run()
	_ = os.RemoveAll(tmp)
	os.Exit(code)
}

func testHTTPServerCommand(t *testing.T, port int) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("locate test binary: %v", err)
	}
	return fmt.Sprintf("DEVPROXY_TEST_HELPER_PORT=%d %s", port, shellQuote(exe))
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
