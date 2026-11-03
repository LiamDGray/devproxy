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
	pidsDir   string
}

func NewLauncher(reg *Registry) *Launcher {
	home, _ := os.UserHomeDir()
	logDir := filepath.Join(home, ".config", "devproxy", "logs")
	_ = os.MkdirAll(logDir, 0755)

	pidsDir := filepath.Join(home, ".config", "devproxy", "pids")
	_ = os.MkdirAll(pidsDir, 0755)

	return &Launcher{
		reg:       reg,
		processes: make(map[string]*exec.Cmd),
		logDir:    logDir,
		pidsDir:   pidsDir,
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

	pgid, pgidErr := syscall.Getpgid(cmd.Process.Pid)
	if pgidErr == nil {
		pidFile := filepath.Join(l.pidsDir, fmt.Sprintf("%s.pid", name))
		_ = os.WriteFile(pidFile, []byte(fmt.Sprintf("%d %d\n", cmd.Process.Pid, pgid)), 0644)
	}

	// Asynchronously monitor process termination
	go func(serviceName string, runningCmd *exec.Cmd, logHandle *os.File) {
		_ = runningCmd.Wait()
		_ = logHandle.Close()

		pidFile := filepath.Join(l.pidsDir, fmt.Sprintf("%s.pid", serviceName))
		_ = os.Remove(pidFile)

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

	// 3. Deterministic persistent pidfile cleanup across restarts
	pidFile := filepath.Join(l.pidsDir, fmt.Sprintf("%s.pid", name))
	if pidData, err := os.ReadFile(pidFile); err == nil {
		var pid, pgid int
		if _, err := fmt.Sscanf(string(pidData), "%d %d", &pid, &pgid); err == nil {
			if pgid > 0 {
				_ = syscall.Kill(-pgid, syscall.SIGTERM)
				time.Sleep(100 * time.Millisecond)
				if err := syscall.Kill(-pgid, syscall.Signal(0)); err == nil {
					_ = syscall.Kill(-pgid, syscall.SIGKILL)
				}
			} else if pid > 0 {
				_ = syscall.Kill(pid, syscall.SIGTERM)
				time.Sleep(100 * time.Millisecond)
				if err := syscall.Kill(pid, syscall.Signal(0)); err == nil {
					_ = syscall.Kill(pid, syscall.SIGKILL)
				}
			}
		}
		_ = os.Remove(pidFile)
	}

	// 4. Deterministic socket reclaim failsafe if still listening
	if checkServiceHealth(entry.Port, entry.HealthPath) {
		cmd := exec.Command("fuser", "-k", "-n", "tcp", fmt.Sprintf("%d", entry.Port))
		_ = cmd.Run()
	}

	return nil
}
