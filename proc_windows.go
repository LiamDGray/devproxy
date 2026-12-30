//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

var errProcessGroupsUnsupported = errors.New("process groups are not supported on Windows")

const (
	processQueryLimitedInformation = 0x1000
	stillActive                    = 259
)

func configureProcessGroup(cmd *exec.Cmd) {
}

func shellCommand(command string) *exec.Cmd {
	return exec.Command("cmd", "/C", command)
}

func getProcessGroupID(pid int) (int, error) {
	return 0, errProcessGroupsUnsupported
}

func signalProcessGroup(pgid int, sig syscall.Signal) error {
	return errProcessGroupsUnsupported
}

func processIdentity(pid int) (string, error) {
	return "", errors.New("process identity is not supported on Windows")
}

func signalProcess(pid int, sig syscall.Signal) error {
	if pid <= 0 {
		return syscall.EINVAL
	}
	if sig == 0 {
		handle, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
		if err != nil {
			return err
		}
		defer syscall.CloseHandle(handle)
		var exitCode uint32
		if err := syscall.GetExitCodeProcess(handle, &exitCode); err != nil {
			return err
		}
		if exitCode != stillActive {
			return errors.New("process has exited")
		}
		return nil
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	defer proc.Release()
	return proc.Kill()
}
