package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	_ "net/http/pprof" // #nosec G108 -- pprof is only started when --pprof-addr is explicitly set on a loopback address
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

func startPprofServer(addr string) (net.Listener, error) {
	if !isLoopbackBind(addr) {
		return nil, fmt.Errorf("pprof address %q must be a loopback address", addr)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	server := newHTTPServer(addr, nil)
	go func() { _ = server.Serve(ln) }()
	return ln, nil
}

func newHTTPServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadTimeout:       30 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
}

type stringListFlag []string

func (s *stringListFlag) String() string {
	return strings.Join(*s, ",")
}

func (s *stringListFlag) Set(value string) error {
	*s = append(*s, value)
	return nil
}

func reorderArgs(fs *flag.FlagSet, args []string) []string {
	var flagArgs []string
	var nonFlagArgs []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if strings.HasPrefix(arg, "-") {
			flagArgs = append(flagArgs, arg)
			name := strings.TrimLeft(arg, "-")
			if strings.Contains(name, "=") {
				continue
			}
			f := fs.Lookup(name)
			if f != nil {
				if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
					continue
				}
				if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
					i++
					flagArgs = append(flagArgs, args[i])
				}
			}
		} else {
			nonFlagArgs = append(nonFlagArgs, arg)
		}
	}
	return append(flagArgs, nonFlagArgs...)
}

func detectMakefileCommands(dir string, launchCmd, stopCmd *string) {
	if dir == "" {
		return
	}
	candidates := []string{filepath.Join(dir, "Makefile"), filepath.Join(dir, "makefile")}
	for _, f := range candidates {
		data, err := os.ReadFile(f) // #nosec G304 -- f is a Makefile candidate under the trusted launch directory
		if err != nil {
			continue
		}
		lines := strings.Split(string(data), "\n")
		hasDev := false
		hasStop := false
		for _, line := range lines {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "dev:") || (strings.HasPrefix(trimmed, "dev ") && strings.Contains(trimmed, ":")) {
				hasDev = true
			}
			if strings.HasPrefix(trimmed, "stop:") || (strings.HasPrefix(trimmed, "stop ") && strings.Contains(trimmed, ":")) {
				hasStop = true
			}
		}
		if *launchCmd == "" && hasDev {
			*launchCmd = "make dev"
		}
		if *stopCmd == "" && hasStop {
			*stopCmd = "make stop"
		}
		break
	}
}

type allocOptions struct {
	launchCmd   string
	launchDir   string
	stopCmd     string
	idleTimeout int
	noFrontend  bool
}

func applyAllocOptions(reg *Registry, entry RouteEntry, opts allocOptions) (RouteEntry, error) {
	if opts.launchCmd == "" && opts.launchDir == "" && opts.stopCmd == "" && opts.idleTimeout <= 0 && !opts.noFrontend {
		return entry, nil
	}
	if opts.launchCmd != "" {
		entry.LaunchCmd = opts.launchCmd
	}
	if opts.launchDir != "" {
		entry.LaunchDir = opts.launchDir
	}
	if opts.stopCmd != "" {
		entry.StopCmd = opts.stopCmd
	}
	if opts.idleTimeout > 0 {
		entry.IdleTimeoutSec = opts.idleTimeout
	}
	if opts.noFrontend {
		entry.NoFrontend = opts.noFrontend
	}
	if err := reg.Upsert(entry); err != nil {
		return RouteEntry{}, err
	}
	return entry, nil
}

func runCLI(args []string, out io.Writer) error {
	if len(args) == 0 {
		printUsage(out)
		return nil
	}

	cmd := args[0]
	cmdArgs := args[1:]

	switch cmd {
	case "serve":
		fs := flag.NewFlagSet("serve", flag.ContinueOnError)
		fs.SetOutput(out)
		port := fs.Int("port", 8000, "Port for devproxy to listen on")
		bind := fs.String("bind", "127.0.0.1", "Host address to bind")
		config := fs.String("config", "", "Path to routes.json")
		authToken := fs.String("auth-token", "", "Bearer token for the dashboard and /api/* (required when binding non-loopback)")
		pprofAddr := fs.String("pprof-addr", "", "Optional loopback address for pprof, for example 127.0.0.1:6060")
		var allowedHosts stringListFlag
		fs.Var(&allowedHosts, "allowed-host", "Additional Host header name to allow (repeatable)")
		if err := fs.Parse(reorderArgs(fs, cmdArgs)); err != nil {
			return err
		}

		token := *authToken
		if token == "" {
			token = os.Getenv("DEVPROXY_AUTH_TOKEN")
		}
		if !isLoopbackBind(*bind) && token == "" {
			return fmt.Errorf("refusing to bind %q without authentication: set --auth-token or DEVPROXY_AUTH_TOKEN", *bind)
		}
		if *pprofAddr != "" {
			pprofListener, err := startPprofServer(*pprofAddr)
			if err != nil {
				return fmt.Errorf("start pprof server: %w", err)
			}
			defer func() { _ = pprofListener.Close() }()
		}

		reg, err := NewRegistry(*config)
		if err != nil {
			return fmt.Errorf("failed to load registry: %w", err)
		}

		handler := NewProxyHandler(reg, *port)
		handler.SetAuthToken(token)
		handler.SetAllowedHosts(allowedHosts)
		stopReaper := make(chan struct{})
		defer close(stopReaper)
		handler.launcher.StartIdleReaper(30*time.Second, stopReaper)
		addr := fmt.Sprintf("%s:%d", *bind, *port)
		_, _ = fmt.Fprintf(out, "DevProxy listening on http://%s (dashboard at http://localhost:%d)\n", addr, *port)
		return newHTTPServer(addr, handler).ListenAndServe()

	case "port":
		fs := flag.NewFlagSet("port", flag.ContinueOnError)
		fs.SetOutput(out)
		config := fs.String("config", "", "Path to routes.json")
		if err := fs.Parse(reorderArgs(fs, cmdArgs)); err != nil {
			return err
		}
		if fs.NArg() < 1 {
			return fmt.Errorf("usage: devproxy port <name>")
		}
		name := fs.Arg(0)

		reg, err := NewRegistry(*config)
		if err != nil {
			return fmt.Errorf("failed to load registry: %w", err)
		}
		entry, found := reg.Get(name)
		if !found {
			return fmt.Errorf("service %s not found in registry", name)
		}
		_, _ = fmt.Fprintln(out, entry.Port)
		return nil

	case "init":
		fs := flag.NewFlagSet("init", flag.ContinueOnError)
		fs.SetOutput(out)
		lang := fs.String("lang", "python", "Language profile (python, node, ts, go, rust, lisp, lean4, ocaml, haskell, elm)")
		dir := fs.String("dir", "", "Target directory (defaults to current dir)")
		desc := fs.String("desc", "", "Description of the service")
		health := fs.String("health", "/health", "Health check path")
		config := fs.String("config", "", "Path to routes.json")
		if err := fs.Parse(reorderArgs(fs, cmdArgs)); err != nil {
			return err
		}
		if fs.NArg() < 1 {
			return fmt.Errorf("usage: devproxy init <name> [--lang <lang>] [--dir <dir>]")
		}
		name := fs.Arg(0)

		targetDir := *dir
		if targetDir == "" {
			var err error
			targetDir, err = os.Getwd()
			if err != nil {
				return fmt.Errorf("failed to get current working directory: %w", err)
			}
		}

		makefilePath := filepath.Join(targetDir, "Makefile")
		if _, err := os.Stat(makefilePath); os.IsNotExist(err) {
			content, err := GenerateMakefile(name, *lang)
			if err != nil {
				return err
			}
			if err := os.WriteFile(makefilePath, []byte(content), 0600); err != nil {
				return fmt.Errorf("failed to write %s: %w", makefilePath, err)
			}
			_, _ = fmt.Fprintf(out, "Created %s (profile: %s)\n", makefilePath, *lang)
		} else {
			_, _ = fmt.Fprintf(out, "%s already exists; preserving existing Makefile\n", makefilePath)
		}

		reg, err := NewRegistry(*config)
		if err != nil {
			return fmt.Errorf("failed to load registry: %w", err)
		}

		entry, err := reg.Allocate(name, *desc, *health)
		if err != nil {
			return err
		}

		launchCmd := "make dev"
		stopCmd := "make stop"
		detectMakefileCommands(targetDir, &launchCmd, &stopCmd)

		entry.LaunchCmd = launchCmd
		entry.LaunchDir = targetDir
		entry.StopCmd = stopCmd
		if err := reg.Upsert(entry); err != nil {
			return err
		}

		_, _ = fmt.Fprintf(out, "Initialized %s on port %d -> http://localhost:8000/%s\n", entry.Name, entry.Port, entry.Name)
		return nil

	case "alloc":
		fs := flag.NewFlagSet("alloc", flag.ContinueOnError)
		fs.SetOutput(out)
		desc := fs.String("desc", "", "Description of the service")
		health := fs.String("health", "/health", "Health check path")
		launchCmd := fs.String("launch", "", "Command to launch the service")
		launchDir := fs.String("dir", "", "Working directory for launch_cmd")
		stopCmd := fs.String("stop", "", "Command to stop the service")
		idleTimeout := fs.Int("idle-timeout", 0, "Stop service automatically after N idle seconds (0 disables)")
		noFrontend := fs.Bool("no-frontend", false, "Service has no web frontend; render README.md as HTML")
		asJSON := fs.Bool("json", false, "Output as JSON")
		proxyPort := fs.Int("port", 8000, "DevProxy main listening port")
		config := fs.String("config", "", "Path to routes.json")
		if err := fs.Parse(reorderArgs(fs, cmdArgs)); err != nil {
			return err
		}

		if fs.NArg() < 1 {
			return fmt.Errorf("usage: devproxy alloc <name> [--desc ...] [--health ...] [--launch ...] [--json]")
		}
		name := fs.Arg(0)

		if *launchDir == "" {
			if wd, err := os.Getwd(); err == nil {
				*launchDir = wd
			}
		}
		detectMakefileCommands(*launchDir, launchCmd, stopCmd)

		reg, err := NewRegistry(*config)
		if err != nil {
			return fmt.Errorf("failed to load registry: %w", err)
		}

		entry, err := reg.Allocate(name, *desc, *health)
		if err != nil {
			return err
		}

		entry, err = applyAllocOptions(reg, entry, allocOptions{
			launchCmd:   *launchCmd,
			launchDir:   *launchDir,
			stopCmd:     *stopCmd,
			idleTimeout: *idleTimeout,
			noFrontend:  *noFrontend,
		})
		if err != nil {
			return err
		}

		if *asJSON {
			resp := map[string]interface{}{
				"name":        entry.Name,
				"port":        entry.Port,
				"url":         fmt.Sprintf("http://localhost:%d/%s", *proxyPort, entry.Name),
				"description": entry.Description,
				"launch_cmd":  entry.LaunchCmd,
			}
			return json.NewEncoder(out).Encode(resp)
		}

		// Simple output: just the allocated port for `PORT=$(devproxy alloc <name>)`
		_, _ = fmt.Fprintln(out, entry.Port)
		return nil

	case "register":
		fs := flag.NewFlagSet("register", flag.ContinueOnError)
		fs.SetOutput(out)
		desc := fs.String("desc", "", "Description of the service")
		health := fs.String("health", "/health", "Health check path")
		launchCmd := fs.String("launch", "", "Command to launch the service")
		launchDir := fs.String("dir", "", "Working directory for launch_cmd")
		stopCmd := fs.String("stop", "", "Command to stop the service")
		idleTimeout := fs.Int("idle-timeout", 0, "Stop service automatically after N idle seconds (0 disables)")
		noFrontend := fs.Bool("no-frontend", false, "Service has no web frontend; render README.md as HTML")
		config := fs.String("config", "", "Path to routes.json")
		if err := fs.Parse(reorderArgs(fs, cmdArgs)); err != nil {
			return err
		}

		if fs.NArg() < 2 {
			return fmt.Errorf("usage: devproxy register <name> <port> [--desc ...] [--health ...] [--launch ...] [--dir ...] [--stop ...] [--no-frontend]")
		}
		name := fs.Arg(0)
		port, err := strconv.Atoi(fs.Arg(1))
		if err != nil {
			return fmt.Errorf("invalid port %q: %w", fs.Arg(1), err)
		}

		reg, err := NewRegistry(*config)
		if err != nil {
			return fmt.Errorf("failed to load registry: %w", err)
		}

		entry := RouteEntry{
			Name:           name,
			Port:           port,
			Description:    *desc,
			HealthPath:     *health,
			LaunchCmd:      *launchCmd,
			LaunchDir:      *launchDir,
			StopCmd:        *stopCmd,
			IdleTimeoutSec: *idleTimeout,
			NoFrontend:     *noFrontend,
		}
		if err := reg.Upsert(entry); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(out, "Registered %s -> 127.0.0.1:%d\n", name, port)
		return nil

	case "launch", "start":
		fs := flag.NewFlagSet("launch", flag.ContinueOnError)
		fs.SetOutput(out)
		config := fs.String("config", "", "Path to routes.json")
		if err := fs.Parse(reorderArgs(fs, cmdArgs)); err != nil {
			return err
		}
		if fs.NArg() < 1 {
			return fmt.Errorf("usage: devproxy launch <name>")
		}
		name := fs.Arg(0)

		reg, err := NewRegistry(*config)
		if err != nil {
			return fmt.Errorf("failed to load registry: %w", err)
		}
		launcher := NewLauncher(reg)
		if err := launcher.Launch(name); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(out, "Launched %s\n", name)
		return nil

	case "stop":
		fs := flag.NewFlagSet("stop", flag.ContinueOnError)
		fs.SetOutput(out)
		config := fs.String("config", "", "Path to routes.json")
		if err := fs.Parse(reorderArgs(fs, cmdArgs)); err != nil {
			return err
		}
		if fs.NArg() < 1 {
			return fmt.Errorf("usage: devproxy stop <name>")
		}
		name := fs.Arg(0)

		reg, err := NewRegistry(*config)
		if err != nil {
			return fmt.Errorf("failed to load registry: %w", err)
		}
		launcher := NewLauncher(reg)
		if err := launcher.Stop(name); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(out, "Stopped %s\n", name)
		return nil

	case "remove", "rm", "delete":
		fs := flag.NewFlagSet("remove", flag.ContinueOnError)
		fs.SetOutput(out)
		config := fs.String("config", "", "Path to routes.json")
		if err := fs.Parse(reorderArgs(fs, cmdArgs)); err != nil {
			return err
		}

		if fs.NArg() < 1 {
			return fmt.Errorf("usage: devproxy remove <name>")
		}
		name := fs.Arg(0)

		reg, err := NewRegistry(*config)
		if err != nil {
			return fmt.Errorf("failed to load registry: %w", err)
		}

		if err := reg.Remove(name); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(out, "Removed %s\n", name)
		return nil

	case "list", "ls":
		fs := flag.NewFlagSet("list", flag.ContinueOnError)
		fs.SetOutput(out)
		asJSON := fs.Bool("json", false, "Output as JSON")
		proxyPort := fs.Int("port", 8000, "DevProxy main listening port")
		config := fs.String("config", "", "Path to routes.json")
		if err := fs.Parse(reorderArgs(fs, cmdArgs)); err != nil {
			return err
		}

		reg, err := NewRegistry(*config)
		if err != nil {
			return fmt.Errorf("failed to load registry: %w", err)
		}

		routes := reg.List()
		sort.Slice(routes, func(i, j int) bool {
			return routes[i].Name < routes[j].Name
		})

		if *asJSON {
			return json.NewEncoder(out).Encode(routes)
		}

		if len(routes) == 0 {
			_, _ = fmt.Fprintln(out, "No registered services.")
			return nil
		}

		_, _ = fmt.Fprintf(out, "%-22s %-8s %-32s %s\n", "NAME", "PORT", "URL", "DESCRIPTION")
		for _, r := range routes {
			u := fmt.Sprintf("http://localhost:%d/%s", *proxyPort, r.Name)
			_, _ = fmt.Fprintf(out, "%-22s %-8d %-32s %s\n", r.Name, r.Port, u, r.Description)
		}
		return nil

	case "help", "-h", "--help":
		printUsage(out)
		return nil

	default:
		printUsage(out)
		return fmt.Errorf("unknown command: %s", cmd)
	}
}

func printUsage(out io.Writer) {
	_, _ = fmt.Fprintln(out, `devproxy - Lightweight agent-compatible local reverse proxy & port allocator

USAGE:
  devproxy alloc <name> [--desc "..."] [--health "..."] [--dir "..."] [--launch "..."] [--stop "..."] [--idle-timeout N] [--no-frontend] [--json] [--port 8000] [--config PATH]
      Allocate a unique port in 18000-18999 (idempotent) and register the route.
      Auto-detects Makefile (make dev / make stop) and sets current dir if omitted.
      Outputs just the port number for shell scripts: PORT=$(devproxy alloc myapp)

  devproxy port <name>
      Query the port for an already registered application.

  devproxy init <name> [--lang python|node|ts|go|rust|lisp|lean4|ocaml|haskell|elm] [--dir "..."] [--desc "..."] [--health "..."] [--config PATH]
      Generate a standard rootless Podman zero-build Makefile and register with devproxy.

  devproxy register <name> <port> [--desc "..."] [--health "..."] [--launch "..."] [--dir "..."] [--stop "..."] [--idle-timeout N] [--no-frontend] [--config PATH]
      Register an existing application port with devproxy.

  devproxy launch <name> (alias: start)
      Launch the service in background using configured launch_cmd.

  devproxy stop <name>
      Stop the service using configured stop_cmd or process group kill.

  devproxy remove <name> (aliases: rm, delete)
      Remove an application route.

  devproxy list [--json] [--port 8000] [--config PATH] (alias: ls)
      List all registered routes and their ports.

  devproxy serve [--port 8000] [--bind 127.0.0.1] [--config PATH] [--auth-token TOKEN] [--allowed-host HOST] [--pprof-addr 127.0.0.1:6060]
      Run the devproxy reverse proxy and dashboard daemon.
      Non-loopback binds require --auth-token or DEVPROXY_AUTH_TOKEN.
      --allowed-host may be repeated for Tailscale/MagicDNS or other hostnames.
      --pprof-addr is optional, loopback-only, and exposes net/http/pprof for local profiling.`)
}

func main() {
	if err := runCLI(os.Args[1:], os.Stdout); err != nil {
		log.Fatal(err)
	}
}
