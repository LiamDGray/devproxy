package main

import (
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
