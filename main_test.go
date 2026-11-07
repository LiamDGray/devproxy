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
	if !strings.Contains(out.String(), "http://localhost:8000/cli-test-app") {
		t.Errorf("expected list to contain folder URL http://localhost:8000/cli-test-app, got: %s", out.String())
	}
	if strings.Contains(out.String(), "cli-test-app.localhost") {
		t.Errorf("expected list not to contain subdomain URL cli-test-app.localhost")
	}

	// 3b. Alloc with --json
	out.Reset()
	err = runCLI([]string{"alloc", "cli-test-app", "--json", "--config", configPath}, &out)
	if err != nil {
		t.Fatalf("runCLI alloc --json failed: %v", err)
	}
	if !strings.Contains(out.String(), `"url":"http://localhost:8000/cli-test-app"`) {
		t.Errorf("expected alloc --json to contain top-level folder URL, got: %s", out.String())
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

func TestCLILaunchOptions(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")

	var out bytes.Buffer
	err := runCLI([]string{
		"register", "launchable-app", "18090",
		"--desc", "App with launcher",
		"--launch", "echo hello",
		"--dir", tmpDir,
		"--stop", "echo stopped",
		"--config", configPath,
	}, &out)
	if err != nil {
		t.Fatalf("runCLI register failed: %v", err)
	}

	reg, err := NewRegistry(configPath)
	if err != nil {
		t.Fatalf("failed to open registry: %v", err)
	}
	entry, found := reg.Get("launchable-app")
	if !found {
		t.Fatalf("expected launchable-app to exist")
	}
	if entry.LaunchCmd != "echo hello" {
		t.Errorf("expected LaunchCmd 'echo hello', got %q", entry.LaunchCmd)
	}
	if entry.LaunchDir != tmpDir {
		t.Errorf("expected LaunchDir %q, got %q", tmpDir, entry.LaunchDir)
	}
	if entry.StopCmd != "echo stopped" {
		t.Errorf("expected StopCmd 'echo stopped', got %q", entry.StopCmd)
	}
}

