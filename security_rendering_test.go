package main

import (
	"strings"
	"testing"
)

func TestRenderMarkdownEscapesMermaidHTML(t *testing.T) {
	md := "```mermaid\n</div><img src=x onerror=alert(1)>\n```\n"
	out := string(renderMarkdownToHTML(md))

	if strings.Contains(strings.ToLower(out), "<img") {
		t.Fatalf("mermaid block emitted raw HTML: %s", out)
	}
	if !strings.Contains(out, "&lt;img") {
		t.Fatalf("mermaid block did not escape HTML text: %s", out)
	}
}

func TestRenderMarkdownRejectsUnsafeLinkSchemes(t *testing.T) {
	for _, md := range []string{
		"[click](javascript:alert(1))",
		"![img](javascript:alert(1))",
		"[click](data:text/html,<script>alert(1)</script>)",
	} {
		out := strings.ToLower(string(renderMarkdownToHTML(md)))
		if strings.Contains(out, `href="javascript:`) || strings.Contains(out, `src="javascript:`) ||
			strings.Contains(out, `href="data:`) || strings.Contains(out, `src="data:`) {
			t.Errorf("unsafe URL was emitted as an active link/image for %q: %s", md, out)
		}
	}

	safe := string(renderMarkdownToHTML("[site](https://example.com)"))
	if !strings.Contains(safe, `href="https://example.com"`) {
		t.Errorf("safe https link was not rendered: %s", safe)
	}
}
