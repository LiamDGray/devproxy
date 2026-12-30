package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	DefaultPortMin = 18000
	DefaultPortMax = 18999
)

type RouteEntry struct {
	Name           string    `json:"name"`
	Port           int       `json:"port"`
	Description    string    `json:"description,omitempty"`
	HealthPath     string    `json:"health_path,omitempty"`
	LaunchCmd      string    `json:"launch_cmd,omitempty"`
	LaunchDir      string    `json:"launch_dir,omitempty"`
	StopCmd        string    `json:"stop_cmd,omitempty"`
	IdleTimeoutSec int       `json:"idle_timeout_sec,omitempty"`
	NoFrontend     bool      `json:"no_frontend,omitempty"`
	ForwardAuth    string    `json:"forward_auth,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type Registry struct {
	mu          sync.RWMutex
	filePath    string
	routes      map[string]RouteEntry
	portMin     int
	portMax     int
	lastModTime time.Time
	reloadErr   error
}

func sanitizeName(name string) string {
	name = strings.TrimSpace(strings.ToLower(name))
	var out []rune
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			out = append(out, r)
		} else if r == '_' || r == ' ' || r == '.' {
			out = append(out, '-')
		}
	}
	return strings.Trim(string(out), "-")
}

func NewRegistry(filePath string) (*Registry, error) {
	if filePath == "" {
		dir, err := configDir()
		if err != nil {
			return nil, fmt.Errorf("failed to determine config directory: %w", err)
		}
		filePath = filepath.Join(dir, "routes.json")
	}

	reg := &Registry{
		filePath: filePath,
		routes:   make(map[string]RouteEntry),
		portMin:  DefaultPortMin,
		portMax:  DefaultPortMax,
	}

	if err := reg.load(); err != nil {
		return nil, err
	}
	return reg, nil
}

func (r *Registry) loadLocked() error {
	data, err := os.ReadFile(r.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			r.routes = make(map[string]RouteEntry)
			r.lastModTime = time.Time{}
			return nil
		}
		return fmt.Errorf("failed to read registry file %s: %w", r.filePath, err)
	}

	info, err := os.Stat(r.filePath)
	if err == nil {
		r.lastModTime = info.ModTime()
	}

	routes, err := decodeRouteList(data)
	if err != nil {
		return fmt.Errorf("failed to parse registry json %s: %w", r.filePath, err)
	}
	r.routes = routes
	return nil
}

func decodeRouteList(data []byte) (map[string]RouteEntry, error) {
	var list []RouteEntry
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	routes := make(map[string]RouteEntry, len(list))
	for _, entry := range list {
		if entry.Name != "" && entry.Port > 0 {
			routes[entry.Name] = entry
		}
	}
	return routes, nil
}

func (r *Registry) checkReloadLocked() {
	info, err := os.Stat(r.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			if loadErr := r.loadLocked(); loadErr != nil {
				r.setReloadErrorLocked(loadErr)
			} else {
				r.reloadErr = nil
			}
			return
		}
		r.setReloadErrorLocked(fmt.Errorf("stat registry file: %w", err))
		return
	}
	if info.ModTime().Equal(r.lastModTime) {
		return
	}
	if err := r.loadLocked(); err != nil {
		r.setReloadErrorLocked(err)
		return
	}
	r.reloadErr = nil
}

func (r *Registry) setReloadErrorLocked(err error) {
	if r.reloadErr == nil || r.reloadErr.Error() != err.Error() {
		log.Printf("devproxy: registry reload failed for %s: %v", r.filePath, err)
	}
	r.reloadErr = err
}

func (r *Registry) ReloadError() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reloadErr
}

func (r *Registry) load() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.loadLocked()
}

func (r *Registry) saveLocked() error {
	dir := filepath.Dir(r.filePath)
	if err := os.MkdirAll(dir, 0750); err != nil {
		return fmt.Errorf("failed to create directory %s: %w", dir, err)
	}

	list := make([]RouteEntry, 0, len(r.routes))
	for _, entry := range r.routes {
		list = append(list, entry)
	}

	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal registry json: %w", err)
	}

	tmpFile := fmt.Sprintf("%s.tmp.%d", r.filePath, time.Now().UnixNano())
	if err := os.WriteFile(tmpFile, data, 0600); err != nil {
		return fmt.Errorf("failed to write tmp registry file: %w", err)
	}

	if err := os.Rename(tmpFile, r.filePath); err != nil {
		_ = os.Remove(tmpFile)
		return fmt.Errorf("failed to replace registry file: %w", err)
	}

	if info, err := os.Stat(r.filePath); err == nil {
		r.lastModTime = info.ModTime()
	}
	return nil
}

func isPortInUse(port int) bool {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return true
	}
	_ = ln.Close()
	return false
}

func (r *Registry) Allocate(rawName, description, healthPath string) (RouteEntry, error) {
	name := sanitizeName(rawName)
	if name == "" {
		return RouteEntry{}, fmt.Errorf("invalid route name: must contain alphanumeric characters")
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	var result RouteEntry
	err := withFileLock(r.filePath, func() error {
		if err := r.loadLocked(); err != nil {
			return err
		}
		now := time.Now()
		if existing, found := r.routes[name]; found {
			original := existing
			if description != "" {
				existing.Description = description
			}
			if healthPath != "" {
				existing.HealthPath = healthPath
			}
			existing.UpdatedAt = now
			r.routes[name] = existing
			if err := r.saveLocked(); err != nil {
				r.routes[name] = original
				return err
			}
			result = existing
			return nil
		}

		allocatedPort := 0
		usedPorts := make(map[int]bool, len(r.routes))
		for _, entry := range r.routes {
			usedPorts[entry.Port] = true
		}
		for p := r.portMin; p <= r.portMax; p++ {
			if !usedPorts[p] && !isPortInUse(p) {
				allocatedPort = p
				break
			}
		}
		if allocatedPort == 0 {
			return fmt.Errorf("no available ports in range [%d, %d]", r.portMin, r.portMax)
		}
		if healthPath == "" {
			healthPath = "/health"
		}
		entry := RouteEntry{
			Name:        name,
			Port:        allocatedPort,
			Description: description,
			HealthPath:  healthPath,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		r.routes[name] = entry
		if err := r.saveLocked(); err != nil {
			delete(r.routes, name)
			return err
		}
		result = entry
		return nil
	})
	if err != nil {
		return RouteEntry{}, err
	}
	return result, nil
}

func (r *Registry) Upsert(entry RouteEntry) error {
	name := sanitizeName(entry.Name)
	if name == "" {
		return fmt.Errorf("invalid route name")
	}
	if entry.Port <= 0 || entry.Port > 65535 {
		return fmt.Errorf("invalid port %d", entry.Port)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	return withFileLock(r.filePath, func() error {
		if err := r.loadLocked(); err != nil {
			return err
		}
		now := time.Now()
		existing, found := r.routes[name]
		original := existing
		if !found {
			existing = RouteEntry{
				Name:      name,
				CreatedAt: now,
			}
		}
		existing.Port = entry.Port
		if entry.Description != "" {
			existing.Description = entry.Description
		}
		if entry.HealthPath != "" {
			existing.HealthPath = entry.HealthPath
		}
		if entry.LaunchCmd != "" {
			existing.LaunchCmd = entry.LaunchCmd
		}
		if entry.LaunchDir != "" {
			existing.LaunchDir = entry.LaunchDir
		}
		if entry.StopCmd != "" {
			existing.StopCmd = entry.StopCmd
		}
		if entry.IdleTimeoutSec > 0 {
			existing.IdleTimeoutSec = entry.IdleTimeoutSec
		}
		if entry.ForwardAuth != "" {
			existing.ForwardAuth = entry.ForwardAuth
		}
		existing.NoFrontend = entry.NoFrontend
		existing.UpdatedAt = now

		r.routes[name] = existing
		if err := r.saveLocked(); err != nil {
			if found {
				r.routes[name] = original
			} else {
				delete(r.routes, name)
			}
			return err
		}
		return nil
	})
}

func (r *Registry) Register(rawName string, port int, description, healthPath string) error {
	return r.Upsert(RouteEntry{
		Name:        rawName,
		Port:        port,
		Description: description,
		HealthPath:  healthPath,
	})
}

func (r *Registry) Remove(rawName string) error {
	name := sanitizeName(rawName)
	r.mu.Lock()
	defer r.mu.Unlock()

	return withFileLock(r.filePath, func() error {
		if err := r.loadLocked(); err != nil {
			return err
		}
		original, found := r.routes[name]
		delete(r.routes, name)
		if err := r.saveLocked(); err != nil {
			if found {
				r.routes[name] = original
			}
			return err
		}
		return nil
	})
}

func (r *Registry) Get(rawName string) (RouteEntry, bool) {
	name := sanitizeName(rawName)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.checkReloadLocked()

	entry, found := r.routes[name]
	return entry, found
}

func (r *Registry) List() []RouteEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.checkReloadLocked()

	list := make([]RouteEntry, 0, len(r.routes))
	for _, entry := range r.routes {
		list = append(list, entry)
	}
	return list
}
