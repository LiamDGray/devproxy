package main

import (
	"fmt"
	"net"
	"path/filepath"
	"testing"
	"time"
)

func getFreeTestPort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to get free port: %v", err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func TestLauncherStartAndStop(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")

	reg, err := NewRegistry(configPath)
	if err != nil {
		t.Fatalf("failed to create registry: %v", err)
	}

	testPort := getFreeTestPort(t)

	// Register a mock HTTP server served by the Go test binary itself.
	err = reg.Upsert(RouteEntry{
		Name:        "test-server",
		Port:        testPort,
		Description: "Mock test server",
		HealthPath:  "/",
		LaunchCmd:   testHTTPServerCommand(t, testPort),
	})
	if err != nil {
		t.Fatalf("failed to upsert route: %v", err)
	}

	launcher := NewLauncher(reg)
	t.Cleanup(func() { _ = launcher.Stop("test-server") })

	// 1. Launch
	err = launcher.Launch("test-server")
	if err != nil {
		t.Fatalf("failed to launch: %v", err)
	}

	// Wait up to 3s for health
	started := false
	for i := 0; i < 30; i++ {
		if checkServiceHealth(testPort, "/") {
			started = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !started {
		t.Fatalf("server failed to start on port %d within 3s", testPort)
	}

	// 2. Stop
	err = launcher.Stop("test-server")
	if err != nil {
		t.Fatalf("failed to stop: %v", err)
	}

	// Wait up to 3s for port to close
	stopped := false
	for i := 0; i < 30; i++ {
		if !checkServiceHealth(testPort, "/") {
			stopped = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !stopped {
		t.Errorf("server did not stop on port %d within 3s", testPort)
	}
}

func TestLauncherCustomStopCommand(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")
	reg, err := NewRegistry(configPath)
	if err != nil {
		t.Fatalf("failed to create registry: %v", err)
	}

	testPort := getFreeTestPort(t)
	markerFile := filepath.Join(tmpDir, "stopped.marker")

	err = reg.Upsert(RouteEntry{
		Name:      "custom-stop-app",
		Port:      testPort,
		LaunchCmd: testHTTPServerCommand(t, testPort),
		StopCmd:   fmt.Sprintf("touch %s", shellQuote(markerFile)),
	})
	if err != nil {
		t.Fatalf("failed to upsert route: %v", err)
	}

	launcher := NewLauncher(reg)
	t.Cleanup(func() { _ = launcher.Stop("custom-stop-app") })
	if err := launcher.Launch("custom-stop-app"); err != nil {
		t.Fatalf("failed to launch: %v", err)
	}

	started := false
	for i := 0; i < 30; i++ {
		if checkServiceHealth(testPort, "/") {
			started = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !started {
		t.Fatalf("server failed to start on port %d within 3s", testPort)
	}

	if err := launcher.Stop("custom-stop-app"); err != nil {
		t.Fatalf("failed to stop: %v", err)
	}
	if !fileExists(markerFile) {
		t.Errorf("expected marker file %s to be created by StopCmd", markerFile)
	}
}

func TestLauncherDeterministicProcessGroupSurvival(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")

	reg, err := NewRegistry(configPath)
	if err != nil {
		t.Fatalf("failed to create registry: %v", err)
	}

	testPort := getFreeTestPort(t)

	err = reg.Upsert(RouteEntry{
		Name:        "daemon-survivor",
		Port:        testPort,
		Description: "Mock daemon without custom stop command",
		HealthPath:  "/",
		LaunchCmd:   testHTTPServerCommand(t, testPort),
	})
	if err != nil {
		t.Fatalf("failed to upsert route: %v", err)
	}

	launcher1 := NewLauncher(reg)
	if err := launcher1.Launch("daemon-survivor"); err != nil {
		t.Fatalf("failed to launch: %v", err)
	}

	// Wait for health
	started := false
	for i := 0; i < 30; i++ {
		if checkServiceHealth(testPort, "/") {
			started = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !started {
		t.Fatalf("server failed to start on port %d within 3s", testPort)
	}

	// Instantiate a FRESH launcher (simulating DevProxy daemon restart)
	launcher2 := NewLauncher(reg)
	t.Cleanup(func() { _ = launcher2.Stop("daemon-survivor") })

	// Stop using the fresh launcher instance
	if err := launcher2.Stop("daemon-survivor"); err != nil {
		t.Fatalf("failed to stop with fresh launcher: %v", err)
	}

	// Assert that port is released within 3s
	stopped := false
	for i := 0; i < 30; i++ {
		if !checkServiceHealth(testPort, "/") {
			stopped = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !stopped {
		// Clean up rogue process if test failed
		t.Errorf("server was not stopped deterministically across launcher instances on port %d", testPort)
	}
}

func fileExists(path string) bool {
	info, err := filepath.Glob(path)
	return err == nil && len(info) > 0
}
