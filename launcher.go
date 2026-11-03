package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

type Launcher struct {
	reg       *Registry
	mu        sync.Mutex
	processes map[string]*exec.Cmd
	logDir    string
}

func NewLauncher(reg *Registry) *Launcher {
	home, _ := os.UserHomeDir()
	logDir := filepath.Join(home, ".config", "devproxy", "logs")
	_ = os.MkdirAll(logDir, 0755)

	return &Launcher{
		reg:       reg,
		processes: make(map[string]*exec.Cmd),
		logDir:    logDir,
	}
}

func (l *Launcher) Launch(rawName string) error {
	name := sanitizeName(rawName)
	entry, found := l.reg.Get(name)
	if !found {
		return fmt.Errorf("service %s not found in registry", name)
	}
	if entry.LaunchCmd == "" {
		return fmt.Errorf("no launch_cmd configured for service %s", name)
	}

	// If already healthy, nothing to do
	if checkServiceHealth(entry.Port, entry.HealthPath) {
		return nil
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	// Check if already spawned
	if cmd, exists := l.processes[name]; exists && cmd.Process != nil {
		// Check if process is still alive
		if err := cmd.Process.Signal(syscall.Signal(0)); err == nil {
			return nil
		}
	}

	logFile := filepath.Join(l.logDir, fmt.Sprintf("%s.log", name))
	lf, err := os.OpenFile(logFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("failed to open log file %s: %w", logFile, err)
	}

	cmd := exec.Command("bash", "-c", entry.LaunchCmd)
	if entry.LaunchDir != "" {
		cmd.Dir = entry.LaunchDir
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdout = lf
	cmd.Stderr = lf

	if err := cmd.Start(); err != nil {
		_ = lf.Close()
		return fmt.Errorf("failed to start %s: %w", name, err)
	}

	l.processes[name] = cmd

	// Asynchronously monitor process termination
	go func(serviceName string, runningCmd *exec.Cmd, logHandle *os.File) {
		_ = runningCmd.Wait()
		_ = logHandle.Close()

		l.mu.Lock()
		if current, exists := l.processes[serviceName]; exists && current == runningCmd {
			delete(l.processes, serviceName)
		}
		l.mu.Unlock()
	}(name, cmd, lf)

	return nil
}

func (l *Launcher) Stop(rawName string) error {
	name := sanitizeName(rawName)
	entry, found := l.reg.Get(name)
	if !found {
		return fmt.Errorf("service %s not found in registry", name)
	}

	// 1. If custom StopCmd defined, execute it first
	if entry.StopCmd != "" {
		cmd := exec.Command("bash", "-c", entry.StopCmd)
		if entry.LaunchDir != "" {
			cmd.Dir = entry.LaunchDir
		}
		_ = cmd.Run()
	}

	// 2. Terminate any managed background process group
	l.mu.Lock()
	cmd, hasProcess := l.processes[name]
	if hasProcess && cmd.Process != nil {
		delete(l.processes, name)
	}
	l.mu.Unlock()

	if hasProcess && cmd.Process != nil {
		pgid, err := syscall.Getpgid(cmd.Process.Pid)
		if err == nil {
			_ = syscall.Kill(-pgid, syscall.SIGTERM)
		} else {
			_ = cmd.Process.Signal(syscall.SIGTERM)
		}

		// Wait briefly then SIGKILL if needed
		done := make(chan error, 1)
		go func() {
			_, err := cmd.Process.Wait()
			done <- err
		}()

		select {
		case <-done:
		case <-time.After(1 * time.Second):
			if pgid > 0 {
				_ = syscall.Kill(-pgid, syscall.SIGKILL)
			} else {
				_ = cmd.Process.Kill()
			}
		}
	}

	return nil
}
