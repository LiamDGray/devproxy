package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestDashboardRender(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")
	reg, err := NewRegistry(configPath)
	if err != nil {
		t.Fatalf("failed to create registry: %v", err)
	}

	mustRegister(t, reg, "perchance", 18080, "Perchance Studio", "/health")
	mustRegister(t, reg, "autolith", 18001, "Autolith Bridge", "/docs")

	handler := NewProxyHandler(reg, 8000)

	req := httptest.NewRequest("GET", "http://localhost:8000/", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200, got %d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	bodyStr := string(body)

	if !strings.Contains(bodyStr, "Perchance Studio") {
		t.Errorf("dashboard missing 'Perchance Studio'")
	}
	// Universal origin-relative link
	if !strings.Contains(bodyStr, `href="/perchance"`) {
		t.Errorf("dashboard missing universal relative link /perchance")
	}
	if !strings.Contains(bodyStr, "Autolith Bridge") {
		t.Errorf("dashboard missing 'Autolith Bridge'")
	}
}

func TestDashboardAdaptiveURLsForTailscaleAndIP(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")
	reg := mustNewRegistry(t, configPath)
	mustRegister(t, reg, "mychat", 18050, "Chat Service", "/health")

	handler := NewProxyHandler(reg, 8000)
	handler.SetAllowedHosts([]string{"100.123.16.82", "p51.tailf00278.ts.net"})

	// Case 1: Accessed via IP (e.g. phone at http://100.123.16.82:8000/)
	reqIP := httptest.NewRequest("GET", "http://100.123.16.82:8000/", nil)
	wIP := httptest.NewRecorder()
	handler.ServeHTTP(wIP, reqIP)
	bodyIP, _ := io.ReadAll(wIP.Result().Body)
	bodyIPStr := string(bodyIP)

	if !strings.Contains(bodyIPStr, `href="/mychat"`) {
		t.Errorf("dashboard accessed via IP should provide origin-relative /mychat link, got: %s", bodyIPStr)
	}
	if strings.Contains(bodyIPStr, "http://mychat.localhost") {
		t.Errorf("dashboard accessed via IP should not output unresolvable *.localhost links")
	}

	// Case 2: Accessed via MagicDNS over Tailscale Serve (e.g. https://p51.tailf00278.ts.net/)
	reqTS := httptest.NewRequest("GET", "https://p51.tailf00278.ts.net/", nil)
	wTS := httptest.NewRecorder()
	handler.ServeHTTP(wTS, reqTS)
	bodyTS, _ := io.ReadAll(wTS.Result().Body)
	bodyTSStr := string(bodyTS)

	if !strings.Contains(bodyTSStr, `href="/mychat"`) {
		t.Errorf("dashboard accessed via MagicDNS should provide origin-relative /mychat link, got: %s", bodyTSStr)
	}
}

func TestTopLevelFolderReverseProxy(t *testing.T) {
	// 1. Upstream backend
	upstreamReceivedPath := ""
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamReceivedPath = r.URL.Path
		w.Header().Set("X-Custom-Header", "proxy-test")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("Upstream response OK"))
	}))
	defer upstream.Close()

	// Extract port from upstream.URL
	var upstreamPort int
	_, err := fmt.Sscanf(upstream.URL, "http://127.0.0.1:%d", &upstreamPort)
	if err != nil {
		t.Fatalf("failed to parse upstream port: %v", err)
	}

	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")
	reg := mustNewRegistry(t, configPath)
	mustRegister(t, reg, "my-service", upstreamPort, "My Service", "/health")

	handler := NewProxyHandler(reg, 8000)

	// 2. Request targeting top-level folder: http://localhost:8000/my-service/api/v1/resource
	req := httptest.NewRequest("GET", "http://localhost:8000/my-service/api/v1/resource", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200, got %d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "Upstream response OK" {
		t.Errorf("unexpected body: %s", string(body))
	}
	if resp.Header.Get("X-Custom-Header") != "proxy-test" {
		t.Errorf("missing forwarded header")
	}
	if upstreamReceivedPath != "/api/v1/resource" {
		t.Errorf("upstream received wrong path: %s", upstreamReceivedPath)
	}
}

func TestSubdomainRedirectsToTopLevelFolder(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")
	reg := mustNewRegistry(t, configPath)
	mustRegister(t, reg, "my-service", 18001, "My Service", "/health")

	handler := NewProxyHandler(reg, 8000)

	req := httptest.NewRequest("GET", "http://my-service.localhost:8000/api/v1/resource?foo=bar", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusMovedPermanently && resp.StatusCode != http.StatusPermanentRedirect {
		t.Fatalf("expected redirect (301 or 308), got %d", resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	expectedLoc := "http://localhost:8000/my-service/api/v1/resource?foo=bar"
	if loc != expectedLoc {
		t.Fatalf("expected redirect to %s, got %s", expectedLoc, loc)
	}
}

func TestTailscaleAndHostPrefixRouting(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("Upstream Tailscale OK"))
	}))
	defer upstream.Close()

	var upstreamPort int
	_, _ = fmt.Sscanf(upstream.URL, "http://127.0.0.1:%d", &upstreamPort)

	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")
	reg := mustNewRegistry(t, configPath)
	mustRegister(t, reg, "chat", upstreamPort, "Chat App", "/health")

	handler := NewProxyHandler(reg, 8000)
	handler.SetAllowedHosts([]string{"100.123.16.82", "p51.tailf00278.ts.net"})

	// 1. Test folder routing via IP: e.g. http://100.123.16.82:8000/chat/message
	req1 := httptest.NewRequest("GET", "http://100.123.16.82:8000/chat/message", nil)
	w1 := httptest.NewRecorder()
	handler.ServeHTTP(w1, req1)
	if w1.Result().StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for 100.123.16.82:8000/chat/message, got %d", w1.Result().StatusCode)
	}
	body1, _ := io.ReadAll(w1.Result().Body)
	if string(body1) != "Upstream Tailscale OK" {
		t.Fatalf("expected upstream response, got: %s", string(body1))
	}

	// 2. Test folder routing when accessing via MagicDNS node:
	// e.g. http://p51.tailf00278.ts.net/chat/message
	req2 := httptest.NewRequest("GET", "http://p51.tailf00278.ts.net/chat/message", nil)
	w2 := httptest.NewRecorder()
	handler.ServeHTTP(w2, req2)
	if w2.Result().StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for /chat/ on MagicDNS root, got %d", w2.Result().StatusCode)
	}
	body2, _ := io.ReadAll(w2.Result().Body)
	if string(body2) != "Upstream Tailscale OK" {
		t.Fatalf("expected upstream response, got: %s", string(body2))
	}
}

func TestPathPrefixRedirectRewriting(t *testing.T) {
	// Simulate an upstream service (like Perchance) that redirects / -> /gallery
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "" {
			http.Redirect(w, r, "/gallery", http.StatusTemporaryRedirect)
			return
		}
		if r.URL.Path == "/gallery" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Perchance Studio Gallery View"))
			return
		}
		http.NotFound(w, r)
	}))
	defer upstream.Close()

	var upstreamPort int
	_, _ = fmt.Sscanf(upstream.URL, "http://127.0.0.1:%d", &upstreamPort)

	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")
	reg := mustNewRegistry(t, configPath)
	mustRegister(t, reg, "perchance", upstreamPort, "Perchance Studio", "/health")

	handler := NewProxyHandler(reg, 8000)

	// Access via path-prefix: http://localhost:8000/perchance
	req := httptest.NewRequest("GET", "http://localhost:8000/perchance", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	resp := w.Result()
	loc := resp.Header.Get("Location")
	// The Location header MUST be rewritten from "/gallery" to "/perchance/gallery"
	if loc != "/perchance/gallery" {
		t.Fatalf("expected redirected Location to be '/perchance/gallery', got '%s'", loc)
	}
}

func TestResolveRepoDirDepth2Fallback(t *testing.T) {
	tmpDir := t.TempDir()

	// Direct child
	directApp := filepath.Join(tmpDir, "direct-app")
	mustMkdirAll(t, directApp)

	// Nested depth-2 child under category
	catDir := filepath.Join(tmpDir, "mcp")
	nestedApp := filepath.Join(catDir, "nested-mcp")
	mustMkdirAll(t, nestedApp)

	// Hidden dir (should be ignored)
	hiddenCat := filepath.Join(tmpDir, ".hidden")
	hiddenApp := filepath.Join(hiddenCat, "hidden-app")
	mustMkdirAll(t, hiddenApp)

	if got := resolveRepoDir(tmpDir, "direct-app"); got != directApp {
		t.Errorf("expected direct app %q, got %q", directApp, got)
	}

	if got := resolveRepoDir(tmpDir, "nested-mcp"); got != nestedApp {
		t.Errorf("expected nested app %q, got %q", nestedApp, got)
	}

	if got := resolveRepoDir(tmpDir, "hidden-app"); got != "" {
		t.Errorf("expected empty string for hidden category, got %q", got)
	}

	if got := resolveRepoDir(tmpDir, "nonexistent"); got != "" {
		t.Errorf("expected empty string for nonexistent, got %q", got)
	}
}

func TestRefererFallbackForUnprefixedAssets(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")
	reg := mustNewRegistry(t, configPath)
	mustRegister(t, reg, "liamdgray", 18000, "Liam Site", "/health")

	handler := NewProxyHandler(reg, 8000)

	// 1. CSS asset requested at root with Referer pointing to liamdgray
	reqCSS := httptest.NewRequest("GET", "http://dev.localhost:8000/css/style.css", nil)
	reqCSS.Header.Set("Referer", "http://dev.localhost:8000/liamdgray/")
	wCSS := httptest.NewRecorder()
	handler.ServeHTTP(wCSS, reqCSS)

	respCSS := wCSS.Result()
	if respCSS.StatusCode != http.StatusTemporaryRedirect && respCSS.StatusCode != http.StatusFound {
		t.Fatalf("expected redirect for un-prefixed CSS with Referer, got %d", respCSS.StatusCode)
	}
	locCSS := respCSS.Header.Get("Location")
	if locCSS != "/liamdgray/css/style.css" {
		t.Fatalf("expected Location '/liamdgray/css/style.css', got '%s'", locCSS)
	}

	// 2. JS asset requested at root with Referer pointing to liamdgray (no trailing slash)
	reqJS := httptest.NewRequest("GET", "http://dev.localhost:8000/js/main.js", nil)
	reqJS.Header.Set("Referer", "http://dev.localhost:8000/liamdgray")
	wJS := httptest.NewRecorder()
	handler.ServeHTTP(wJS, reqJS)

	respJS := wJS.Result()
	if respJS.StatusCode != http.StatusTemporaryRedirect && respJS.StatusCode != http.StatusFound {
		t.Fatalf("expected redirect for un-prefixed JS with Referer, got %d", respJS.StatusCode)
	}
	locJS := respJS.Header.Get("Location")
	if locJS != "/liamdgray/js/main.js" {
		t.Fatalf("expected Location '/liamdgray/js/main.js', got '%s'", locJS)
	}
}

func TestLiamdgrayAssetResolution(t *testing.T) {
	// Upstream serving liamdgray.com static assets
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/", "/index.html":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`<!DOCTYPE html><html><head><link rel="stylesheet" href="css/style.css"></head><body><h1>Liam</h1><script src="js/main.js"></script></body></html>`))
		case "/css/style.css":
			w.Header().Set("Content-Type", "text/css")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`body { background: #000; }`))
		case "/js/main.js":
			w.Header().Set("Content-Type", "application/javascript")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`console.log("ready");`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	var upstreamPort int
	_, _ = fmt.Sscanf(upstream.URL, "http://127.0.0.1:%d", &upstreamPort)

	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")
	reg := mustNewRegistry(t, configPath)
	mustRegister(t, reg, "liamdgray", upstreamPort, "Liam Site", "/health")

	handler := NewProxyHandler(reg, 8000)

	// 1. Browser visits http://dev.localhost:8000/liamdgray (no trailing slash)
	reqPage := httptest.NewRequest("GET", "http://dev.localhost:8000/liamdgray", nil)
	wPage := httptest.NewRecorder()
	handler.ServeHTTP(wPage, reqPage)
	if wPage.Result().StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for /liamdgray, got %d", wPage.Result().StatusCode)
	}

	// 2. Browser parses HTML and requests http://dev.localhost:8000/css/style.css with Referer
	reqCSS := httptest.NewRequest("GET", "http://dev.localhost:8000/css/style.css", nil)
	reqCSS.Header.Set("Referer", "http://dev.localhost:8000/liamdgray")
	wCSS := httptest.NewRecorder()
	handler.ServeHTTP(wCSS, reqCSS)

	respCSS := wCSS.Result()
	if respCSS.StatusCode != http.StatusTemporaryRedirect {
		t.Fatalf("expected 307 redirect for un-prefixed CSS, got %d", respCSS.StatusCode)
	}
	locCSS := respCSS.Header.Get("Location")
	if locCSS != "/liamdgray/css/style.css" {
		t.Fatalf("expected redirect to /liamdgray/css/style.css, got %s", locCSS)
	}

	// 3. Browser follows redirect to /liamdgray/css/style.css
	reqCSSRedirected := httptest.NewRequest("GET", "http://dev.localhost:8000"+locCSS, nil)
	wCSSRedirected := httptest.NewRecorder()
	handler.ServeHTTP(wCSSRedirected, reqCSSRedirected)
	if wCSSRedirected.Result().StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for redirected CSS, got %d", wCSSRedirected.Result().StatusCode)
	}
	bodyCSS, _ := io.ReadAll(wCSSRedirected.Result().Body)
	if !strings.Contains(string(bodyCSS), "background: #000;") {
		t.Errorf("expected CSS content, got %s", string(bodyCSS))
	}

	// 4. Browser requests http://dev.localhost:8000/js/main.js with Referer
	reqJS := httptest.NewRequest("GET", "http://dev.localhost:8000/js/main.js", nil)
	reqJS.Header.Set("Referer", "http://dev.localhost:8000/liamdgray")
	wJS := httptest.NewRecorder()
	handler.ServeHTTP(wJS, reqJS)

	respJS := wJS.Result()
	if respJS.StatusCode != http.StatusTemporaryRedirect {
		t.Fatalf("expected 307 redirect for un-prefixed JS, got %d", respJS.StatusCode)
	}
	locJS := respJS.Header.Get("Location")
	if locJS != "/liamdgray/js/main.js" {
		t.Fatalf("expected redirect to /liamdgray/js/main.js, got %s", locJS)
	}

	// 5. Browser follows redirect to /liamdgray/js/main.js
	reqJSRedirected := httptest.NewRequest("GET", "http://dev.localhost:8000"+locJS, nil)
	wJSRedirected := httptest.NewRecorder()
	handler.ServeHTTP(wJSRedirected, reqJSRedirected)
	if wJSRedirected.Result().StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for redirected JS, got %d", wJSRedirected.Result().StatusCode)
	}
	bodyJS, _ := io.ReadAll(wJSRedirected.Result().Body)
	if !strings.Contains(string(bodyJS), "console.log") {
		t.Errorf("expected JS content, got %s", string(bodyJS))
	}
}

func TestServiceNotFound(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")
	reg := mustNewRegistry(t, configPath)

	handler := NewProxyHandler(reg, 8000)

	req := httptest.NewRequest("GET", "http://localhost:8000/nonexistent", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	bodyStr := string(body)
	if !strings.Contains(bodyStr, "nonexistent") {
		t.Errorf("expected 404 body to mention 'nonexistent'")
	}
	if strings.Contains(bodyStr, "nonexistent.localhost") {
		t.Errorf("expected 404 body not to reference subdomains like nonexistent.localhost")
	}
}

func TestAPIAllocEndpoint(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")
	reg := mustNewRegistry(t, configPath)

	handler := NewProxyHandler(reg, 8000)

	payload := []byte(`{"name": "dynamic-app", "description": "Created via API"}`)
	req := httptest.NewRequest("POST", "http://localhost:8000/api/alloc", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from /api/alloc, got %d", resp.StatusCode)
	}

	var res struct {
		Name string `json:"name"`
		Port int    `json:"port"`
		URL  string `json:"url"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if res.Name != "dynamic-app" {
		t.Errorf("expected name 'dynamic-app', got '%s'", res.Name)
	}
	if res.Port < 18000 || res.Port > 18999 {
		t.Errorf("expected port in 18000-18999, got %d", res.Port)
	}
	if res.URL != "http://localhost:8000/dynamic-app" {
		t.Errorf("expected url 'http://localhost:8000/dynamic-app', got '%s'", res.URL)
	}
}

func TestAPILaunchAndStop(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows launcher shell runtime is tracked in issue #13")
	}
	requireTool(t, "bash")
	reg, err := NewRegistry(filepath.Join(t.TempDir(), "routes.json"))
	if err != nil {
		t.Fatal(err)
	}

	testPort := getFreeTestPort(t)
	ready := newReadyListener(t)
	err = reg.Upsert(RouteEntry{
		Name:       "api-controlled-app",
		Port:       testPort,
		HealthPath: "/",
		LaunchCmd:  testHTTPServerCommand(t, testPort, ready.Addr().(*net.TCPAddr).Port),
	})
	if err != nil {
		t.Fatal(err)
	}

	handler := NewProxyHandler(reg, 8000)
	t.Cleanup(func() { _ = handler.launcher.Stop("api-controlled-app") })

	reqLaunch := httptest.NewRequest("POST", "http://localhost:8000/api/routes/api-controlled-app/launch", nil)
	reqLaunch.Header.Set("Content-Type", "application/json")
	wLaunch := httptest.NewRecorder()
	handler.ServeHTTP(wLaunch, reqLaunch)

	if wLaunch.Result().StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from launch, got %d", wLaunch.Result().StatusCode)
	}
	waitForHelperReady(t, ready)
	if !checkServiceHealth(testPort, "/") {
		t.Fatalf("service did not become healthy after API launch")
	}

	reqStop := httptest.NewRequest("POST", "http://localhost:8000/api/routes/api-controlled-app/stop", nil)
	reqStop.Header.Set("Content-Type", "application/json")
	wStop := httptest.NewRecorder()
	handler.ServeHTTP(wStop, reqStop)

	if wStop.Result().StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from stop, got %d", wStop.Result().StatusCode)
	}
	if checkServiceHealth(testPort, "/") {
		t.Errorf("service is still healthy after API stop")
	}
}

func TestOnDemandLaunchSplash(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows launcher shell runtime is tracked in issue #13")
	}
	requireTool(t, "bash")
	reg, err := NewRegistry(filepath.Join(t.TempDir(), "routes.json"))
	if err != nil {
		t.Fatal(err)
	}

	testPort := getFreeTestPort(t)
	ready := newReadyListener(t)
	err = reg.Upsert(RouteEntry{
		Name:        "ondemand-app",
		Port:        testPort,
		Description: "Auto waking app",
		HealthPath:  "/",
		LaunchCmd:   testHTTPServerCommand(t, testPort, ready.Addr().(*net.TCPAddr).Port),
	})
	if err != nil {
		t.Fatal(err)
	}

	handler := NewProxyHandler(reg, 8000)
	t.Cleanup(func() { _ = handler.launcher.Stop("ondemand-app") })

	req := httptest.NewRequest("GET", "http://localhost:8000/ondemand-app", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	resp := w.Result()
	body, _ := io.ReadAll(resp.Body)
	bodyStr := string(body)

	if !strings.Contains(bodyStr, "Starting ondemand-app") {
		t.Errorf("expected splash screen to contain 'Starting ondemand-app', got: %s", bodyStr)
	}

	waitForHelperReady(t, ready)
	if !checkServiceHealth(testPort, "/") {
		t.Fatalf("on-demand service failed to start on port %d", testPort)
	}

	if err := handler.launcher.Stop("ondemand-app"); err != nil {
		t.Errorf("failed to stop on-demand service: %v", err)
	}
}

func TestNoFrontendServiceRendersReadme(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")
	reg, err := NewRegistry(configPath)
	if err != nil {
		t.Fatalf("failed to create registry: %v", err)
	}

	appDir := filepath.Join(tmpDir, "procore-app")
	mustMkdirAll(t, appDir)
	readmeContent := "# Procore Construction MCP Server\n\nFastMCP server for Claude Desktop.\n\n## Tools\n- `list_projects`\n- `list_rfis`\n"
	mustWriteFile(t, filepath.Join(appDir, "README.md"), []byte(readmeContent), 0644)

	testPort := getFreeTestPort(t)

	mustUpsert(t, reg, RouteEntry{
		Name:        "procore",
		Port:        testPort,
		Description: "Procore MCP Server",
		LaunchDir:   appDir,
		NoFrontend:  true,
	})

	handler := NewProxyHandler(reg, 8000)

	// 1. Browser requesting service top-level folder with Accept: text/html
	req := httptest.NewRequest("GET", "http://localhost:8000/procore", nil)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200, got %d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	bodyStr := string(body)

	if !strings.Contains(bodyStr, "Procore Construction MCP Server") {
		t.Errorf("expected rendered HTML to contain header, got: %s", bodyStr)
	}
	if !strings.Contains(bodyStr, "FastMCP server for Claude Desktop.") {
		t.Errorf("expected rendered HTML to contain description, got: %s", bodyStr)
	}
	if !strings.Contains(bodyStr, "list_projects") {
		t.Errorf("expected rendered HTML to contain tools list, got: %s", bodyStr)
	}
}

func testRenderMarkdownWithMermaid(t *testing.T) {
	md := "# Service Architecture\n\n```mermaid\ngraph TD;\n    A-->B;\n```\n\nSome text."
	htmlOutput := string(renderMarkdownToHTML(md))

	if !strings.Contains(htmlOutput, `class="mermaid"`) {
		t.Errorf("expected HTML to contain mermaid div, got: %s", htmlOutput)
	}
	if !strings.Contains(htmlOutput, "graph TD;\n    A--&gt;B;") {
		t.Errorf("expected HTML to contain escaped mermaid code, got: %s", htmlOutput)
	}
}

func TestRenderMarkdownWithMermaid(t *testing.T) {
	testRenderMarkdownWithMermaid(t)
}

func TestDashboardContainsListViewAndSortableColumns(t *testing.T) {
	regFile := filepath.Join(t.TempDir(), "routes.json")
	reg := mustNewRegistry(t, regFile)
	mustUpsert(t, reg, RouteEntry{
		Name:        "test-app",
		Port:        18099,
		Description: "A test application",
		LaunchDir:   t.TempDir(),
	})

	handler := NewProxyHandler(reg, 8000)
	req := httptest.NewRequest("GET", "http://localhost:8000/", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	bodyStr := string(body)

	// Verify view switcher and table elements exist
	if !strings.Contains(bodyStr, `id="tableView"`) {
		t.Errorf("expected dashboard to contain tableView element")
	}
	if !strings.Contains(bodyStr, `data-sort="first_commit"`) {
		t.Errorf("expected dashboard to support sorting by first commit")
	}
	if !strings.Contains(bodyStr, `data-sort="mean_commit"`) {
		t.Errorf("expected dashboard to support sorting by mean commit")
	}
	if !strings.Contains(bodyStr, `data-sort="last_commit"`) {
		t.Errorf("expected dashboard to support sorting by last commit")
	}
	if !strings.Contains(bodyStr, `data-sort="kind"`) {
		t.Errorf("expected dashboard to support sorting by category kind")
	}
}

func TestInspectRepoMetadata(t *testing.T) {
	requireTool(t, "git")
	// 1. Empty directory (none)
	dirEmpty := t.TempDir()
	metaEmpty := inspectRepoMetadata(dirEmpty, RouteEntry{Name: "empty", LaunchDir: dirEmpty})
	if metaEmpty.Kind != "none" {
		t.Errorf("expected kind 'none', got %s", metaEmpty.Kind)
	}

	// 2. Only README.md
	dirReadme := t.TempDir()
	mustWriteFile(t, filepath.Join(dirReadme, "README.md"), []byte("# Hello"), 0644)
	metaReadme := inspectRepoMetadata(dirReadme, RouteEntry{Name: "readme-only", LaunchDir: dirReadme, NoFrontend: true})
	if metaReadme.Kind != "readme_only" {
		t.Errorf("expected kind 'readme_only', got %s", metaReadme.Kind)
	}

	// 3. MCP Server
	dirMCP := t.TempDir()
	mustWriteFile(t, filepath.Join(dirMCP, "server.mjs"), []byte("@modelcontextprotocol/sdk"), 0644)
	metaMCP := inspectRepoMetadata(dirMCP, RouteEntry{Name: "my-mcp", Description: "Test MCP", LaunchDir: dirMCP, NoFrontend: true})
	if metaMCP.Kind != "mcp" {
		t.Errorf("expected kind 'mcp', got %s", metaMCP.Kind)
	}

	// 4. Interactive demo
	dirDemo := t.TempDir()
	mustWriteFile(t, filepath.Join(dirDemo, "index.html"), []byte("<h1>Demo</h1>"), 0644)
	metaDemo := inspectRepoMetadata(dirDemo, RouteEntry{Name: "my-demo", LaunchDir: dirDemo})
	if metaDemo.Kind != "interactive_demo" {
		t.Errorf("expected kind 'interactive_demo', got %s", metaDemo.Kind)
	}

	// 5. Git repo in parent directory (subdirectory inspection)
	gitRepo := t.TempDir()
	cmdInit := exec.Command("git", "-C", gitRepo, "init")
	if err := cmdInit.Run(); err != nil {
		t.Fatalf("failed to init git repo: %v", err)
	}
	_ = exec.Command("git", "-C", gitRepo, "config", "user.email", "test@test.com").Run()
	_ = exec.Command("git", "-C", gitRepo, "config", "user.name", "Tester").Run()
	subDir := filepath.Join(gitRepo, "service")
	mustMkdirAll(t, subDir)
	mustWriteFile(t, filepath.Join(subDir, "file.txt"), []byte("content"), 0644)
	_ = exec.Command("git", "-C", gitRepo, "add", ".").Run()
	_ = exec.Command("git", "-C", gitRepo, "commit", "-m", "init").Run()

	metaSub := inspectRepoMetadata(subDir, RouteEntry{Name: "sub-service", LaunchDir: subDir})
	if metaSub.CommitCount == 0 {
		t.Errorf("expected CommitCount > 0 for subdirectory of git repo, got %d", metaSub.CommitCount)
	}

	// 6. Empty dir fallback to $HOME/src/<Name>, isolated from the real user home
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)
	srcDir := filepath.Join(homeDir, "src", "chief-agent")
	if err := os.MkdirAll(srcDir, 0755); err != nil {
		t.Fatalf("failed to create fallback repo dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "file.txt"), []byte("content"), 0644); err != nil {
		t.Fatalf("failed to write fallback repo file: %v", err)
	}
	for _, args := range [][]string{
		{"git", "-C", srcDir, "init"},
		{"git", "-C", srcDir, "config", "user.email", "test@test.com"},
		{"git", "-C", srcDir, "config", "user.name", "Tester"},
		{"git", "-C", srcDir, "add", "."},
		{"git", "-C", srcDir, "commit", "-m", "init"},
	} {
		if err := exec.Command(args[0], args[1:]...).Run(); err != nil {
			t.Fatalf("failed to prepare fallback repo (%v): %v", args, err)
		}
	}
	metaFallback := inspectRepoMetadata("", RouteEntry{Name: "chief-agent"})
	if metaFallback.CommitCount == 0 {
		t.Errorf("expected CommitCount > 0 for chief-agent fallback, got %d", metaFallback.CommitCount)
	}

	// 7. Headless server with code, launch command, and README (NoFrontend: true -> readme_only)
	dirHeadless := t.TempDir()
	mustWriteFile(t, filepath.Join(dirHeadless, "README.md"), []byte("# Headless Server\n\nDocs"), 0644)
	mustWriteFile(t, filepath.Join(dirHeadless, "requirements.txt"), []byte("fastapi\nuvicorn\n"), 0644)
	metaHeadless := inspectRepoMetadata(dirHeadless, RouteEntry{
		Name:        "headless-app",
		Description: "Headless backend service",
		LaunchDir:   dirHeadless,
		LaunchCmd:   "podman start headless-app",
		NoFrontend:  true,
	})
	if metaHeadless.Kind != "readme_only" {
		t.Errorf("expected headless service with README to have kind 'readme_only', got %s", metaHeadless.Kind)
	}
	if metaHeadless.KindLabel != "README Only" {
		t.Errorf("expected kind label 'README Only', got %s", metaHeadless.KindLabel)
	}
}

func TestForwardAuthMiddleware(t *testing.T) {
	// 1. Mock backend app
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("Hello from protected app! Path=" + r.URL.Path))
	}))
	defer backend.Close()

	var backendPort int
	backendURL, err := url.Parse(backend.URL)
	if err != nil {
		t.Fatalf("failed to parse backend URL: %v", err)
	}
	backendPort, err = strconv.Atoi(backendURL.Port())
	if err != nil {
		t.Fatalf("failed to parse backend port: %v", err)
	}

	// 2. Mock forward_auth server
	authServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.URL.Query().Get("token")
		origURI := r.Header.Get("X-Original-URI")

		if token == "valid-123" && strings.HasPrefix(origURI, "/protected") {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok"))
			return
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("forbidden by mock auth"))
	}))
	defer authServer.Close()

	// 3. Setup registry with forward_auth on route
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")
	reg, err := NewRegistry(configPath)
	if err != nil {
		t.Fatalf("failed to create registry: %v", err)
	}

	entry := RouteEntry{
		Name:        "protected",
		Port:        backendPort,
		ForwardAuth: authServer.URL + "/verify",
	}
	if err := reg.Upsert(entry); err != nil {
		t.Fatalf("failed to save entry: %v", err)
	}

	handler := NewProxyHandler(reg, 8000)

	// Test Case A: Request without token -> should be rejected with 403 Forbidden
	req := httptest.NewRequest("GET", "http://localhost:8000/protected/demo", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Errorf("expected 403 Forbidden without token, got %d", w.Code)
	}

	// Test Case B: Request with invalid token -> should be rejected with 403 Forbidden
	req = httptest.NewRequest("GET", "http://localhost:8000/protected/demo?token=wrong-token", nil)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Errorf("expected 403 Forbidden with invalid token, got %d", w.Code)
	}

	// Test Case C: Request with valid token via path prefix -> should succeed with 200 OK
	req = httptest.NewRequest("GET", "http://localhost:8000/protected/demo?token=valid-123", nil)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("expected 200 OK with valid token, got %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "Hello from protected app!") {
		t.Errorf("expected backend response, got %s", w.Body.String())
	}
}
