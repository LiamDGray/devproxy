package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type managedProcess struct {
	cmd      *exec.Cmd
	done     chan struct{}
	pid      int
	pgid     int
	identity string
}

type pidRecord struct {
	pid      int
	pgid     int
	identity string
}

type Launcher struct {
	reg       *Registry
	mu        sync.Mutex
	processes map[string]*managedProcess
	lastSeen  map[string]time.Time
	activity  map[string]uint64
	stopping  map[string]uint64
	now       func() time.Time
	logDir    string
	pidsDir   string
	initErr   error
}

func NewLauncher(reg *Registry) *Launcher {
	l := &Launcher{
		reg:       reg,
		processes: make(map[string]*managedProcess),
		lastSeen:  make(map[string]time.Time),
		activity:  make(map[string]uint64),
		stopping:  make(map[string]uint64),
		now:       time.Now,
	}
	baseDir, err := configDir()
	if err != nil {
		l.initErr = fmt.Errorf("determine config directory: %w", err)
		return l
	}
	l.logDir = filepath.Join(baseDir, "logs")
	l.pidsDir = filepath.Join(baseDir, "pids")
	if err := os.MkdirAll(l.logDir, 0750); err != nil {
		l.initErr = fmt.Errorf("create log directory: %w", err)
		return l
	}
	if err := os.MkdirAll(l.pidsDir, 0750); err != nil {
		l.initErr = fmt.Errorf("create pid directory: %w", err)
		return l
	}
	return l
}

func (l *Launcher) pidPath(name string) string {
	return filepath.Join(l.pidsDir, name+".pid")
}

func (l *Launcher) Touch(rawName string) {
	name := sanitizeName(rawName)
	l.mu.Lock()
	l.lastSeen[name] = l.now()
	l.activity[name]++
	delete(l.stopping, name)
	l.mu.Unlock()
}

type reapCandidate struct {
	entry  RouteEntry
	seen   bool
	last   time.Time
	active uint64
}

func (l *Launcher) ReapIdle(healthFn func(port int, path string) bool, stopFn func(name string) error) []string {
	entries := l.reg.List()
	now := l.now()

	var candidates []reapCandidate
	l.mu.Lock()
	for _, entry := range entries {
		if entry.IdleTimeoutSec <= 0 || entry.StopCmd == "" {
			continue
		}
		last, seen := l.lastSeen[entry.Name]
		active := l.activity[entry.Name]
		if !seen || now.Sub(last) >= time.Duration(entry.IdleTimeoutSec)*time.Second {
			candidates = append(candidates, reapCandidate{entry: entry, seen: seen, last: last, active: active})
		}
	}
	l.mu.Unlock()

	var toSeed []string
	var toStop []reapCandidate
	for _, candidate := range candidates {
		if !healthFn(candidate.entry.Port, candidate.entry.HealthPath) {
			continue
		}
		if candidate.seen {
			toStop = append(toStop, candidate)
		} else {
			toSeed = append(toSeed, candidate.entry.Name)
		}
	}

	if len(toSeed) > 0 {
		l.mu.Lock()
		for _, name := range toSeed {
			if _, seen := l.lastSeen[name]; !seen {
				l.lastSeen[name] = now
			}
		}
		l.mu.Unlock()
	}

	var reaped []string
	for _, candidate := range toStop {
		name := candidate.entry.Name
		l.mu.Lock()
		last, seen := l.lastSeen[name]
		if !seen || l.activity[name] != candidate.active || !last.Equal(candidate.last) {
			l.mu.Unlock()
			continue
		}
		delete(l.lastSeen, name)
		l.stopping[name] = candidate.active
		l.mu.Unlock()

		// Revalidate immediately before invoking stopFn so a Touch arriving
		// during an earlier stop (or during health checks) cancels this stop.
		l.mu.Lock()
		stoppingGen, stopping := l.stopping[name]
		if !stopping || stoppingGen != candidate.active || l.activity[name] != candidate.active {
			l.mu.Unlock()
			continue
		}
		l.mu.Unlock()

		if err := stopFn(name); err == nil {
			reaped = append(reaped, name)
		}
		l.mu.Lock()
		if l.stopping[name] == candidate.active {
			delete(l.stopping, name)
		}
		l.mu.Unlock()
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
	if l.initErr != nil {
		return l.initErr
	}
	name := sanitizeName(rawName)
	entry, found := l.reg.Get(name)
	if !found {
		return fmt.Errorf("service %s not found in registry", name)
	}
	if entry.LaunchCmd == "" {
		return fmt.Errorf("no launch_cmd configured for service %s", name)
	}
	if checkServiceHealth(entry.Port, entry.HealthPath) {
		return nil
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if proc, exists := l.processes[name]; exists {
		select {
		case <-proc.done:
			delete(l.processes, name)
		default:
			return nil
		}
	}

	logFile := filepath.Join(l.logDir, fmt.Sprintf("%s.log", name))
	lf, err := os.OpenFile(logFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600) // #nosec G304 -- path is under the configured log directory
	if err != nil {
		return fmt.Errorf("failed to open log file %s: %w", logFile, err)
	}

	cmd := shellCommand(entry.LaunchCmd)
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

	proc := &managedProcess{
		cmd:  cmd,
		done: make(chan struct{}),
		pid:  cmd.Process.Pid,
	}
	if pgid, err := getProcessGroupID(cmd.Process.Pid); err == nil {
		proc.pgid = pgid
	}
	if identity, err := processIdentity(cmd.Process.Pid); err == nil {
		proc.identity = identity
	}
	l.processes[name] = proc
	l.lastSeen[name] = l.now()
	l.activity[name]++
	if proc.identity != "" {
		_ = writePIDFile(l.pidPath(name), pidRecord{pid: proc.pid, pgid: proc.pgid, identity: proc.identity})
	}
	go l.monitorProcess(name, proc, lf)
	return nil
}

func (l *Launcher) monitorProcess(name string, proc *managedProcess, logHandle *os.File) {
	_ = proc.cmd.Wait()
	_ = logHandle.Close()

	l.mu.Lock()
	current, stillCurrent := l.processes[name]
	if stillCurrent && current == proc {
		delete(l.processes, name)
	}
	l.mu.Unlock()
	if stillCurrent && current == proc {
		_ = os.Remove(l.pidPath(name))
	}
	close(proc.done)
}

func (l *Launcher) Stop(rawName string) error {
	if l.initErr != nil {
		return l.initErr
	}
	name := sanitizeName(rawName)
	entry, found := l.reg.Get(name)
	if !found {
		return fmt.Errorf("service %s not found in registry", name)
	}

	var errs []error
	if entry.StopCmd != "" {
		cmd := shellCommand(entry.StopCmd)
		if entry.LaunchDir != "" {
			cmd.Dir = entry.LaunchDir
		}
		if err := cmd.Run(); err != nil {
			errs = append(errs, fmt.Errorf("stop command failed: %w", err))
		}
	}

	l.mu.Lock()
	proc := l.processes[name]
	l.mu.Unlock()
	if proc != nil {
		if err := l.terminateManaged(proc); err != nil {
			errs = append(errs, err)
		}
	} else if err := l.stopFromPIDFile(name); err != nil {
		errs = append(errs, err)
	}

	if checkServiceHealth(entry.Port, entry.HealthPath) && !waitForUnhealthy(entry.Port, entry.HealthPath, time.Second) {
		errs = append(errs, fmt.Errorf("service %s is still healthy on port %d", name, entry.Port))
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return nil
}

func (l *Launcher) terminateManaged(proc *managedProcess) error {
	select {
	case <-proc.done:
		return nil
	default:
	}
	signalAndWait := func(sig syscall.Signal, timeout time.Duration) bool {
		if proc.pgid > 0 {
			_ = signalProcessGroup(proc.pgid, sig)
		} else {
			_ = signalProcess(proc.pid, sig)
		}
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		select {
		case <-proc.done:
			return true
		case <-timer.C:
			return false
		}
	}
	if !signalAndWait(syscall.SIGTERM, time.Second) {
		if !signalAndWait(syscall.SIGKILL, time.Second) {
			return fmt.Errorf("managed process %d did not exit", proc.pid)
		}
	}
	if proc.pgid > 0 {
		_ = signalProcessGroup(proc.pgid, syscall.SIGKILL)
	}
	return nil
}

func (l *Launcher) stopFromPIDFile(name string) error {
	path := l.pidPath(name)
	record, err := readPIDFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		_ = os.Remove(path)
		return fmt.Errorf("invalid pidfile %s: %w", path, err)
	}
	if record.identity == "" {
		_ = os.Remove(path)
		return fmt.Errorf("refusing to signal %s without a process identity", path)
	}
	current, err := processIdentity(record.pid)
	if err != nil {
		_ = os.Remove(path)
		return nil
	}
	if current != record.identity {
		_ = os.Remove(path)
		return fmt.Errorf("stale pidfile %s: process identity changed", path)
	}

	send := func(sig syscall.Signal) {
		if record.pgid > 0 {
			_ = signalProcessGroup(record.pgid, sig)
		} else {
			_ = signalProcess(record.pid, sig)
		}
	}
	send(syscall.SIGTERM)
	if !waitForPIDExit(record, time.Second) {
		send(syscall.SIGKILL)
		if !waitForPIDExit(record, time.Second) {
			return fmt.Errorf("process %d from %s did not exit", record.pid, path)
		}
	}
	_ = os.Remove(path)
	return nil
}

func waitForPIDExit(record pidRecord, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if record.pgid > 0 {
			if err := signalProcessGroup(record.pgid, 0); err != nil {
				return true
			}
		} else {
			current, err := processIdentity(record.pid)
			if err != nil || current != record.identity {
				return true
			}
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func waitForUnhealthy(port int, path string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if !checkServiceHealth(port, path) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func writePIDFile(path string, record pidRecord) error {
	data := fmt.Sprintf("%d %d %s\n", record.pid, record.pgid, base64.StdEncoding.EncodeToString([]byte(record.identity)))
	return os.WriteFile(path, []byte(data), 0600)
}

func readPIDFile(path string) (pidRecord, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- path is the configured pid file
	if err != nil {
		return pidRecord{}, err
	}
	fields := strings.Fields(string(data))
	if len(fields) < 2 {
		return pidRecord{}, fmt.Errorf("expected pid and pgid")
	}
	pid, err := strconv.Atoi(fields[0])
	if err != nil {
		return pidRecord{}, fmt.Errorf("invalid pid %q", fields[0])
	}
	pgid, err := strconv.Atoi(fields[1])
	if err != nil {
		return pidRecord{}, fmt.Errorf("invalid pgid %q", fields[1])
	}
	record := pidRecord{pid: pid, pgid: pgid}
	if len(fields) >= 3 {
		identity, err := base64.StdEncoding.DecodeString(fields[2])
		if err != nil {
			return pidRecord{}, fmt.Errorf("invalid process identity: %w", err)
		}
		record.identity = string(identity)
	}
	return record, nil
}
