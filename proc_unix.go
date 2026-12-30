//go:build unix

package main

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func shellCommand(command string) *exec.Cmd {
	return exec.Command("bash", "-c", command) // #nosec G204 -- commands come from trusted routes.json or CLI input, never HTTP requests
}

func getProcessGroupID(pid int) (int, error) {
	return syscall.Getpgid(pid)
}

func signalProcessGroup(pgid int, sig syscall.Signal) error {
	return syscall.Kill(-pgid, sig)
}

func signalProcess(pid int, sig syscall.Signal) error {
	return syscall.Kill(pid, sig)
}

// processIdentity returns a token that changes when a PID is reused. Linux
// uses the process start time from /proc; other Unix systems fall back to ps.
func processIdentity(pid int) (string, error) {
	if pid <= 0 {
		return "", fmt.Errorf("invalid pid %d", pid)
	}
	if data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); err == nil {
		s := string(data)
		if end := strings.LastIndex(s, ")"); end >= 0 && end+2 <= len(s) {
			fields := strings.Fields(s[end+2:])
			if len(fields) > 19 {
				return "proc:" + fields[19], nil
			}
		}
	}
	out, err := exec.Command("ps", "-o", "lstart=", "-p", strconv.Itoa(pid)).Output() // #nosec G204 -- fixed ps arguments; pid is an integer
	if err != nil {
		return "", err
	}
	start := strings.TrimSpace(string(out))
	if start == "" {
		return "", fmt.Errorf("process %d not found", pid)
	}
	return "ps:" + start, nil
}
