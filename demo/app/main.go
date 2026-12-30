package main

import (
	"flag"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"time"
)

const pageHTML = `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>DevProxy Demo App</title>
  <style>
    :root { --bg:#0b0f19; --panel:#131c2e; --border:#263352; --text:#f1f5f9; --muted:#94a3b8; --accent:#818cf8; }
    * { box-sizing: border-box; }
    body { margin:0; min-height:100vh; display:grid; place-items:center; background:radial-gradient(circle at top,#172554,var(--bg) 55%); color:var(--text); font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif; }
    main { width:min(760px,90vw); background:var(--panel); border:1px solid var(--border); border-radius:18px; padding:2.5rem; box-shadow:0 30px 80px rgba(0,0,0,.35); }
    .eyebrow { color:var(--accent); text-transform:uppercase; letter-spacing:.18em; font-size:.78rem; font-weight:700; }
    h1 { margin:.6rem 0; font-size:2.6rem; }
    p { color:var(--muted); line-height:1.65; }
    .card { margin-top:1.5rem; padding:1rem 1.2rem; border:1px solid var(--border); border-radius:12px; background:#0f172a; }
    code { color:#f43f5e; }
    .pulse { display:inline-block; width:10px; height:10px; border-radius:50%; background:#34d399; margin-right:.5rem; box-shadow:0 0 0 0 rgba(52,211,153,.6); animation:pulse 1.8s infinite; }
    @keyframes pulse { 70% { box-shadow:0 0 0 12px rgba(52,211,153,0); } 100% { box-shadow:0 0 0 0 rgba(52,211,153,0); } }
  </style>
</head>
<body>
  <main>
    <div class="eyebrow">DevProxy demo service</div>
    <h1>Hello from the demo app 👋</h1>
    <p>This app was started on demand when its DevProxy route was requested. It is served behind a path prefix, so no extra port or hostname is needed.</p>
    <div class="card">
      <span class="pulse"></span><strong>Healthy</strong>
      <p style="margin:.5rem 0 0">Listening on <code>127.0.0.1:{{.Port}}</code>. Visit the dashboard at <a href="/" style="color:var(--accent)">/</a> to see the registered routes.</p>
    </div>
  </main>
</body>
</html>`

func main() {
	port := flag.Int("port", 18080, "port to listen on")
	startupDelay := flag.Duration("startup-delay", 0, "delay before listening")
	flag.Parse()
	if *startupDelay > 0 {
		time.Sleep(*startupDelay)
	}

	tmpl := template.Must(template.New("page").Parse(pageHTML))
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"status":"ok"}`)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = tmpl.Execute(w, map[string]interface{}{"Port": *port})
	})

	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	log.Printf("demo app listening on http://%s", addr)
	server := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Fatal(server.ListenAndServe())
}
