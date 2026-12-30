package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

func soakDuration(t *testing.T) time.Duration {
	t.Helper()
	if os.Getenv("DEVPROXY_SOAK") != "1" {
		t.Skip("set DEVPROXY_SOAK=1 to run soak tests")
	}
	raw := os.Getenv("DEVPROXY_SOAK_DURATION")
	if raw == "" {
		return 2 * time.Second
	}
	duration, err := time.ParseDuration(raw)
	if err != nil || duration <= 0 {
		t.Fatalf("invalid DEVPROXY_SOAK_DURATION: %q", raw)
	}
	return duration
}

func recordRuntime(t *testing.T, label string) (int, uint64) {
	t.Helper()
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	goroutines := runtime.NumGoroutine()
	t.Logf("%s: goroutines=%d heap_alloc=%d heap_objects=%d", label, goroutines, stats.HeapAlloc, stats.HeapObjects)
	return goroutines, stats.HeapAlloc
}

func TestSoakLaunchStopAndIdleReaper(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows launcher runtime is tracked in issue #13")
	}
	soakDuration(t) // require DEVPROXY_SOAK=1; duration comes from the registry soak loop
	requireTool(t, "bash")

	beforeGoroutines, _ := recordRuntime(t, "launch/stop start")
	reg := newTestRegistry(t)

	for cycle := 0; cycle < 2; cycle++ {
		port := getFreeTestPort(t)
		ready := newReadyListener(t)
		name := fmt.Sprintf("soak-launch-%d", cycle)
		if err := reg.Upsert(RouteEntry{
			Name:       name,
			Port:       port,
			HealthPath: "/",
			LaunchCmd:  testHTTPServerCommand(t, port, ready.Addr().(*net.TCPAddr).Port),
		}); err != nil {
			t.Fatal(err)
		}
		launcher := NewLauncher(reg)
		t.Cleanup(func() { _ = launcher.Stop(name) })

		if err := launcher.Launch(name); err != nil {
			t.Fatalf("cycle %d launch: %v", cycle, err)
		}
		waitForHelperReady(t, ready)
		if !checkServiceHealth(port, "/") {
			t.Fatalf("cycle %d service is not healthy after readiness", cycle)
		}
		if err := launcher.Stop(name); err != nil {
			t.Fatalf("cycle %d stop: %v", cycle, err)
		}
		if checkServiceHealth(port, "/") {
			t.Fatalf("cycle %d service remained healthy after stop", cycle)
		}
	}

	for cycle := 0; cycle < 2; cycle++ {
		port := getFreeTestPort(t)
		ready := newReadyListener(t)
		name := fmt.Sprintf("soak-reap-%d", cycle)
		if err := reg.Upsert(RouteEntry{
			Name:           name,
			Port:           port,
			HealthPath:     "/",
			LaunchCmd:      testHTTPServerCommand(t, port, ready.Addr().(*net.TCPAddr).Port),
			StopCmd:        "true",
			IdleTimeoutSec: 1,
		}); err != nil {
			t.Fatal(err)
		}
		launcher := NewLauncher(reg)
		t.Cleanup(func() { _ = launcher.Stop(name) })

		now := time.Now()
		launcher.now = func() time.Time { return now }
		if err := launcher.Launch(name); err != nil {
			t.Fatalf("reaper cycle %d launch: %v", cycle, err)
		}
		waitForHelperReady(t, ready)
		launcher.Touch(name)
		now = now.Add(2 * time.Second)

		reaped := launcher.ReapIdle(checkServiceHealth, launcher.Stop)
		if len(reaped) != 1 || reaped[0] != name {
			t.Fatalf("reaper cycle %d: expected %q to be reaped, got %v", cycle, name, reaped)
		}
		if checkServiceHealth(port, "/") {
			t.Fatalf("reaper cycle %d service remained healthy after reap", cycle)
		}
	}

	afterGoroutines, _ := recordRuntime(t, "launch/stop end")
	if afterGoroutines > beforeGoroutines+4 {
		t.Errorf("goroutine growth after launch/stop soak: before=%d after=%d", beforeGoroutines, afterGoroutines)
	}
}

func TestSoakRegistryContention(t *testing.T) {
	duration := soakDuration(t)
	path := filepath.Join(t.TempDir(), "routes.json")
	if _, err := NewRegistry(path); err != nil {
		t.Fatal(err)
	}

	beforeGoroutines, _ := recordRuntime(t, "registry start")
	const workers = 4
	errCh := make(chan error, workers)
	var wg sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			reg, err := NewRegistry(path)
			if err != nil {
				errCh <- err
				return
			}
			name := fmt.Sprintf("soak-registry-%d", worker)
			deadline := time.Now().Add(duration)
			for iteration := 0; time.Now().Before(deadline); iteration++ {
				if err := reg.Upsert(RouteEntry{Name: name, Port: 18000 + worker, HealthPath: "/"}); err != nil {
					errCh <- err
					return
				}
				if _, found := reg.Get(name); !found {
					errCh <- fmt.Errorf("worker %d lost route %s", worker, name)
					return
				}
				if iteration%5 == 0 {
					if err := reg.Remove(name); err != nil {
						errCh <- err
						return
					}
				}
			}
		}(worker)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Errorf("registry contention: %v", err)
	}

	afterGoroutines, _ := recordRuntime(t, "registry end")
	if afterGoroutines > beforeGoroutines+4 {
		t.Errorf("goroutine growth after registry soak: before=%d after=%d", beforeGoroutines, afterGoroutines)
	}
}
