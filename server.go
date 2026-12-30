package main

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"html/template"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type ProxyHandler struct {
	reg          *Registry
	listenPort   int
	proxies      map[int]*httputil.ReverseProxy
	proxiesMu    sync.RWMutex
	launcher     *Launcher
	authToken    string
	allowedHosts []string
}

const maxAPIRequestBody = 64 << 10

func (h *ProxyHandler) SetAuthToken(token string) {
	h.authToken = token
}

func (h *ProxyHandler) SetAllowedHosts(hosts []string) {
	h.allowedHosts = append([]string(nil), hosts...)
}

func isLoopbackBind(bind string) bool {
	bind = strings.TrimSpace(bind)
	if bind == "" {
		return false
	}
	if strings.EqualFold(bind, "localhost") {
		return true
	}
	if host, _, err := net.SplitHostPort(bind); err == nil {
		bind = host
	}
	bind = strings.Trim(bind, "[]")
	ip := net.ParseIP(bind)
	return ip != nil && ip.IsLoopback()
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
	p = &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(targetURL)
			prepareProxyRequest(pr)
		},
	}

	// Custom error handler for friendly unreachable messages
	p.ErrorHandler = func(w http.ResponseWriter, req *http.Request, err error) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = fmt.Fprintf(w, `<!DOCTYPE html><html><body style="font-family:sans-serif;background:#0b0f19;color:#f1f5f9;padding:2rem;">
<h2>502 Bad Gateway</h2>
<p>Unable to connect to upstream service on port <strong>%d</strong>: %s</p>
<p>Ensure the service is running and listening on <code>127.0.0.1:%d</code>.</p>
<p><a href="http://localhost:%d/" style="color:#818cf8;">← Back to DevProxy Directory</a></p>
</body></html>`, targetPort, html.EscapeString(err.Error()), targetPort, h.listenPort)
	}

	h.proxies[targetPort] = p
	return p
}

func prepareProxyRequest(pr *httputil.ProxyRequest) {
	for _, header := range []string{
		"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto",
		"X-Real-IP", "X-Forwarded-Port", "X-Forwarded-Prefix",
		"CF-Connecting-IP", "True-Client-IP",
	} {
		pr.Out.Header.Del(header)
	}
	pr.SetXForwarded()
	pr.Out.Host = pr.In.Host
	proto := "http"
	if pr.In.TLS != nil {
		proto = "https"
	}
	pr.Out.Header.Set("X-Forwarded-Proto", proto)
}

type redirectRewriter struct {
	http.ResponseWriter
	prefix string
}

func (rw *redirectRewriter) Unwrap() http.ResponseWriter {
	return rw.ResponseWriter
}

func (rw *redirectRewriter) WriteHeader(statusCode int) {
	if loc := rw.Header().Get("Location"); loc != "" {
		// Only rewrite relative paths starting with /
		if strings.HasPrefix(loc, "/") && !strings.HasPrefix(loc, "//") && !strings.HasPrefix(loc, rw.prefix+"/") && loc != rw.prefix {
			rw.Header().Set("Location", rw.prefix+loc)
		}
	}
	rw.ResponseWriter.WriteHeader(statusCode)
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

func (h *ProxyHandler) extractAppFromReferer(r *http.Request) (*RouteEntry, string) {
	ref := r.Header.Get("Referer")
	if ref == "" {
		return nil, ""
	}
	refURL, err := url.Parse(ref)
	if err != nil {
		return nil, ""
	}
	parts := strings.Split(strings.TrimPrefix(refURL.Path, "/"), "/")
	if len(parts) > 0 && parts[0] != "" {
		if entry, found := h.reg.Get(parts[0]); found {
			return &entry, parts[0]
		}
	}
	return nil, ""
}

var serviceHealthClient = &http.Client{Timeout: 300 * time.Millisecond}

func checkServiceHealth(port int, healthPath string) bool {
	return checkServiceHealthWithClient(serviceHealthClient, port, healthPath)
}

func checkServiceHealthWithClient(client *http.Client, port int, healthPath string) bool {
	if healthPath == "" {
		healthPath = "/"
	}
	if !strings.HasPrefix(healthPath, "/") {
		healthPath = "/" + healthPath
	}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d%s", port, healthPath))
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode >= 200 && resp.StatusCode < 400
}

func (h *ProxyHandler) executeForwardAuth(w http.ResponseWriter, r *http.Request, forwardAuthURL, origURI string) bool {
	// Parse forward auth target
	authURL, err := url.Parse(forwardAuthURL)
	if err != nil {
		http.Error(w, "Invalid forward_auth configuration", http.StatusInternalServerError)
		return false
	}

	// Forward query parameters, prioritizing token
	q := authURL.Query()
	for k, v := range r.URL.Query() {
		for _, val := range v {
			q.Add(k, val)
		}
	}
	authURL.RawQuery = q.Encode()

	authReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, authURL.String(), nil)
	if err != nil {
		http.Error(w, "Failed to create auth request", http.StatusInternalServerError)
		return false
	}

	// Pass original metadata
	authReq.Header.Set("X-Original-URI", origURI)
	authReq.Header.Set("X-Original-Method", r.Method)
	if token := r.URL.Query().Get("token"); token != "" {
		authReq.Header.Set("X-Original-Token", token)
	}

	// Propagate caller and upstream auth headers, but never trust the client's
	// own forwarding headers: derive X-Forwarded-For from the peer address.
	headersToForward := []string{
		"X-Worker-Secret",
		"Cf-Access-Jwt-Assertion",
		"X-Admin-Key",
		"Authorization",
		"Cookie",
	}
	for _, hdr := range headersToForward {
		if val := r.Header.Get(hdr); val != "" {
			authReq.Header.Set(hdr, val)
		}
	}
	peerIP, _, splitErr := net.SplitHostPort(r.RemoteAddr)
	if splitErr != nil {
		peerIP = r.RemoteAddr
	}
	authReq.Header.Set("X-Forwarded-For", peerIP)

	client := http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(authReq)
	if err != nil {
		http.Error(w, fmt.Sprintf("Authentication upstream error: %v", err), http.StatusBadGateway)
		return false
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusOK {
		return true
	}

	// Forward rejection status, headers, and body
	for k, vv := range resp.Header {
		for _, v := range vv {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
	return false
}

func (h *ProxyHandler) isAllowedHost(hostHeader string) bool {
	host := strings.TrimSpace(hostHeader)
	if parsed, _, err := net.SplitHostPort(host); err == nil {
		host = parsed
	}
	host = strings.Trim(host, "[]")
	if host == "" {
		return false
	}
	lower := strings.ToLower(host)
	if lower == "localhost" || strings.HasSuffix(lower, ".localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return true
	}
	for _, allowed := range h.allowedHosts {
		if strings.EqualFold(host, strings.Trim(strings.TrimSpace(allowed), "[]")) {
			return true
		}
	}
	return false
}

func (h *ProxyHandler) validToken(r *http.Request) bool {
	if h.authToken == "" {
		return true
	}
	var candidates []string
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		candidates = append(candidates, strings.TrimSpace(auth[7:]))
	}
	if v := r.Header.Get("X-DevProxy-Token"); v != "" {
		candidates = append(candidates, v)
	}
	if v := r.URL.Query().Get("token"); v != "" {
		candidates = append(candidates, v)
	}
	if cookie, err := r.Cookie("devproxy_admin_token"); err == nil {
		candidates = append(candidates, cookie.Value)
	}
	for _, candidate := range candidates {
		if len(candidate) == len(h.authToken) &&
			subtle.ConstantTimeCompare([]byte(candidate), []byte(h.authToken)) == 1 {
			return true
		}
	}
	return false
}

func (h *ProxyHandler) requireAuthorization(w http.ResponseWriter, r *http.Request) bool {
	if h.authToken == "" || h.validToken(r) {
		if h.authToken != "" && r.URL.Query().Get("token") == h.authToken {
			http.SetCookie(w, &http.Cookie{ // #nosec G124 -- HttpOnly and SameSite are set; Secure is enabled when TLS is present
				Name:     "devproxy_admin_token",
				Value:    h.authToken,
				Path:     "/",
				HttpOnly: true,
				SameSite: http.SameSiteStrictMode,
				Secure:   r.TLS != nil,
			})
		}
		return true
	}
	w.Header().Set("WWW-Authenticate", "Bearer")
	http.Error(w, "unauthorized", http.StatusUnauthorized)
	return false
}

func isManagementPath(path string) bool {
	return path == "" || path == "/" || path == "/api" || strings.HasPrefix(path, "/api/")
}

func (h *ProxyHandler) validateStateChanging(w http.ResponseWriter, r *http.Request) bool {
	switch r.Method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return true
	}
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type"))), "application/json") {
		http.Error(w, "Content-Type must be application/json", http.StatusUnsupportedMediaType)
		return false
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		http.Error(w, "cross-site request rejected", http.StatusForbidden)
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Host == "" || !strings.EqualFold(u.Host, r.Host) {
			http.Error(w, "cross-origin request rejected", http.StatusForbidden)
			return false
		}
	}
	return true
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst interface{}) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxAPIRequestBody)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, err.Error(), http.StatusBadRequest)
		}
		return false
	}
	return true
}

func (h *ProxyHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")

	authenticated := false
	if isManagementPath(r.URL.Path) && h.authToken != "" {
		if !h.requireAuthorization(w, r) {
			return
		}
		authenticated = true
	} else if h.authToken != "" && h.validToken(r) {
		authenticated = true
	}
	if !authenticated && !h.isAllowedHost(r.Host) {
		http.Error(w, "host not allowed", http.StatusForbidden)
		return
	}

	origURI := r.URL.RequestURI()
	if origURI == "" {
		origURI = r.URL.String()
	}

	// Proxied apps do not use subdomains; redirect any incoming subdomain request to the top-level folder
	if sub := h.extractSubdomain(r.Host); sub != "" {
		targetPath := "/" + sub
		if r.URL.Path != "/" {
			targetPath += r.URL.Path
		}
		if r.URL.RawQuery != "" {
			targetPath += "?" + r.URL.RawQuery
		}
		targetURL := fmt.Sprintf("http://localhost:%d%s", h.listenPort, targetPath)
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			http.Redirect(w, r, targetURL, http.StatusMovedPermanently) // #nosec G710 -- target is a sanitized local route path
		} else {
			http.Redirect(w, r, targetURL, http.StatusPermanentRedirect) // #nosec G710 -- target is a sanitized local route path
		}
		return
	}

	// Handle Dashboard at root
	if r.URL.Path == "/" || r.URL.Path == "" {
		h.handleDashboard(w, r)
		return
	}

	// Handle DevProxy internal API
	if strings.HasPrefix(r.URL.Path, "/api/") {
		h.handleAPI(w, r)
		return
	}

	// Top-level folder routing: /<app-name> or /<app-name>/...
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	appName := parts[0]
	entry, found := h.reg.Get(appName)
	if !found {
		// Fallback: check if the un-prefixed asset was requested by a registered app via Referer
		if _, refAppName := h.extractAppFromReferer(r); refAppName != "" {
			targetURL := "/" + refAppName + r.URL.RequestURI()
			http.Redirect(w, r, targetURL, http.StatusTemporaryRedirect) // #nosec G710 -- target is a sanitized local route path
			return
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprintf(w, `<!DOCTYPE html><html><body style="font-family:sans-serif;background:#0b0f19;color:#f1f5f9;padding:2rem;">
<h2>404 Not Found</h2>
<p>Service <code>%s</code> is not registered with DevProxy.</p>
<p>Register it with: <code>devproxy alloc %s</code> or <code>devproxy register %s &lt;port&gt;</code></p>
<p><a href="http://localhost:%d/" style="color:#818cf8;">← Back to DevProxy Directory</a></p>
</body></html>`, template.HTMLEscapeString(appName), template.HTMLEscapeString(appName), template.HTMLEscapeString(appName), h.listenPort)
		return
	}

	pathPrefixRoute := "/" + appName
	newPath := strings.TrimPrefix(r.URL.Path, pathPrefixRoute)
	if newPath == "" {
		newPath = "/"
	}
	r.URL.Path = newPath

	if entry.ForwardAuth != "" {
		if !h.executeForwardAuth(w, r, entry.ForwardAuth, origURI) {
			return
		}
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
			launchErr := h.launcher.Launch(entry.Name)
			if launchErr != nil {
				log.Printf("devproxy: launch %s failed: %v", entry.Name, launchErr)
			}
			if isAPIRequest(r) {
				const retryAfterSec = 20
				message := fmt.Sprintf("Service %s is starting; retry after %d seconds.", entry.Name, retryAfterSec)
				if launchErr != nil {
					message = fmt.Sprintf("Failed to launch %s: %v", entry.Name, launchErr)
				}
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.Header().Set("Retry-After", strconv.Itoa(retryAfterSec))
				w.WriteHeader(http.StatusServiceUnavailable)
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"status":      "starting",
					"service":     entry.Name,
					"retry_after": retryAfterSec,
					"error":       message,
				})
				return
			}
			h.serveSplash(w, entry)
			return
		}
	}

	h.launcher.Touch(entry.Name)
	proxy := h.getReverseProxy(entry.Port)
	w = &redirectRewriter{
		ResponseWriter: w,
		prefix:         pathPrefixRoute,
	}
	proxy.ServeHTTP(w, r)
}

type apiRouteStatus struct {
	Name           string    `json:"name"`
	Port           int       `json:"port"`
	Description    string    `json:"description,omitempty"`
	HealthPath     string    `json:"health_path,omitempty"`
	IdleTimeoutSec int       `json:"idle_timeout_sec,omitempty"`
	NoFrontend     bool      `json:"no_frontend,omitempty"`
	URL            string    `json:"url"`
	Healthy        bool      `json:"healthy"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func (h *ProxyHandler) handleAPI(w http.ResponseWriter, r *http.Request) {
	if !h.validateStateChanging(w, r) {
		return
	}
	switch {
	case r.URL.Path == "/api/alloc" && r.Method == http.MethodPost:
		var req struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			HealthPath  string `json:"health_path"`
		}
		if !decodeJSONBody(w, r, &req) {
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
			"url":         fmt.Sprintf("http://localhost:%d/%s", h.listenPort, entry.Name),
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
		if !decodeJSONBody(w, r, &req) {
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
		var out []apiRouteStatus
		for _, entry := range routes {
			out = append(out, apiRouteStatus{
				Name:           entry.Name,
				Port:           entry.Port,
				Description:    entry.Description,
				HealthPath:     entry.HealthPath,
				IdleTimeoutSec: entry.IdleTimeoutSec,
				NoFrontend:     entry.NoFrontend,
				URL:            fmt.Sprintf("http://localhost:%d/%s", h.listenPort, entry.Name),
				Healthy:        checkServiceHealth(entry.Port, entry.HealthPath),
				CreatedAt:      entry.CreatedAt,
				UpdatedAt:      entry.UpdatedAt,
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
		if _, refAppName := h.extractAppFromReferer(r); refAppName != "" {
			targetURL := "/" + refAppName + r.URL.RequestURI()
			http.Redirect(w, r, targetURL, http.StatusTemporaryRedirect) // #nosec G710 -- target is a sanitized local route path
			return
		}
		http.NotFound(w, r)
	}
}

func isAPIRequest(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return true
	}
	if strings.Contains(strings.ToLower(r.Header.Get("Accept")), "application/json") {
		return true
	}
	if strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		return true
	}
	return false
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

func readRegularFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular file: %s", path)
	}
	return os.ReadFile(path) // #nosec G304 -- path is a README candidate under a configured LaunchDir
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
			if data, err := readRegularFile(c); err == nil && len(data) > 0 {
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

func isSafeMarkdownURL(raw string) bool {
	raw = strings.TrimSpace(html.UnescapeString(raw))
	if raw == "" {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if u.Scheme == "" {
		return true
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "mailto":
		return true
	default:
		return false
	}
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
		s = reImage.ReplaceAllStringFunc(s, func(match string) string {
			parts := reImage.FindStringSubmatch(match)
			if len(parts) != 3 || !isSafeMarkdownURL(parts[2]) {
				return match
			}
			return fmt.Sprintf(`<img src="%s" alt="%s" style="max-width:100%%;border-radius:6px;margin:0.5rem 0;" />`, parts[2], parts[1])
		})
		s = reLink.ReplaceAllStringFunc(s, func(match string) string {
			parts := reLink.FindStringSubmatch(match)
			if len(parts) != 3 || !isSafeMarkdownURL(parts[2]) {
				return match
			}
			return fmt.Sprintf(`<a href="%s" target="_blank" style="color:#818cf8;text-decoration:underline;">%s</a>`, parts[2], parts[1])
		})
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
				out.WriteString(html.EscapeString(line))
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
			_, _ = fmt.Fprintf(&out, `<h1 style="font-size:2rem;font-weight:700;margin:1.8rem 0 0.8rem;color:#f8fafc;border-bottom:1px solid #1e293b;padding-bottom:0.5rem;">%s</h1>`+"\n", formatInline(trimmed[2:]))
			continue
		}
		if strings.HasPrefix(trimmed, "## ") {
			flushList()
			_, _ = fmt.Fprintf(&out, `<h2 style="font-size:1.5rem;font-weight:600;margin:1.5rem 0 0.6rem;color:#f1f5f9;border-bottom:1px solid #1e293b;padding-bottom:0.4rem;">%s</h2>`+"\n", formatInline(trimmed[3:]))
			continue
		}
		if strings.HasPrefix(trimmed, "### ") {
			flushList()
			_, _ = fmt.Fprintf(&out, `<h3 style="font-size:1.25rem;font-weight:600;margin:1.2rem 0 0.5rem;color:#e2e8f0;">%s</h3>`+"\n", formatInline(trimmed[4:]))
			continue
		}
		if strings.HasPrefix(trimmed, "#### ") {
			flushList()
			_, _ = fmt.Fprintf(&out, `<h4 style="font-size:1.1rem;font-weight:600;margin:1rem 0 0.4rem;color:#cbd5e1;">%s</h4>`+"\n", formatInline(trimmed[5:]))
			continue
		}

		// Blockquotes
		if strings.HasPrefix(trimmed, "> ") {
			flushList()
			_, _ = fmt.Fprintf(&out, `<blockquote style="border-left:4px solid #6366f1;padding:0.5rem 1rem;margin:1rem 0;background:rgba(99,102,241,0.05);color:#94a3b8;border-radius:0 6px 6px 0;">%s</blockquote>`+"\n", formatInline(trimmed[2:]))
			continue
		}

		// Unordered list
		if strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") {
			if !inList {
				out.WriteString(`<ul style="margin:0.8rem 0;padding-left:1.5rem;color:#cbd5e1;line-height:1.7;">` + "\n")
				inList = true
			}
			_, _ = fmt.Fprintf(&out, `<li>%s</li>`+"\n", formatInline(trimmed[2:]))
			continue
		}

		// Empty line
		if trimmed == "" {
			flushList()
			continue
		}

		// Normal paragraph
		flushList()
		_, _ = fmt.Fprintf(&out, `<p style="line-height:1.7;margin:0.8rem 0;color:#cbd5e1;">%s</p>`+"\n", formatInline(trimmed))
	}

	flushList()
	if inCode {
		out.WriteString("</code></pre>\n")
	}

	return template.HTML(out.String()) // #nosec G203 -- Markdown renderer escapes user text, escapes Mermaid text, and validates link/image schemes
}

type RepoMetadata struct {
	Kind         string // "interactive_demo", "working_software", "mcp", "readme_only", "none"
	KindLabel    string // UI friendly label
	FirstCommit  int64  // Unix timestamp (0 if no git repo)
	LastCommit   int64  // Unix timestamp (0 if no git repo)
	MeanCommit   int64  // Unix timestamp (0 if no git repo)
	FirstDateStr string // YYYY-MM-DD
	LastDateStr  string // YYYY-MM-DD
	MeanDateStr  string // YYYY-MM-DD
	CommitCount  int
}

func resolveRepoDir(baseSrc, name string) string {
	if baseSrc == "" || name == "" {
		return ""
	}
	direct := filepath.Join(baseSrc, name)
	if fi, err := os.Stat(direct); err == nil && fi.IsDir() {
		return direct
	}
	entries, err := os.ReadDir(baseSrc)
	if err != nil {
		return ""
	}
	for _, d := range entries {
		if d.IsDir() && !strings.HasPrefix(d.Name(), ".") {
			nested := filepath.Join(baseSrc, d.Name(), name)
			if fi, err := os.Stat(nested); err == nil && fi.IsDir() {
				return nested
			}
		}
	}
	return ""
}

func inspectRepoMetadata(dir string, entry RouteEntry) RepoMetadata {
	if dir == "" && entry.Name != "" {
		if homeDir, err := os.UserHomeDir(); err == nil {
			if found := resolveRepoDir(filepath.Join(homeDir, "src"), entry.Name); found != "" {
				dir = found
			}
		}
	}

	meta := RepoMetadata{
		Kind:      "none",
		KindLabel: "None",
	}

	if dir == "" {
		return meta
	}

	files, err := os.ReadDir(dir)
	hasFiles := err == nil && len(files) > 0
	hasReadme := false
	hasHTML := false
	hasMCPKeywords := false
	hasCode := false

	descLower := strings.ToLower(entry.Description)
	nameLower := strings.ToLower(entry.Name)
	if strings.Contains(descLower, "mcp") || strings.Contains(nameLower, "mcp") {
		hasMCPKeywords = true
	}

	if hasFiles {
		for _, f := range files {
			fname := strings.ToLower(f.Name())
			if strings.HasPrefix(fname, "readme") {
				hasReadme = true
			}
			if strings.HasSuffix(fname, ".html") || fname == "public" || fname == "website" || fname == "gallery" || fname == "demo" {
				hasHTML = true
			}
			if fname == "package.json" || fname == "pyproject.toml" || fname == "requirements.txt" || fname == "cargo.toml" || fname == "go.mod" || fname == "dockerfile" || strings.Contains(fname, "compose") {
				hasCode = true
			}
			if !f.IsDir() && (strings.HasSuffix(fname, ".mjs") || strings.HasSuffix(fname, ".py") || strings.HasSuffix(fname, ".js") || strings.HasSuffix(fname, ".go")) {
				if content, err := os.ReadFile(filepath.Join(dir, f.Name())); err == nil { // #nosec G304 -- file name comes from os.ReadDir under the configured LaunchDir
					if strings.Contains(string(content), "modelcontextprotocol") || strings.Contains(string(content), "fastmcp") {
						hasMCPKeywords = true
					}
				}
			}
		}
	}

	// Classify Kind
	if hasHTML || (!entry.NoFrontend && entry.LaunchCmd != "") {
		meta.Kind = "interactive_demo"
		meta.KindLabel = "Interactive Demo"
	} else if hasMCPKeywords {
		meta.Kind = "mcp"
		meta.KindLabel = "MCP Server"
	} else if entry.NoFrontend && hasReadme {
		meta.Kind = "readme_only"
		meta.KindLabel = "README Only"
	} else if hasCode || entry.LaunchCmd != "" {
		meta.Kind = "working_software"
		meta.KindLabel = "Working Software"
	} else if hasReadme {
		meta.Kind = "readme_only"
		meta.KindLabel = "README Only"
	} else {
		meta.Kind = "none"
		meta.KindLabel = "None"
	}

	// Git commit inspection
	cmdCheck := exec.Command("git", "-C", dir, "rev-parse", "--git-dir") // #nosec G204 -- dir comes from trusted route metadata
	if err := cmdCheck.Run(); err == nil {
		cmd := exec.Command("git", "-C", dir, "log", "--format=%at") // #nosec G204 -- dir comes from trusted route metadata
		if out, err := cmd.Output(); err == nil && len(out) > 0 {
			lines := strings.Split(strings.TrimSpace(string(out)), "\n")
			var timestamps []int64
			for _, line := range lines {
				line = strings.TrimSpace(line)
				if line == "" {
					continue
				}
				if ts, err := strconv.ParseInt(line, 10, 64); err == nil && ts > 0 {
					timestamps = append(timestamps, ts)
				}
			}

			if len(timestamps) > 0 {
				meta.CommitCount = len(timestamps)
				first := timestamps[0]
				last := timestamps[0]
				var sum int64 = 0
				for _, ts := range timestamps {
					if ts < first {
						first = ts
					}
					if ts > last {
						last = ts
					}
					sum += ts
				}
				mean := sum / int64(len(timestamps))

				meta.FirstCommit = first
				meta.LastCommit = last
				meta.MeanCommit = mean

				meta.FirstDateStr = time.Unix(first, 0).Format("2006-01-02")
				meta.LastDateStr = time.Unix(last, 0).Format("2006-01-02")
				meta.MeanDateStr = time.Unix(mean, 0).Format("2006-01-02")
			}
		}
	}

	return meta
}

type DashboardItem struct {
	Name         string
	Port         int
	Description  string
	URL          string
	DirectURL    string
	Healthy      bool
	HasLauncher  bool
	NoFrontend   bool
	UpdatedAt    string
	LaunchCmd    string
	StopCmd      string
	LaunchDir    string
	Kind         string
	KindLabel    string
	FirstCommit  int64
	LastCommit   int64
	MeanCommit   int64
	FirstDateStr string
	LastDateStr  string
	MeanDateStr  string
	CommitCount  int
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
			meta := inspectRepoMetadata(e.LaunchDir, e)

			// Universal origin-relative URL:
			// Works identically whether accessed via http://localhost:8000,
			// http://100.123.16.82:8000, https://p51.tailf00278.ts.net, or any custom proxy/LAN IP.
			itemURL := "/" + e.Name

			item := DashboardItem{
				Name:         e.Name,
				Port:         e.Port,
				Description:  e.Description,
				URL:          itemURL,
				DirectURL:    fmt.Sprintf("http://127.0.0.1:%d", e.Port),
				Healthy:      healthy,
				HasLauncher:  e.LaunchCmd != "",
				NoFrontend:   e.NoFrontend,
				UpdatedAt:    e.UpdatedAt.Format("2006-01-02 15:04"),
				LaunchCmd:    e.LaunchCmd,
				StopCmd:      e.StopCmd,
				LaunchDir:    e.LaunchDir,
				Kind:         meta.Kind,
				KindLabel:    meta.KindLabel,
				FirstCommit:  meta.FirstCommit,
				LastCommit:   meta.LastCommit,
				MeanCommit:   meta.MeanCommit,
				FirstDateStr: meta.FirstDateStr,
				LastDateStr:  meta.LastDateStr,
				MeanDateStr:  meta.MeanDateStr,
				CommitCount:  meta.CommitCount,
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
      max-width: 1200px;
      margin: 0 auto;
    }
    header {
      display: flex;
      justify-content: space-between;
      align-items: center;
      margin-bottom: 1.5rem;
      padding-bottom: 1rem;
      border-bottom: 1px solid var(--border);
      flex-wrap: wrap;
      gap: 1rem;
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
    .view-controls {
      display: flex;
      align-items: center;
      gap: 1rem;
    }
    .view-toggle {
      display: flex;
      background: #060911;
      border: 1px solid var(--border);
      border-radius: 6px;
      padding: 2px;
    }
    .view-btn {
      background: transparent;
      border: none;
      color: var(--muted);
      padding: 6px 12px;
      font-size: 0.85rem;
      border-radius: 4px;
      cursor: pointer;
      font-weight: 500;
    }
    .view-btn.active {
      background: var(--primary);
      color: #fff;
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
    .kind-pill {
      font-size: 0.7rem;
      padding: 0.15rem 0.5rem;
      border-radius: 4px;
      font-weight: 600;
      display: inline-flex;
      align-items: center;
    }
    .kind-interactive_demo { background: rgba(16, 185, 129, 0.2); color: #34d399; border: 1px solid rgba(16, 185, 129, 0.4); }
    .kind-working_software { background: rgba(56, 189, 248, 0.2); color: #38bdf8; border: 1px solid rgba(56, 189, 248, 0.4); }
    .kind-mcp { background: rgba(245, 158, 11, 0.2); color: #fbbf24; border: 1px solid rgba(245, 158, 11, 0.4); }
    .kind-readme_only { background: rgba(147, 51, 234, 0.2); color: #c084fc; border: 1px solid rgba(147, 51, 234, 0.4); }
    .kind-none { background: rgba(148, 163, 184, 0.15); color: #94a3b8; border: 1px solid rgba(148, 163, 184, 0.3); }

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

    /* Table view */
    .table-container {
      background: var(--card-bg);
      border: 1px solid var(--border);
      border-radius: var(--radius);
      overflow-x: auto;
      margin-bottom: 2rem;
      display: none;
    }
    table {
      width: 100%;
      border-collapse: collapse;
      font-size: 0.85rem;
      text-align: left;
    }
    th {
      background: #0a0f1c;
      color: var(--text);
      font-weight: 600;
      padding: 0.75rem 1rem;
      border-bottom: 1px solid var(--border);
      cursor: pointer;
      user-select: none;
      white-space: nowrap;
    }
    th:hover {
      background: #111a2e;
      color: var(--primary);
    }
    th .sort-arrow {
      font-size: 0.75rem;
      margin-left: 4px;
      color: var(--muted);
    }
    td {
      padding: 0.75rem 1rem;
      border-bottom: 1px solid rgba(255, 255, 255, 0.05);
      vertical-align: middle;
      color: var(--text);
    }
    tr:hover td {
      background: rgba(99, 102, 241, 0.04);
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
    <div class="view-controls">
      <span style="font-size: 0.85rem; color: var(--muted);">{{.TotalCount}} service(s)</span>
      <div class="view-toggle">
        <button class="view-btn active" id="btnGrid" onclick="switchView('grid')">Tiles</button>
        <button class="view-btn" id="btnTable" onclick="switchView('table')">List Table</button>
      </div>
    </div>
  </header>

  {{if .Services}}
  <!-- Tile Grid View -->
  <div class="service-grid" id="gridView">
    {{range .Services}}
    <div class="service-card">
      <div class="card-header">
        <a href="{{.URL}}" class="service-name" target="_blank">{{.Name}}</a>
        <div style="display: flex; align-items: center; gap: 6px;">
          <span class="kind-pill kind-{{.Kind}}">{{.KindLabel}}</span>
          <span class="status-dot {{if .Healthy}}status-healthy{{else}}status-down{{end}}" title="{{if .Healthy}}Online (Healthy){{else}}Offline / Unreachable{{end}}"></span>
        </div>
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

  <!-- List Table View -->
  <div class="table-container" id="tableView">
    <table id="servicesTable">
      <thead>
        <tr>
          <th data-sort="name">Service <span class="sort-arrow">↕</span></th>
          <th data-sort="status">Status <span class="sort-arrow">↕</span></th>
          <th data-sort="kind">Category / Type <span class="sort-arrow">↕</span></th>
          <th data-sort="port">Port <span class="sort-arrow">↕</span></th>
          <th data-sort="first_commit">First Commit <span class="sort-arrow">↕</span></th>
          <th data-sort="mean_commit" title="Commit Volume Weighted Average">Mean Commit <span class="sort-arrow">↕</span></th>
          <th data-sort="last_commit">Last Commit <span class="sort-arrow">↕</span></th>
          <th>Description</th>
          <th style="text-align: right;">Actions</th>
        </tr>
      </thead>
      <tbody>
        {{range .Services}}
        <tr data-name="{{.Name}}"
            data-status="{{if .Healthy}}1{{else}}0{{end}}"
            data-kind="{{.Kind}}"
            data-port="{{.Port}}"
            data-first_commit="{{.FirstCommit}}"
            data-mean_commit="{{.MeanCommit}}"
            data-last_commit="{{.LastCommit}}">
          <td>
            <a href="{{.URL}}" style="font-weight: 600; color: #fff; text-decoration: none;" target="_blank">{{.Name}}</a>
          </td>
          <td>
            <span style="display: inline-flex; align-items: center; gap: 6px;">
              <span class="status-dot {{if .Healthy}}status-healthy{{else}}status-down{{end}}"></span>
              <span style="font-size: 0.8rem; color: {{if .Healthy}}#10b981{{else}}#ef4444{{end}};">
                {{if .Healthy}}Online{{else}}Offline{{end}}
              </span>
            </span>
          </td>
          <td>
            <span class="kind-pill kind-{{.Kind}}">{{.KindLabel}}</span>
          </td>
          <td>
            <span class="port-tag">127.0.0.1:{{.Port}}</span>
          </td>
          <td style="font-family: monospace; font-size: 0.8rem; color: var(--muted);">
            {{if .FirstDateStr}}{{.FirstDateStr}}{{else}}—{{end}}
          </td>
          <td style="font-family: monospace; font-size: 0.8rem; color: #818cf8;">
            {{if .MeanDateStr}}{{.MeanDateStr}}{{else}}—{{end}}
          </td>
          <td style="font-family: monospace; font-size: 0.8rem; color: var(--muted);">
            {{if .LastDateStr}}{{.LastDateStr}}{{else}}—{{end}}
          </td>
          <td style="color: var(--muted); max-width: 280px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;">
            {{if .Description}}{{.Description}}{{else}}—{{end}}
          </td>
          <td style="text-align: right;">
            <div class="btn-group" style="justify-content: flex-end;">
              {{if .Healthy}}
                <a href="{{.URL}}" class="btn btn-open" target="_blank">{{if .NoFrontend}}Docs ↗{{else}}Open ↗{{end}}</a>
                {{if .HasLauncher}}<button class="btn btn-stop" onclick="stopService('{{.Name}}', this)">Stop</button>{{end}}
              {{else}}
                {{if .HasLauncher}}<button class="btn btn-launch" onclick="launchService('{{.Name}}', this)">▶ Launch</button>{{end}}
                <a href="{{.URL}}" class="btn btn-open-dim" target="_blank">{{if .NoFrontend}}Docs ↗{{else}}Open ↗{{end}}</a>
              {{end}}
            </div>
          </td>
        </tr>
        {{end}}
      </tbody>
    </table>
  </div>
  {{else}}
  <div class="empty-state">
    <p>No services registered yet.</p>
  </div>
  {{end}}

  <div class="instructions">
    <strong>Agent Instructions:</strong><br>
    To allocate a port: <code>PORT=$(devproxy alloc &lt;app-name&gt; --launch "...")</code><br>
    Then bind your app to <code>127.0.0.1:$PORT</code>. It will automatically route at <code>http://localhost:{{.ListenPort}}/&lt;app-name&gt;/</code>.
  </div>

  <script>
    function switchView(mode) {
      const grid = document.getElementById('gridView');
      const table = document.getElementById('tableView');
      const btnGrid = document.getElementById('btnGrid');
      const btnTable = document.getElementById('btnTable');

      if (mode === 'table') {
        grid.style.display = 'none';
        table.style.display = 'block';
        btnGrid.classList.remove('active');
        btnTable.classList.add('active');
        localStorage.setItem('devproxy_view', 'table');
      } else {
        grid.style.display = 'grid';
        table.style.display = 'none';
        btnGrid.classList.add('active');
        btnTable.classList.remove('active');
        localStorage.setItem('devproxy_view', 'grid');
      }
    }

    // Restore saved view preference
    if (localStorage.getItem('devproxy_view') === 'table') {
      switchView('table');
    }

    // Table sorting logic
    let currentSort = { col: null, asc: true };
    document.querySelectorAll('#servicesTable th[data-sort]').forEach(th => {
      th.addEventListener('click', () => {
        const col = th.getAttribute('data-sort');
        if (currentSort.col === col) {
          currentSort.asc = !currentSort.asc;
        } else {
          currentSort.col = col;
          currentSort.asc = true;
        }
        sortTable(col, currentSort.asc);
        updateSortArrows(th, currentSort.asc);
      });
    });

    function sortTable(column, asc) {
      const tbody = document.querySelector('#servicesTable tbody');
      const rows = Array.from(tbody.querySelectorAll('tr'));

      rows.sort((a, b) => {
        let valA = a.getAttribute('data-' + column) || '';
        let valB = b.getAttribute('data-' + column) || '';

        // Numeric comparison for ports and timestamps
        if (['port', 'first_commit', 'mean_commit', 'last_commit', 'status'].includes(column)) {
          const numA = parseInt(valA, 10) || 0;
          const numB = parseInt(valB, 10) || 0;
          return asc ? numA - numB : numB - numA;
        }

        // Categorical sort ranking for kind
        if (column === 'kind') {
          const rank = { 'interactive_demo': 1, 'working_software': 2, 'mcp': 3, 'readme_only': 4, 'none': 5 };
          const rA = rank[valA] || 9;
          const rB = rank[valB] || 9;
          return asc ? rA - rB : rB - rA;
        }

        return asc ? valA.localeCompare(valB) : valB.localeCompare(valA);
      });

      rows.forEach(r => tbody.appendChild(r));
    }

    function updateSortArrows(activeTh, asc) {
      document.querySelectorAll('#servicesTable th .sort-arrow').forEach(span => {
        span.textContent = '↕';
      });
      const arrow = activeTh.querySelector('.sort-arrow');
      if (arrow) {
        arrow.textContent = asc ? '↑' : '↓';
      }
    }

    async function launchService(name, btn) {
      btn.disabled = true;
      btn.innerText = "Launching...";
      try {
        const res = await fetch('/api/routes/' + encodeURIComponent(name) + '/launch', { method: 'POST', headers: { 'Content-Type': 'application/json' } });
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
        const res = await fetch('/api/routes/' + encodeURIComponent(name) + '/stop', { method: 'POST', headers: { 'Content-Type': 'application/json' } });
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
