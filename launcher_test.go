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

	// Register a mock HTTP server using python3 -m http.server
	err = reg.Upsert(RouteEntry{
		Name:        "test-server",
		Port:        testPort,
		Description: "Mock test server",
		HealthPath:  "/",
		LaunchCmd:   fmt.Sprintf("python3 -m http.server %d --bind 127.0.0.1", testPort),
	})
	if err != nil {
		t.Fatalf("failed to upsert route: %v", err)
	}

	launcher := NewLauncher(reg)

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
	reg, _ := NewRegistry(configPath)

	testPort := getFreeTestPort(t)
	markerFile := filepath.Join(tmpDir, "stopped.marker")

	_ = reg.Upsert(RouteEntry{
		Name:        "custom-stop-app",
		Port:        testPort,
		LaunchCmd:   fmt.Sprintf("python3 -m http.server %d --bind 127.0.0.1", testPort),
		StopCmd:     fmt.Sprintf("touch %s && fuser -k -n tcp %d", markerFile, testPort),
	})

	launcher := NewLauncher(reg)
	_ = launcher.Launch("custom-stop-app")

	for i := 0; i < 30; i++ {
		if checkServiceHealth(testPort, "/") {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	_ = launcher.Stop("custom-stop-app")

	time.Sleep(200 * time.Millisecond)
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
		LaunchCmd:   fmt.Sprintf("python3 -m http.server %d --bind 127.0.0.1", testPort),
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
