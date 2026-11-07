package main

import (
	"bytes"
	"os"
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

func TestCLIPortCommand(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")

	var out bytes.Buffer
	// 1. Service not found
	err := runCLI([]string{"port", "nonexistent-app", "--config", configPath}, &out)
	if err == nil {
		t.Fatalf("expected error for nonexistent service, got nil")
	}

	// 2. Allocate service
	out.Reset()
	err = runCLI([]string{"alloc", "my-app", "--config", configPath}, &out)
	if err != nil {
		t.Fatalf("runCLI alloc failed: %v", err)
	}
	expectedPort := strings.TrimSpace(out.String())

	// 3. Query port
	out.Reset()
	err = runCLI([]string{"port", "my-app", "--config", configPath}, &out)
	if err != nil {
		t.Fatalf("runCLI port failed: %v", err)
	}
	if strings.TrimSpace(out.String()) != expectedPort {
		t.Errorf("expected port %s, got %s", expectedPort, strings.TrimSpace(out.String()))
	}
}

func TestCLIAllocMakefileAutoDetect(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")
	appDir := filepath.Join(tmpDir, "sample-project")
	_ = os.MkdirAll(appDir, 0755)

	// Create a Makefile with dev: and stop: targets
	makefilePath := filepath.Join(appDir, "Makefile")
	makefileContent := "dev:\n\techo running\nstop:\n\techo stopped\n"
	if err := os.WriteFile(makefilePath, []byte(makefileContent), 0644); err != nil {
		t.Fatalf("failed to write Makefile: %v", err)
	}

	var out bytes.Buffer
	err := runCLI([]string{"alloc", "sample-project", "--dir", appDir, "--config", configPath}, &out)
	if err != nil {
		t.Fatalf("runCLI alloc failed: %v", err)
	}

	reg, err := NewRegistry(configPath)
	if err != nil {
		t.Fatalf("failed to open registry: %v", err)
	}
	entry, found := reg.Get("sample-project")
	if !found {
		t.Fatalf("expected sample-project to exist")
	}
	if entry.LaunchDir != appDir {
		t.Errorf("expected LaunchDir %q, got %q", appDir, entry.LaunchDir)
	}
	if entry.LaunchCmd != "make dev" {
		t.Errorf("expected LaunchCmd 'make dev', got %q", entry.LaunchCmd)
	}
	if entry.StopCmd != "make stop" {
		t.Errorf("expected StopCmd 'make stop', got %q", entry.StopCmd)
	}
}

func TestCLIInitCommand(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")
	appDir := filepath.Join(tmpDir, "polyglot-node-app")
	_ = os.MkdirAll(appDir, 0755)

	var out bytes.Buffer
	err := runCLI([]string{"init", "polyglot-node-app", "--lang", "ts", "--dir", appDir, "--config", configPath}, &out)
	if err != nil {
		t.Fatalf("runCLI init failed: %v", err)
	}

	makefilePath := filepath.Join(appDir, "Makefile")
	data, err := os.ReadFile(makefilePath)
	if err != nil {
		t.Fatalf("expected Makefile to be created in %s: %v", appDir, err)
	}
	content := string(data)
	if !strings.Contains(content, "node:22-slim") {
		t.Errorf("expected Makefile to reference node:22-slim, got:\n%s", content)
	}
	if !strings.Contains(content, "RUNTIME ?= krun") {
		t.Errorf("expected Makefile to default to krun, got:\n%s", content)
	}
	if strings.Contains(content, "--userns") {
		t.Errorf("expected Makefile to have no --userns flag, got:\n%s", content)
	}

	// Verify it was registered in devproxy
	reg, err := NewRegistry(configPath)
	if err != nil {
		t.Fatalf("failed to open registry: %v", err)
	}
	entry, found := reg.Get("polyglot-node-app")
	if !found {
		t.Fatalf("expected polyglot-node-app in registry")
	}
	if entry.LaunchCmd != "make dev" {
		t.Errorf("expected LaunchCmd 'make dev', got %q", entry.LaunchCmd)
	}
	if entry.StopCmd != "make stop" {
		t.Errorf("expected StopCmd 'make stop', got %q", entry.StopCmd)
	}
}


