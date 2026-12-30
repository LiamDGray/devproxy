package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"strings"
	"testing"
)

func FuzzSanitizeName(f *testing.F) {
	for _, seed := range []string{"My App", "-_-", "", "my_app.v1", "héllo/../x"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		name := sanitizeName(raw)
		if strings.HasPrefix(name, "-") || strings.HasSuffix(name, "-") {
			t.Fatalf("sanitizeName(%q) left a leading or trailing hyphen: %q", raw, name)
		}
		for _, r := range name {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
				t.Fatalf("sanitizeName(%q) produced an unexpected rune %q", raw, r)
			}
		}
	})
}

func FuzzRenderMarkdownSafeLinks(f *testing.F) {
	for _, seed := range []string{
		"# Heading",
		"[safe](https://example.com)",
		"[bad](javascript:alert(1))",
		"![bad](data:text/html,<script>alert(1)</script>)",
		"```mermaid\n</div><img src=x onerror=alert(1)>\n```",
		"plain text with <script>alert(1)</script>",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, input string) {
		output := strings.ToLower(string(renderMarkdownToHTML(input)))
		for _, forbidden := range []string{
			`href="javascript:`,
			`src="javascript:`,
			`href="data:`,
			`src="data:`,
		} {
			if strings.Contains(output, forbidden) {
				t.Fatalf("renderMarkdownToHTML(%q) emitted %q", input, forbidden)
			}
		}
	})
}

func FuzzPrepareProxyRequest(f *testing.F) {
	f.Add("evil.example", "for=1.2.3.4")
	f.Fuzz(func(t *testing.T, hostValue, forwardedValue string) {
		in := httptest.NewRequest(http.MethodGet, "http://localhost:8000/", nil)
		in.RemoteAddr = "192.0.2.1:12345"
		in.Header.Set("X-Forwarded-For", "1.2.3.4")
		in.Header.Set("X-Forwarded-Host", hostValue)
		in.Header.Set("X-Forwarded-Port", hostValue)
		in.Header.Set("X-Forwarded-Prefix", hostValue)
		in.Header.Set("Forwarded", forwardedValue)
		in.Header.Set("X-Real-IP", hostValue)
		in.Header.Set("CF-Connecting-IP", hostValue)
		in.Header.Set("True-Client-IP", hostValue)
		out := in.Clone(context.Background())

		prepareProxyRequest(&httputil.ProxyRequest{In: in, Out: out})

		for _, header := range []string{
			"Forwarded", "X-Real-IP", "X-Forwarded-Port",
			"X-Forwarded-Prefix", "CF-Connecting-IP", "True-Client-IP",
		} {
			if out.Header.Get(header) != "" {
				t.Fatalf("untrusted header %s leaked upstream: %q", header, out.Header.Get(header))
			}
		}
		if got := out.Header.Get("X-Forwarded-For"); got != "192.0.2.1" {
			t.Fatalf("X-Forwarded-For = %q, want peer IP 192.0.2.1", got)
		}
		if got := out.Header.Get("X-Forwarded-Host"); got != "localhost:8000" {
			t.Fatalf("X-Forwarded-Host = %q, want inbound host", got)
		}
		if got := out.Header.Get("X-Forwarded-Proto"); got != "http" {
			t.Fatalf("X-Forwarded-Proto = %q, want http", got)
		}
	})
}

func FuzzDecodeJSONBody(f *testing.F) {
	f.Add([]byte(`{"name":"demo","port":18000}`))
	f.Add([]byte(""))
	f.Add(bytes.Repeat([]byte(" "), 128))
	f.Fuzz(func(t *testing.T, data []byte) {
		req := httptest.NewRequest(http.MethodPost, "http://localhost:8000/api/alloc", bytes.NewReader(data))
		rec := httptest.NewRecorder()
		var payload struct {
			Name        string `json:"name"`
			Port        int    `json:"port"`
			Description string `json:"description"`
			HealthPath  string `json:"health_path"`
		}
		_ = decodeJSONBody(rec, req, &payload)
	})
}

func FuzzValidateStateChanging(f *testing.F) {
	f.Add("http://localhost:8000", "same-origin", "application/json")
	f.Add("https://evil.example", "cross-site", "text/plain")
	f.Fuzz(func(t *testing.T, origin, fetchSite, contentType string) {
		req := httptest.NewRequest(http.MethodPost, "http://localhost:8000/api/alloc", nil)
		req.Header.Set("Origin", origin)
		req.Header.Set("Sec-Fetch-Site", fetchSite)
		req.Header.Set("Content-Type", contentType)
		rec := httptest.NewRecorder()
		_ = (&ProxyHandler{}).validateStateChanging(rec, req)
	})
}

func FuzzDecodeRouteList(f *testing.F) {
	f.Add([]byte(`[{"name":"demo","port":18000}]`))
	f.Add([]byte(`not json`))
	f.Fuzz(func(t *testing.T, data []byte) {
		routes, err := decodeRouteList(data)
		if err != nil {
			return
		}
		for name, entry := range routes {
			if name == "" || entry.Port <= 0 {
				t.Fatalf("decodeRouteList accepted invalid route %q: %+v", name, entry)
			}
		}
	})
}

func FuzzIsAllowedHost(f *testing.F) {
	f.Add("localhost:8000")
	f.Add("app.localhost")
	f.Add("evil.example")
	f.Fuzz(func(t *testing.T, host string) {
		_ = (&ProxyHandler{}).isAllowedHost(host)
	})
}
