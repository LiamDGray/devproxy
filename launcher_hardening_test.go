package main

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

func TestStopReturnsErrorWhenUnmanagedServiceStillHealthy(t *testing.T) {
	port := getFreeTestPort(t)
	child := startHelperServerProcess(t, port)
	if !checkServiceHealth(port, "/") {
		t.Fatal("helper server is not healthy before Stop")
	}

	reg := newTestRegistry(t)
	if err := reg.Upsert(RouteEntry{Name: "unmanaged", Port: port, HealthPath: "/"}); err != nil {
		t.Fatal(err)
	}
	launcher := NewLauncher(reg)

	if err := launcher.Stop("unmanaged"); err == nil {
		t.Fatal("expected Stop to return an error for a service that remains healthy")
	}
	if err := signalProcess(child.Process.Pid, 0); err != nil {
		t.Fatalf("Stop killed or signal-checked an unrelated listener process: %v", err)
	}
	if !checkServiceHealth(port, "/") {
		t.Fatal("unmanaged listener is no longer healthy after Stop")
	}
}

func TestStopRefusesStalePidfile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("pidfile identity is not supported on Windows")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.Command(exe)
	child.Env = append(os.Environ(), "DEVPROXY_TEST_HELPER_SLEEP=1")
	if err := child.Start(); err != nil {
		t.Fatalf("start unrelated sleeper: %v", err)
	}
	t.Cleanup(func() {
		_ = child.Process.Kill()
		_, _ = child.Process.Wait()
	})

	reg := newTestRegistry(t)
	if err := reg.Upsert(RouteEntry{Name: "stale", Port: getFreeTestPort(t), HealthPath: "/"}); err != nil {
		t.Fatal(err)
	}
	launcher := NewLauncher(reg)
	pidFile := filepath.Join(launcher.pidsDir, "stale.pid")
	identity := base64.StdEncoding.EncodeToString([]byte("definitely-not-the-child-identity"))
	if err := os.WriteFile(pidFile, []byte(fmt.Sprintf("%d 0 %s\n", child.Process.Pid, identity)), 0600); err != nil {
		t.Fatal(err)
	}

	if err := launcher.Stop("stale"); err == nil {
		t.Fatal("expected Stop to refuse a stale pidfile identity")
	}
	if err := signalProcess(child.Process.Pid, 0); err != nil {
		t.Fatalf("stale pidfile caused Stop to signal an unrelated process: %v", err)
	}
}

func TestReapIdleDoesNotBlockTouchDuringHealthCheck(t *testing.T) {
	reg := newTestRegistry(t)
	if err := reg.Upsert(RouteEntry{
		Name:           "busy-svc",
		Port:           18991,
		HealthPath:     "/",
		StopCmd:        "true",
		IdleTimeoutSec: 60,
	}); err != nil {
		t.Fatal(err)
	}
	launcher := NewLauncher(reg)

	healthStarted := make(chan struct{})
	releaseHealth := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseHealth) }) }
	defer release()

	reapDone := make(chan []string, 1)
	go func() {
		reapDone <- launcher.ReapIdle(func(port int, path string) bool {
			close(healthStarted)
			<-releaseHealth
			return false
		}, func(name string) error { return nil })
	}()

	select {
	case <-healthStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("ReapIdle never started its health check")
	}

	touchDone := make(chan struct{})
	go func() {
		launcher.Touch("busy-svc")
		close(touchDone)
	}()
	select {
	case <-touchDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Touch blocked behind ReapIdle's health-check I/O")
	}

	release()
	select {
	case <-reapDone:
	case <-time.After(5 * time.Second):
		t.Fatal("ReapIdle did not finish")
	}
}

func TestReapIdleTouchDuringHealthCheckPreventsStop(t *testing.T) {
	reg := newTestRegistry(t)
	if err := reg.Upsert(RouteEntry{
		Name:           "race-svc",
		Port:           18992,
		HealthPath:     "/",
		StopCmd:        "true",
		IdleTimeoutSec: 60,
	}); err != nil {
		t.Fatal(err)
	}
	launcher := NewLauncher(reg)
	base := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	now := base
	launcher.now = func() time.Time { return now }
	launcher.Touch("race-svc")
	now = base.Add(61 * time.Second)

	healthStarted := make(chan struct{})
	releaseHealth := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseHealth) }) }
	defer release()

	var stopped []string
	reapDone := make(chan []string, 1)
	go func() {
		reapDone <- launcher.ReapIdle(func(port int, path string) bool {
			close(healthStarted)
			<-releaseHealth
			return true
		}, func(name string) error {
			stopped = append(stopped, name)
			return nil
		})
	}()

	select {
	case <-healthStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("ReapIdle never started its health check")
	}

	touchDone := make(chan struct{})
	go func() {
		launcher.Touch("race-svc")
		close(touchDone)
	}()
	select {
	case <-touchDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Touch blocked behind ReapIdle's health-check I/O")
	}
	release()

	reaped := <-reapDone
	if len(reaped) != 0 || len(stopped) != 0 {
		t.Fatalf("service was stopped despite a concurrent Touch: reaped=%v stopped=%v", reaped, stopped)
	}
}
