package main

import (
	"fmt"
	"net"
	"path/filepath"
	"runtime"
	"testing"
)

func getFreeTestPort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to get free port: %v", err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port
}

func TestLauncherStartAndStop(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows launcher shell runtime is tracked in issue #13")
	}
	requireTool(t, "bash")
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")

	reg, err := NewRegistry(configPath)
	if err != nil {
		t.Fatalf("failed to create registry: %v", err)
	}

	testPort := getFreeTestPort(t)
	ready := newReadyListener(t)
	readyPort := ready.Addr().(*net.TCPAddr).Port

	err = reg.Upsert(RouteEntry{
		Name:        "test-server",
		Port:        testPort,
		Description: "Mock test server",
		HealthPath:  "/",
		LaunchCmd:   testHTTPServerCommand(t, testPort, readyPort),
	})
	if err != nil {
		t.Fatalf("failed to upsert route: %v", err)
	}

	launcher := NewLauncher(reg)
	t.Cleanup(func() { _ = launcher.Stop("test-server") })

	if err := launcher.Launch("test-server"); err != nil {
		t.Fatalf("failed to launch: %v", err)
	}
	waitForHelperReady(t, ready)
	if !checkServiceHealth(testPort, "/") {
		t.Fatalf("server is not healthy after readiness signal on port %d", testPort)
	}

	if err := launcher.Stop("test-server"); err != nil {
		t.Fatalf("failed to stop: %v", err)
	}
	if checkServiceHealth(testPort, "/") {
		t.Errorf("server did not stop on port %d", testPort)
	}
}

func TestLauncherCustomStopCommand(t *testing.T) {
	requireTool(t, "bash")
	if runtime.GOOS == "windows" {
		t.Skip("custom stop test uses the Unix touch command")
	}
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")
	reg, err := NewRegistry(configPath)
	if err != nil {
		t.Fatalf("failed to create registry: %v", err)
	}

	testPort := getFreeTestPort(t)
	ready := newReadyListener(t)
	markerFile := filepath.Join(tmpDir, "stopped.marker")

	err = reg.Upsert(RouteEntry{
		Name:       "custom-stop-app",
		Port:       testPort,
		HealthPath: "/",
		LaunchCmd:  testHTTPServerCommand(t, testPort, ready.Addr().(*net.TCPAddr).Port),
		StopCmd:    fmt.Sprintf("touch %s", shellQuote(markerFile)),
	})
	if err != nil {
		t.Fatalf("failed to upsert route: %v", err)
	}

	launcher := NewLauncher(reg)
	t.Cleanup(func() { _ = launcher.Stop("custom-stop-app") })
	if err := launcher.Launch("custom-stop-app"); err != nil {
		t.Fatalf("failed to launch: %v", err)
	}
	waitForHelperReady(t, ready)
	if !checkServiceHealth(testPort, "/") {
		t.Fatalf("server failed to become healthy on port %d", testPort)
	}

	if err := launcher.Stop("custom-stop-app"); err != nil {
		t.Fatalf("failed to stop: %v", err)
	}
	if !fileExists(markerFile) {
		t.Errorf("expected marker file %s to be created by StopCmd", markerFile)
	}
	if checkServiceHealth(testPort, "/") {
		t.Errorf("server still healthy after custom stop command")
	}
}

func TestLauncherDeterministicProcessGroupSurvival(t *testing.T) {
	requireTool(t, "bash")
	if runtime.GOOS == "windows" {
		t.Skip("process-group persistence is Unix-only")
	}
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")

	reg, err := NewRegistry(configPath)
	if err != nil {
		t.Fatalf("failed to create registry: %v", err)
	}

	testPort := getFreeTestPort(t)
	ready := newReadyListener(t)

	err = reg.Upsert(RouteEntry{
		Name:        "daemon-survivor",
		Port:        testPort,
		Description: "Mock daemon without custom stop command",
		HealthPath:  "/",
		LaunchCmd:   testHTTPServerCommand(t, testPort, ready.Addr().(*net.TCPAddr).Port),
	})
	if err != nil {
		t.Fatalf("failed to upsert route: %v", err)
	}

	launcher1 := NewLauncher(reg)
	if err := launcher1.Launch("daemon-survivor"); err != nil {
		t.Fatalf("failed to launch: %v", err)
	}
	waitForHelperReady(t, ready)
	if !checkServiceHealth(testPort, "/") {
		t.Fatalf("server failed to become healthy on port %d", testPort)
	}

	// Instantiate a FRESH launcher (simulating DevProxy daemon restart)
	launcher2 := NewLauncher(reg)
	t.Cleanup(func() { _ = launcher2.Stop("daemon-survivor") })

	if err := launcher2.Stop("daemon-survivor"); err != nil {
		t.Fatalf("failed to stop with fresh launcher: %v", err)
	}
	if checkServiceHealth(testPort, "/") {
		t.Errorf("server was not stopped deterministically across launcher instances on port %d", testPort)
	}
}

func fileExists(path string) bool {
	info, err := filepath.Glob(path)
	return err == nil && len(info) > 0
}
