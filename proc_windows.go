//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

var errProcessGroupsUnsupported = errors.New("process groups are not supported on Windows")

func configureProcessGroup(cmd *exec.Cmd) {
}

func getProcessGroupID(pid int) (int, error) {
	return 0, errProcessGroupsUnsupported
}

func signalProcessGroup(pgid int, sig syscall.Signal) error {
	return errProcessGroupsUnsupported
}

func signalProcess(pid int, sig syscall.Signal) error {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	if sig == 0 {
		return nil
	}
	return proc.Kill()
}
