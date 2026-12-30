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
	lastSeen  map[string]time.Time
	now       func() time.Time
	logDir    string
	pidsDir   string
}

func NewLauncher(reg *Registry) *Launcher {
	baseDir, err := configDir()
	if err != nil {
		baseDir = filepath.Join(".config", "devproxy")
	}
	logDir := filepath.Join(baseDir, "logs")
	_ = os.MkdirAll(logDir, 0750)

	pidsDir := filepath.Join(baseDir, "pids")
	_ = os.MkdirAll(pidsDir, 0750)

	return &Launcher{
		reg:       reg,
		processes: make(map[string]*exec.Cmd),
		lastSeen:  make(map[string]time.Time),
		now:       time.Now,
		logDir:    logDir,
		pidsDir:   pidsDir,
	}
}

func (l *Launcher) Touch(rawName string) {
	name := sanitizeName(rawName)
	l.mu.Lock()
	l.lastSeen[name] = l.now()
	l.mu.Unlock()
}

func (l *Launcher) ReapIdle(healthFn func(port int, path string) bool, stopFn func(name string) error) []string {
	entries := l.reg.List()
	now := l.now()
	var toStop []string

	l.mu.Lock()
	for _, entry := range entries {
		if entry.IdleTimeoutSec <= 0 || entry.StopCmd == "" {
			continue
		}
		last, seen := l.lastSeen[entry.Name]
		if !seen {
			if healthFn(entry.Port, entry.HealthPath) {
				l.lastSeen[entry.Name] = now
			}
			continue
		}
		if now.Sub(last) >= time.Duration(entry.IdleTimeoutSec)*time.Second {
			if healthFn(entry.Port, entry.HealthPath) {
				toStop = append(toStop, entry.Name)
			}
			delete(l.lastSeen, entry.Name)
		}
	}
	l.mu.Unlock()

	var reaped []string
	for _, name := range toStop {
		if err := stopFn(name); err == nil {
			reaped = append(reaped, name)
		}
	}
	return reaped
}

func (l *Launcher) StartIdleReaper(interval time.Duration, stopCh <-chan struct{}) {
	ticker := time.NewTicker(interval)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				l.ReapIdle(checkServiceHealth, l.Stop)
			case <-stopCh:
				return
			}
		}
	}()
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
		if err := signalProcess(cmd.Process.Pid, syscall.Signal(0)); err == nil {
			return nil
		}
	}

	logFile := filepath.Join(l.logDir, fmt.Sprintf("%s.log", name))
	lf, err := os.OpenFile(logFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("failed to open log file %s: %w", logFile, err)
	}

	cmd := exec.Command("bash", "-c", entry.LaunchCmd)
	if entry.LaunchDir != "" {
		cmd.Dir = entry.LaunchDir
	}
	configureProcessGroup(cmd)
	cmd.Stdout = lf
	cmd.Stderr = lf

	if err := cmd.Start(); err != nil {
		_ = lf.Close()
		return fmt.Errorf("failed to start %s: %w", name, err)
	}

	l.processes[name] = cmd
	l.lastSeen[name] = l.now()

	pgid, pgidErr := getProcessGroupID(cmd.Process.Pid)
	if pgidErr == nil {
		pidFile := filepath.Join(l.pidsDir, fmt.Sprintf("%s.pid", name))
		_ = os.WriteFile(pidFile, []byte(fmt.Sprintf("%d %d\n", cmd.Process.Pid, pgid)), 0600)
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
		pgid, err := getProcessGroupID(cmd.Process.Pid)
		if err == nil {
			_ = signalProcessGroup(pgid, syscall.SIGTERM)
		} else {
			_ = signalProcess(cmd.Process.Pid, syscall.SIGTERM)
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
				_ = signalProcessGroup(pgid, syscall.SIGKILL)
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
				_ = signalProcessGroup(pgid, syscall.SIGTERM)
				time.Sleep(100 * time.Millisecond)
				if err := signalProcessGroup(pgid, syscall.Signal(0)); err == nil {
					_ = signalProcessGroup(pgid, syscall.SIGKILL)
				}
			} else if pid > 0 {
				_ = signalProcess(pid, syscall.SIGTERM)
				time.Sleep(100 * time.Millisecond)
				if err := signalProcess(pid, syscall.Signal(0)); err == nil {
					_ = signalProcess(pid, syscall.SIGKILL)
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
