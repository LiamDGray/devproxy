package main

import (
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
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
	launcher   *Launcher
}

func NewProxyHandler(reg *Registry, listenPort int) *ProxyHandler {
	return &ProxyHandler{
		reg:        reg,
		listenPort: listenPort,
		proxies:    make(map[int]*httputil.ReverseProxy),
		launcher:   NewLauncher(reg),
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

		isBrowserRoot := (r.URL.Path == "/" || r.URL.Path == "/__readme" || r.URL.Path == "/__docs") &&
			(r.Method == http.MethodGet || r.Method == http.MethodHead) &&
			!strings.Contains(r.Header.Get("Accept"), "application/json")

		if (entry.NoFrontend && isBrowserRoot) || r.URL.Path == "/__readme" || r.URL.Path == "/__docs" {
			h.serveReadmeDocs(w, entry)
			return
		}

		if !checkServiceHealth(entry.Port, entry.HealthPath) {
			if entry.LaunchCmd != "" {
				_ = h.launcher.Launch(entry.Name)
				h.serveSplash(w, entry)
				return
			}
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

	case strings.HasSuffix(r.URL.Path, "/launch") && r.Method == http.MethodPost:
		name := strings.TrimPrefix(r.URL.Path, "/api/routes/")
		name = strings.TrimSuffix(name, "/launch")
		if err := h.launcher.Launch(name); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "launching", "name": name})

	case strings.HasSuffix(r.URL.Path, "/stop") && r.Method == http.MethodPost:
		name := strings.TrimPrefix(r.URL.Path, "/api/routes/")
		name = strings.TrimSuffix(name, "/stop")
		if err := h.launcher.Stop(name); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "stopped", "name": name})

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

func (h *ProxyHandler) serveSplash(w http.ResponseWriter, entry RouteEntry) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	tmpl := template.Must(template.New("splash").Parse(splashHTML))
	_ = tmpl.Execute(w, map[string]interface{}{
		"Name":        entry.Name,
		"Port":        entry.Port,
		"Description": entry.Description,
		"ListenPort":  h.listenPort,
	})
}

func (h *ProxyHandler) serveReadmeDocs(w http.ResponseWriter, entry RouteEntry) {
	readmeContent := ""
	readmeFound := false

	if entry.LaunchDir != "" {
		candidates := []string{
			filepath.Join(entry.LaunchDir, "README.md"),
			filepath.Join(entry.LaunchDir, "README.markdown"),
			filepath.Join(entry.LaunchDir, "README.org"),
			filepath.Join(entry.LaunchDir, "README.txt"),
			filepath.Join(entry.LaunchDir, "README"),
		}
		for _, c := range candidates {
			if data, err := os.ReadFile(c); err == nil && len(data) > 0 {
				readmeContent = string(data)
				readmeFound = true
				break
			}
		}
	}

	if !readmeFound {
		readmeContent = fmt.Sprintf("# %s\n\n%s\n\n*Note: No README.md was found in `%s`.*",
			entry.Name, entry.Description, entry.LaunchDir)
	}

	renderedBody := renderMarkdownToHTML(readmeContent)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)

	tmpl := template.Must(template.New("readme").Parse(readmeHTML))
	_ = tmpl.Execute(w, map[string]interface{}{
		"Name":        entry.Name,
		"Port":        entry.Port,
		"Description": entry.Description,
		"ListenPort":  h.listenPort,
		"LaunchDir":   entry.LaunchDir,
		"Content":     renderedBody,
	})
}

func renderMarkdownToHTML(input string) template.HTML {
	lines := strings.Split(input, "\n")
	var out strings.Builder
	inCode := false
	isMermaid := false
	inList := false

	flushList := func() {
		if inList {
			out.WriteString("</ul>\n")
			inList = false
		}
	}

	reLink := regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)
	reCode := regexp.MustCompile("`([^`]+)`")
	reBold := regexp.MustCompile(`\*\*([^*]+)\*\*`)
	reItalic := regexp.MustCompile(`\*([^*]+)\*`)
	reImage := regexp.MustCompile(`!\[([^\]]*)\]\(([^)]+)\)`)

	formatInline := func(s string) string {
		s = html.EscapeString(s)
		s = reImage.ReplaceAllString(s, `<img src="$2" alt="$1" style="max-width:100%;border-radius:6px;margin:0.5rem 0;" />`)
		s = reLink.ReplaceAllString(s, `<a href="$2" target="_blank" style="color:#818cf8;text-decoration:underline;">$1</a>`)
		s = reCode.ReplaceAllString(s, `<code style="background:#1e293b;padding:0.2rem 0.4rem;border-radius:4px;color:#f43f5e;font-size:0.9em;">$1</code>`)
		s = reBold.ReplaceAllString(s, `<strong>$1</strong>`)
		s = reItalic.ReplaceAllString(s, `<em>$1</em>`)
		return s
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		// Code block toggle
		if strings.HasPrefix(trimmed, "```") {
			flushList()
			if inCode {
				if isMermaid {
					out.WriteString("</div>\n")
					isMermaid = false
				} else {
					out.WriteString("</code></pre>\n")
				}
				inCode = false
			} else {
				inCode = true
				lang := strings.TrimPrefix(trimmed, "```")
				lang = strings.TrimSpace(strings.ToLower(lang))
				if lang == "mermaid" {
					isMermaid = true
					out.WriteString(`<div class="mermaid" style="background:#0f172a;border:1px solid #334155;border-radius:8px;padding:1.5rem;margin:1.5rem 0;display:flex;justify-content:center;">`)
				} else {
					isMermaid = false
					out.WriteString(`<pre style="background:#0f172a;border:1px solid #334155;border-radius:8px;padding:1rem;overflow-x:auto;margin:1rem 0;color:#e2e8f0;font-family:monospace;font-size:0.9rem;"><code>`)
				}
			}
			continue
		}

		if inCode {
			if isMermaid {
				out.WriteString(line)
				out.WriteString("\n")
			} else {
				out.WriteString(html.EscapeString(line))
				out.WriteString("\n")
			}
			continue
		}

		// Horizontal rule
		if trimmed == "---" || trimmed == "***" || trimmed == "___" {
			flushList()
			out.WriteString(`<hr style="border:0;border-top:1px solid #334155;margin:2rem 0;" />` + "\n")
			continue
		}

		// Headings
		if strings.HasPrefix(trimmed, "# ") {
			flushList()
			out.WriteString(fmt.Sprintf(`<h1 style="font-size:2rem;font-weight:700;margin:1.8rem 0 0.8rem;color:#f8fafc;border-bottom:1px solid #1e293b;padding-bottom:0.5rem;">%s</h1>`+"\n", formatInline(trimmed[2:])))
			continue
		}
		if strings.HasPrefix(trimmed, "## ") {
			flushList()
			out.WriteString(fmt.Sprintf(`<h2 style="font-size:1.5rem;font-weight:600;margin:1.5rem 0 0.6rem;color:#f1f5f9;border-bottom:1px solid #1e293b;padding-bottom:0.4rem;">%s</h2>`+"\n", formatInline(trimmed[3:])))
			continue
		}
		if strings.HasPrefix(trimmed, "### ") {
			flushList()
			out.WriteString(fmt.Sprintf(`<h3 style="font-size:1.25rem;font-weight:600;margin:1.2rem 0 0.5rem;color:#e2e8f0;">%s</h3>`+"\n", formatInline(trimmed[4:])))
			continue
		}
		if strings.HasPrefix(trimmed, "#### ") {
			flushList()
			out.WriteString(fmt.Sprintf(`<h4 style="font-size:1.1rem;font-weight:600;margin:1rem 0 0.4rem;color:#cbd5e1;">%s</h4>`+"\n", formatInline(trimmed[5:])))
			continue
		}

		// Blockquotes
		if strings.HasPrefix(trimmed, "> ") {
			flushList()
			out.WriteString(fmt.Sprintf(`<blockquote style="border-left:4px solid #6366f1;padding:0.5rem 1rem;margin:1rem 0;background:rgba(99,102,241,0.05);color:#94a3b8;border-radius:0 6px 6px 0;">%s</blockquote>`+"\n", formatInline(trimmed[2:])))
			continue
		}

		// Unordered list
		if strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") {
			if !inList {
				out.WriteString(`<ul style="margin:0.8rem 0;padding-left:1.5rem;color:#cbd5e1;line-height:1.7;">` + "\n")
				inList = true
			}
			out.WriteString(fmt.Sprintf(`<li>%s</li>`+"\n", formatInline(trimmed[2:])))
			continue
		}

		// Empty line
		if trimmed == "" {
			flushList()
			continue
		}

		// Normal paragraph
		flushList()
		out.WriteString(fmt.Sprintf(`<p style="line-height:1.7;margin:0.8rem 0;color:#cbd5e1;">%s</p>`+"\n", formatInline(trimmed)))
	}

	flushList()
	if inCode {
		out.WriteString("</code></pre>\n")
	}

	return template.HTML(out.String())
}

type DashboardItem struct {
	Name        string
	Port        int
	Description string
	URL         string
	DirectURL   string
	Healthy     bool
	HasLauncher bool
	NoFrontend  bool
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
				HasLauncher: e.LaunchCmd != "",
				NoFrontend:  e.NoFrontend,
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
    .btn {
      padding: 4px 10px;
      border-radius: 4px;
      font-size: 0.8rem;
      font-weight: 500;
      cursor: pointer;
      border: 1px solid transparent;
      text-decoration: none;
      display: inline-flex;
      align-items: center;
      gap: 4px;
      transition: background 0.15s ease;
    }
    .btn-open {
      background: rgba(99, 102, 241, 0.2);
      color: #818cf8;
      border-color: rgba(99, 102, 241, 0.4);
    }
    .btn-open:hover { background: rgba(99, 102, 241, 0.35); }
    .btn-open-dim {
      background: rgba(255, 255, 255, 0.05);
      color: var(--muted);
      border-color: var(--border);
    }
    .btn-open-dim:hover { color: var(--text); }
    .btn-launch {
      background: rgba(16, 185, 129, 0.2);
      color: #34d399;
      border-color: rgba(16, 185, 129, 0.4);
    }
    .btn-launch:hover { background: rgba(16, 185, 129, 0.35); }
    .btn-stop {
      background: rgba(239, 68, 68, 0.15);
      color: #f87171;
      border-color: rgba(239, 68, 68, 0.3);
    }
    .btn-stop:hover { background: rgba(239, 68, 68, 0.25); }
    .btn-group {
      display: flex;
      align-items: center;
      gap: 6px;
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
        {{if .NoFrontend}}<span style="font-size: 0.7rem; background: rgba(147, 51, 234, 0.2); color: #c084fc; border: 1px solid rgba(147, 51, 234, 0.4); padding: 0.1rem 0.4rem; border-radius: 4px; margin-left: 0.4rem;">Docs 📖</span>{{end}}
        <span class="status-dot {{if .Healthy}}status-healthy{{else}}status-down{{end}}" title="{{if .Healthy}}Online (Healthy){{else}}Offline / Unreachable{{end}}"></span>
      </div>
      <div class="service-desc">
        {{if .Description}}{{.Description}}{{else}}Local development service{{end}}
      </div>
      <div class="card-footer">
        <span class="port-tag">127.0.0.1:{{.Port}}</span>
        <div class="btn-group">
          {{if .Healthy}}
            <a href="{{.URL}}" class="btn btn-open" target="_blank">{{if .NoFrontend}}Open Docs ↗{{else}}Open ↗{{end}}</a>
            {{if .HasLauncher}}<button class="btn btn-stop" onclick="stopService('{{.Name}}', this)">Stop</button>{{end}}
          {{else}}
            {{if .HasLauncher}}<button class="btn btn-launch" onclick="launchService('{{.Name}}', this)">▶ Launch</button>{{end}}
            <a href="{{.URL}}" class="btn btn-open-dim" target="_blank" title="View documentation">{{if .NoFrontend}}Open Docs ↗{{else}}Open ↗{{end}}</a>
          {{end}}
        </div>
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
    To allocate a port: <code>PORT=$(devproxy alloc &lt;app-name&gt; --launch "...")</code><br>
    Then bind your app to <code>127.0.0.1:$PORT</code>. It will automatically route at <code>http://&lt;app-name&gt;.localhost:{{.ListenPort}}</code>.
  </div>

  <script>
    async function launchService(name, btn) {
      btn.disabled = true;
      btn.innerText = "Launching...";
      try {
        const res = await fetch('/api/routes/' + encodeURIComponent(name) + '/launch', { method: 'POST' });
        if (!res.ok) throw new Error(await res.text());
        pollHealth(name, btn);
      } catch (err) {
        alert("Launch failed: " + err.message);
        btn.disabled = false;
        btn.innerText = "▶ Launch";
      }
    }

    async function stopService(name, btn) {
      btn.disabled = true;
      btn.innerText = "Stopping...";
      try {
        const res = await fetch('/api/routes/' + encodeURIComponent(name) + '/stop', { method: 'POST' });
        if (!res.ok) throw new Error(await res.text());
        setTimeout(() => window.location.reload(), 1200);
      } catch (err) {
        alert("Stop failed: " + err.message);
        btn.disabled = false;
        btn.innerText = "Stop";
      }
    }

    function pollHealth(name, btn) {
      let attempts = 0;
      const interval = setInterval(async () => {
        attempts++;
        try {
          const res = await fetch('/api/routes');
          const routes = await res.json();
          const match = routes.find(r => r.name === name);
          if (match && match.healthy) {
            clearInterval(interval);
            window.location.reload();
          }
        } catch (e) {}
        if (attempts > 30) {
          clearInterval(interval);
          btn.disabled = false;
          btn.innerText = "Retry Launch";
        }
      }, 500);
    }
  </script>
</body>
</html>`

const splashHTML = `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <title>Starting {{.Name}}...</title>
  <style>
    body {
      background: #0b0f19;
      color: #f1f5f9;
      font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
      display: flex;
      align-items: center;
      justify-content: center;
      min-height: 100vh;
      margin: 0;
    }
    .splash-card {
      background: #131b2e;
      border: 1px solid #263352;
      border-radius: 12px;
      padding: 2.5rem;
      max-width: 440px;
      width: 90%;
      text-align: center;
      box-shadow: 0 10px 25px rgba(0, 0, 0, 0.4);
    }
    .spinner {
      width: 44px;
      height: 44px;
      border: 4px solid rgba(99, 102, 241, 0.2);
      border-top-color: #6366f1;
      border-radius: 50%;
      animation: spin 0.8s linear infinite;
      margin: 0 auto 1.5rem auto;
    }
    @keyframes spin { to { transform: rotate(360deg); } }
    h2 { font-size: 1.3rem; margin-bottom: 0.5rem; }
    p { color: #94a3b8; font-size: 0.9rem; line-height: 1.5; margin-bottom: 1.5rem; }
    .status-tag {
      font-family: monospace;
      background: rgba(255, 255, 255, 0.06);
      padding: 4px 10px;
      border-radius: 6px;
      font-size: 0.82rem;
      color: #818cf8;
      display: inline-block;
    }
    .back-link {
      display: block;
      margin-top: 1.5rem;
      color: #94a3b8;
      text-decoration: none;
      font-size: 0.85rem;
    }
    .back-link:hover { color: #f1f5f9; }
  </style>
</head>
<body>
  <div class="splash-card">
    <div class="spinner"></div>
    <h2>Starting {{.Name}}...</h2>
    <p>{{if .Description}}{{.Description}}{{else}}Booting development application in the background.{{end}}</p>
    <div class="status-tag">Waiting for 127.0.0.1:{{.Port}}</div>
    <a href="http://localhost:{{.ListenPort}}/" class="back-link">← Back to DevProxy Directory</a>
  </div>

  <script>
    let tries = 0;
    const interval = setInterval(async () => {
      tries++;
      try {
        const res = await fetch('/api/routes');
        const routes = await res.json();
        const app = routes.find(r => r.name === "{{.Name}}");
        if (app && app.healthy) {
          clearInterval(interval);
          window.location.reload();
        }
      } catch (err) {}
      if (tries > 45) {
        clearInterval(interval);
        document.querySelector('h2').innerText = "Launch timed out";
        document.querySelector('p').innerText = "The service took longer than expected to report healthy.";
      }
    }, 600);
  </script>
</body>
</html>`

const readmeHTML = `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{{.Name}} — DevProxy Documentation</title>
  <style>
    :root {
      --bg: #0b0f19;
      --card-bg: #131c2e;
      --border: #1e293b;
      --text: #f1f5f9;
      --muted: #94a3b8;
      --accent: #6366f1;
    }
    * { box-sizing: border-box; margin: 0; padding: 0; }
    body {
      font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, Helvetica, Arial, sans-serif;
      background: var(--bg);
      color: var(--text);
      padding: 2rem 1rem;
      display: flex;
      justify-content: center;
    }
    .container {
      max-width: 900px;
      width: 100%;
    }
    .nav-bar {
      display: flex;
      align-items: center;
      justify-content: space-between;
      margin-bottom: 2rem;
      padding-bottom: 1rem;
      border-bottom: 1px solid var(--border);
    }
    .nav-bar a {
      color: var(--accent);
      text-decoration: none;
      font-size: 0.95rem;
    }
    .nav-bar a:hover {
      text-decoration: underline;
    }
    .service-badge {
      background: rgba(99, 102, 241, 0.15);
      border: 1px solid var(--accent);
      color: #818cf8;
      font-size: 0.75rem;
      padding: 0.25rem 0.6rem;
      border-radius: 9999px;
      font-weight: 600;
    }
    .header-box {
      background: var(--card-bg);
      border: 1px solid var(--border);
      border-radius: 12px;
      padding: 1.5rem;
      margin-bottom: 2rem;
      display: flex;
      justify-content: space-between;
      align-items: center;
      flex-wrap: wrap;
      gap: 1rem;
    }
    .header-box h1 {
      font-size: 1.6rem;
      color: #fff;
    }
    .header-box p {
      color: var(--muted);
      font-size: 0.95rem;
      margin-top: 0.25rem;
    }
    .readme-card {
      background: var(--card-bg);
      border: 1px solid var(--border);
      border-radius: 12px;
      padding: 2.5rem;
      box-shadow: 0 10px 25px -5px rgba(0, 0, 0, 0.4);
    }
    .markdown-body pre {
      background: #080c14;
      border: 1px solid #1e293b;
      border-radius: 8px;
      padding: 1rem;
      overflow-x: auto;
      margin: 1.2rem 0;
    }
    .markdown-body code {
      font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
    }
    .footer {
      text-align: center;
      margin-top: 3rem;
      font-size: 0.85rem;
      color: var(--muted);
    }
  </style>
</head>
<body>
  <div class="container">
    <div class="nav-bar">
      <a href="http://localhost:{{.ListenPort}}/">← Back to DevProxy Directory</a>
      <span class="service-badge">📖 Headless API / MCP Service</span>
    </div>

    <div class="header-box">
      <div>
        <h1>{{.Name}}</h1>
        <p>{{if .Description}}{{.Description}}{{else}}Backend service with no graphical interface{{end}}</p>
      </div>
      <div>
        <span style="font-family: monospace; background: #080c14; border: 1px solid #334155; padding: 0.35rem 0.75rem; border-radius: 6px; font-size: 0.85rem; color: #38bdf8;">
          127.0.0.1:{{.Port}}
        </span>
      </div>
    </div>

    <div class="readme-card markdown-body">
      {{.Content}}
    </div>

    <div class="footer">
      Rendered automatically by <strong>DevProxy</strong> from <code>{{.LaunchDir}}/README.md</code>
    </div>
  </div>
  <script type="module">
    import mermaid from 'https://cdn.jsdelivr.net/npm/mermaid@11/dist/mermaid.esm.min.mjs';
    mermaid.initialize({ startOnLoad: true, theme: 'dark' });
  </script>
</body>
</html>`


