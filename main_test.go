package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIOperations(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")

	// 1. Allocate
	var out bytes.Buffer
	err := runCLI([]string{"alloc", "cli-test-app", "--desc", "Test App", "--config", configPath}, &out)
	if err != nil {
		t.Fatalf("runCLI alloc failed: %v", err)
	}
	portStr := strings.TrimSpace(out.String())
	if portStr == "" {
		t.Fatalf("expected port number output, got empty")
	}

	// 2. Allocate again (idempotent, same port)
	out.Reset()
	err = runCLI([]string{"alloc", "cli-test-app", "--config", configPath}, &out)
	if err != nil {
		t.Fatalf("runCLI alloc second failed: %v", err)
	}
	if strings.TrimSpace(out.String()) != portStr {
		t.Errorf("expected idempotent port %s, got %s", portStr, strings.TrimSpace(out.String()))
	}

	// 3. List
	out.Reset()
	err = runCLI([]string{"list", "--config", configPath}, &out)
	if err != nil {
		t.Fatalf("runCLI list failed: %v", err)
	}
	if !strings.Contains(out.String(), "cli-test-app") {
		t.Errorf("expected list to contain cli-test-app")
	}

	// 4. Remove
	out.Reset()
	err = runCLI([]string{"remove", "cli-test-app", "--config", configPath}, &out)
	if err != nil {
		t.Fatalf("runCLI remove failed: %v", err)
	}

	// Verify removed
	out.Reset()
	err = runCLI([]string{"list", "--config", configPath}, &out)
	if err != nil {
		t.Fatalf("runCLI list failed: %v", err)
	}
	if strings.Contains(out.String(), "cli-test-app") {
		t.Errorf("expected cli-test-app to be removed from list")
	}
}
