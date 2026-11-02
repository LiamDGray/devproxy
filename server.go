package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

type ProxyHandler struct {
	reg        *Registry
	listenPort int
	proxies    map[int]*httputil.ReverseProxy
	proxiesMu  sync.RWMutex
}

func NewProxyHandler(reg *Registry, listenPort int) *ProxyHandler {
	return &ProxyHandler{
		reg:        reg,
		listenPort: listenPort,
		proxies:    make(map[int]*httputil.ReverseProxy),
	}
}

func (h *ProxyHandler) getReverseProxy(targetPort int) *httputil.ReverseProxy {
	h.proxiesMu.RLock()
	p, found := h.proxies[targetPort]
	h.proxiesMu.RUnlock()
	if found {
		return p
	}

	h.proxiesMu.Lock()
	defer h.proxiesMu.Unlock()
	if p, found := h.proxies[targetPort]; found {
		return p
	}

	targetURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", targetPort))
	p = httputil.NewSingleHostReverseProxy(targetURL)
	
	// Custom director to preserve host headers and websocket connections
	origDirector := p.Director
	p.Director = func(req *http.Request) {
		origDirector(req)
		req.Header.Set("X-Forwarded-Host", req.Host)
		req.Header.Set("X-Forwarded-Proto", "http")
	}

	// Custom error handler for friendly unreachable messages
	p.ErrorHandler = func(w http.ResponseWriter, req *http.Request, err error) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusBadGateway)
		fmt.Fprintf(w, `<!DOCTYPE html><html><body style="font-family:sans-serif;background:#0b0f19;color:#f1f5f9;padding:2rem;">
<h2>502 Bad Gateway</h2>
<p>Unable to connect to upstream service on port <strong>%d</strong>: %v</p>
<p>Ensure the service is running and listening on <code>127.0.0.1:%d</code>.</p>
<p><a href="http://localhost:%d/" style="color:#818cf8;">← Back to DevProxy Directory</a></p>
</body></html>`, targetPort, err, targetPort, h.listenPort)
	}

	h.proxies[targetPort] = p
	return p
}

func (h *ProxyHandler) extractSubdomain(hostHeader string) string {
	host, _, err := net.SplitHostPort(hostHeader)
	if err != nil {
		host = hostHeader
	}
	host = strings.ToLower(strings.TrimSpace(host))

	// Central dashboard triggers: "localhost", "127.0.0.1", "dev.localhost"
	if host == "localhost" || host == "127.0.0.1" || host == "dev.localhost" {
		return ""
	}

	if strings.HasSuffix(host, ".localhost") {
		sub := strings.TrimSuffix(host, ".localhost")
		// Could have multi-level subdomains: take the outermost
		parts := strings.Split(sub, ".")
		return parts[len(parts)-1]
	}

	return ""
}

func checkServiceHealth(port int, healthPath string) bool {
	if healthPath == "" {
		healthPath = "/"
	}
	if !strings.HasPrefix(healthPath, "/") {
		healthPath = "/" + healthPath
	}

	client := http.Client{
		Timeout: 300 * time.Millisecond,
	}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d%s", port, healthPath))
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 400
}

func (h *ProxyHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	subdomain := h.extractSubdomain(r.Host)

	// Route to specific app if subdomain requested
	if subdomain != "" {
		entry, found := h.reg.Get(subdomain)
		if !found {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprintf(w, `<!DOCTYPE html><html><body style="font-family:sans-serif;background:#0b0f19;color:#f1f5f9;padding:2rem;">
<h2>404 Not Found</h2>
<p>Service <code>%s.localhost</code> is not registered with DevProxy.</p>
<p>Register it with: <code>devproxy alloc %s</code> or <code>devproxy register %s &lt;port&gt;</code></p>
<p><a href="http://localhost:%d/" style="color:#818cf8;">← Back to DevProxy Directory</a></p>
</body></html>`, template.HTMLEscapeString(subdomain), template.HTMLEscapeString(subdomain), template.HTMLEscapeString(subdomain), h.listenPort)
			return
		}

		proxy := h.getReverseProxy(entry.Port)
		proxy.ServeHTTP(w, r)
		return
	}

	// Handle Dashboard or API on localhost
	if strings.HasPrefix(r.URL.Path, "/api/") {
		h.handleAPI(w, r)
		return
	}

	h.handleDashboard(w, r)
}

func (h *ProxyHandler) handleAPI(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/api/alloc" && r.Method == http.MethodPost:
		var req struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			HealthPath  string `json:"health_path"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		entry, err := h.reg.Allocate(req.Name, req.Description, req.HealthPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		resp := map[string]interface{}{
			"name":        entry.Name,
			"port":        entry.Port,
			"url":         fmt.Sprintf("http://%s.localhost:%d", entry.Name, h.listenPort),
			"description": entry.Description,
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)

	case r.URL.Path == "/api/register" && r.Method == http.MethodPost:
		var req struct {
			Name        string `json:"name"`
			Port        int    `json:"port"`
			Description string `json:"description"`
			HealthPath  string `json:"health_path"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := h.reg.Register(req.Name, req.Port, req.Description, req.HealthPath); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})

	case r.URL.Path == "/api/routes" && r.Method == http.MethodGet:
		routes := h.reg.List()
		sort.Slice(routes, func(i, j int) bool {
			return routes[i].Name < routes[j].Name
		})
		type RouteStatus struct {
			RouteEntry
			URL     string `json:"url"`
			Healthy bool   `json:"healthy"`
		}
		var out []RouteStatus
		for _, entry := range routes {
			out = append(out, RouteStatus{
				RouteEntry: entry,
				URL:        fmt.Sprintf("http://%s.localhost:%d", entry.Name, h.listenPort),
				Healthy:    checkServiceHealth(entry.Port, entry.HealthPath),
			})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)

	case strings.HasPrefix(r.URL.Path, "/api/routes/") && r.Method == http.MethodDelete:
		name := strings.TrimPrefix(r.URL.Path, "/api/routes/")
		if err := h.reg.Remove(name); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "deleted"})

	default:
		http.NotFound(w, r)
	}
}

type DashboardItem struct {
	Name        string
	Port        int
	Description string
	URL         string
	DirectURL   string
	Healthy     bool
	UpdatedAt   string
}

func (h *ProxyHandler) handleDashboard(w http.ResponseWriter, r *http.Request) {
	routes := h.reg.List()
	sort.Slice(routes, func(i, j int) bool {
		return routes[i].Name < routes[j].Name
	})

	var items []DashboardItem
	var wg sync.WaitGroup
	itemsMu := sync.Mutex{}

	for _, entry := range routes {
		wg.Add(1)
		go func(e RouteEntry) {
			defer wg.Done()
			healthy := checkServiceHealth(e.Port, e.HealthPath)
			item := DashboardItem{
				Name:        e.Name,
				Port:        e.Port,
				Description: e.Description,
				URL:         fmt.Sprintf("http://%s.localhost:%d", e.Name, h.listenPort),
				DirectURL:   fmt.Sprintf("http://127.0.0.1:%d", e.Port),
				Healthy:     healthy,
				UpdatedAt:   e.UpdatedAt.Format("2006-01-02 15:04"),
			}
			itemsMu.Lock()
			items = append(items, item)
			itemsMu.Unlock()
		}(entry)
	}
	wg.Wait()

	sort.Slice(items, func(i, j int) bool {
		return items[i].Name < items[j].Name
	})

	tmpl := template.Must(template.New("dashboard").Parse(dashboardHTML))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = tmpl.Execute(w, map[string]interface{}{
		"ListenPort": h.listenPort,
		"Services":   items,
		"TotalCount": len(items),
	})
}

const dashboardHTML = `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <title>DevProxy Directory</title>
  <style>
    :root {
      --bg: #0b0f19;
      --card-bg: #131b2e;
      --border: #263352;
      --text: #f1f5f9;
      --muted: #94a3b8;
      --primary: #6366f1;
      --primary-hover: #4f46e5;
      --success: #10b981;
      --danger: #ef4444;
      --radius: 8px;
    }
    * { box-sizing: border-box; margin: 0; padding: 0; }
    body {
      background: var(--bg);
      color: var(--text);
      font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
      padding: 2rem 1.5rem;
      max-width: 1000px;
      margin: 0 auto;
    }
    header {
      display: flex;
      justify-content: space-between;
      align-items: center;
      margin-bottom: 2rem;
      padding-bottom: 1rem;
      border-bottom: 1px solid var(--border);
    }
    h1 { font-size: 1.5rem; font-weight: 700; display: flex; align-items: center; gap: 0.6rem; }
    .badge {
      background: var(--primary);
      color: white;
      font-size: 0.75rem;
      padding: 2px 8px;
      border-radius: 4px;
      font-weight: 600;
    }
    .service-grid {
      display: grid;
      grid-template-columns: repeat(auto-fill, minmax(290px, 1fr));
      gap: 1.25rem;
      margin-bottom: 2rem;
    }
    .service-card {
      background: var(--card-bg);
      border: 1px solid var(--border);
      border-radius: var(--radius);
      padding: 1.25rem;
      display: flex;
      flex-direction: column;
      gap: 0.75rem;
      transition: transform 0.15s ease, border-color 0.15s ease;
    }
    .service-card:hover {
      border-color: var(--primary);
      transform: translateY(-2px);
    }
    .card-header {
      display: flex;
      justify-content: space-between;
      align-items: center;
    }
    .service-name {
      font-size: 1.1rem;
      font-weight: 600;
      color: var(--text);
      text-decoration: none;
    }
    .service-name:hover {
      color: var(--primary);
      text-decoration: underline;
    }
    .status-dot {
      width: 10px;
      height: 10px;
      border-radius: 50%;
      display: inline-block;
    }
    .status-healthy { background: var(--success); box-shadow: 0 0 8px rgba(16, 185, 129, 0.5); }
    .status-down { background: var(--danger); box-shadow: 0 0 8px rgba(239, 68, 68, 0.4); }
    .service-desc {
      font-size: 0.85rem;
      color: var(--muted);
      line-height: 1.4;
      min-height: 2.4em;
    }
    .card-footer {
      display: flex;
      justify-content: space-between;
      align-items: center;
      font-size: 0.8rem;
      padding-top: 0.5rem;
      border-top: 1px solid rgba(255, 255, 255, 0.05);
      color: var(--muted);
    }
    .port-tag {
      font-family: monospace;
      background: rgba(255, 255, 255, 0.06);
      padding: 2px 6px;
      border-radius: 4px;
    }
    .instructions {
      background: var(--card-bg);
      border: 1px solid var(--border);
      border-radius: var(--radius);
      padding: 1.25rem;
      font-size: 0.85rem;
      color: var(--muted);
      line-height: 1.6;
    }
    .instructions code {
      background: rgba(255, 255, 255, 0.08);
      color: #818cf8;
      padding: 2px 6px;
      border-radius: 4px;
      font-family: monospace;
    }
    .empty-state {
      padding: 3rem;
      text-align: center;
      color: var(--muted);
    }
  </style>
</head>
<body>
  <header>
    <h1>🌐 DevProxy Directory <span class="badge">:{{.ListenPort}}</span></h1>
    <span style="font-size: 0.85rem; color: var(--muted);">{{.TotalCount}} service(s) registered</span>
  </header>

  {{if .Services}}
  <div class="service-grid">
    {{range .Services}}
    <div class="service-card">
      <div class="card-header">
        <a href="{{.URL}}" class="service-name" target="_blank">{{.Name}}</a>
        <span class="status-dot {{if .Healthy}}status-healthy{{else}}status-down{{end}}" title="{{if .Healthy}}Online (Healthy){{else}}Offline / Unreachable{{end}}"></span>
      </div>
      <div class="service-desc">
        {{if .Description}}{{.Description}}{{else}}Local development service{{end}}
      </div>
      <div class="card-footer">
        <span class="port-tag">127.0.0.1:{{.Port}}</span>
        <a href="{{.URL}}" style="color: #818cf8; text-decoration: none; font-weight: 500;" target="_blank">Open ↗</a>
      </div>
    </div>
    {{end}}
  </div>
  {{else}}
  <div class="empty-state">
    <p>No services registered yet.</p>
  </div>
  {{end}}

  <div class="instructions">
    <strong>Agent Instructions:</strong><br>
    To allocate a port for a new service: <code>PORT=$(devproxy alloc &lt;app-name&gt;)</code><br>
    Then bind your app to <code>127.0.0.1:$PORT</code>. It will automatically route at <code>http://&lt;app-name&gt;.localhost:{{.ListenPort}}</code>.
  </div>
</body>
</html>`
