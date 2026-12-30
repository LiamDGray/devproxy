//go:build windows

package main

import (
	"os"
	"os/exec"
	"testing"
)

func TestWindowsProcessHelpers(t *testing.T) {
	if err := signalProcess(os.Getpid(), 0); err != nil {
		t.Fatalf("current process should be alive: %v", err)
	}
	if err := signalProcess(0, 0); err == nil {
		t.Fatal("expected invalid PID to fail")
	}
	if _, err := getProcessGroupID(os.Getpid()); err == nil {
		t.Fatal("expected process groups to be unsupported on Windows")
	}
	if err := signalProcessGroup(1, 1); err == nil {
		t.Fatal("expected process group signaling to be unsupported on Windows")
	}
	if _, err := processIdentity(os.Getpid()); err == nil {
		t.Fatal("expected process identity to be unsupported on Windows")
	}
	cmd := exec.Command("cmd")
	configureProcessGroup(cmd)
	if cmd.SysProcAttr != nil {
		t.Fatal("Windows configureProcessGroup should be a no-op")
	}
}
