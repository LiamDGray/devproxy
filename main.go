package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
)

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
		if err := fs.Parse(reorderArgs(fs, cmdArgs)); err != nil {
			return err
		}

		reg, err := NewRegistry(*config)
		if err != nil {
			return fmt.Errorf("failed to load registry: %w", err)
		}

		handler := NewProxyHandler(reg, *port)
		addr := fmt.Sprintf("%s:%d", *bind, *port)
		fmt.Fprintf(out, "DevProxy listening on http://%s (dashboard at http://localhost:%d)\n", addr, *port)
		return http.ListenAndServe(addr, handler)

	case "alloc":
		fs := flag.NewFlagSet("alloc", flag.ContinueOnError)
		fs.SetOutput(out)
		desc := fs.String("desc", "", "Description of the service")
		health := fs.String("health", "/health", "Health check path")
		launchCmd := fs.String("launch", "", "Command to launch the service")
		launchDir := fs.String("dir", "", "Working directory for launch_cmd")
		stopCmd := fs.String("stop", "", "Command to stop the service")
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

		reg, err := NewRegistry(*config)
		if err != nil {
			return fmt.Errorf("failed to load registry: %w", err)
		}

		entry, err := reg.Allocate(name, *desc, *health)
		if err != nil {
			return err
		}

		if *launchCmd != "" || *launchDir != "" || *stopCmd != "" || *noFrontend {
			entry.LaunchCmd = *launchCmd
			entry.LaunchDir = *launchDir
			entry.StopCmd = *stopCmd
			entry.NoFrontend = *noFrontend
			_ = reg.Upsert(entry)
		}

		if *asJSON {
			resp := map[string]interface{}{
				"name":        entry.Name,
				"port":        entry.Port,
				"url":         fmt.Sprintf("http://%s.localhost:%d", entry.Name, *proxyPort),
				"description": entry.Description,
				"launch_cmd":  entry.LaunchCmd,
			}
			return json.NewEncoder(out).Encode(resp)
		}

		// Simple output: just the allocated port for `PORT=$(devproxy alloc <name>)`
		fmt.Fprintln(out, entry.Port)
		return nil

	case "register":
		fs := flag.NewFlagSet("register", flag.ContinueOnError)
		fs.SetOutput(out)
		desc := fs.String("desc", "", "Description of the service")
		health := fs.String("health", "/health", "Health check path")
		launchCmd := fs.String("launch", "", "Command to launch the service")
		launchDir := fs.String("dir", "", "Working directory for launch_cmd")
		stopCmd := fs.String("stop", "", "Command to stop the service")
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
			Name:        name,
			Port:        port,
			Description: *desc,
			HealthPath:  *health,
			LaunchCmd:   *launchCmd,
			LaunchDir:   *launchDir,
			StopCmd:     *stopCmd,
			NoFrontend:  *noFrontend,
		}
		if err := reg.Upsert(entry); err != nil {
			return err
		}
		fmt.Fprintf(out, "Registered %s -> 127.0.0.1:%d\n", name, port)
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
		fmt.Fprintf(out, "Launched %s\n", name)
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
		fmt.Fprintf(out, "Stopped %s\n", name)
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
		fmt.Fprintf(out, "Removed %s\n", name)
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
			fmt.Fprintln(out, "No registered services.")
			return nil
		}

		fmt.Fprintf(out, "%-22s %-8s %-32s %s\n", "NAME", "PORT", "URL", "DESCRIPTION")
		for _, r := range routes {
			u := fmt.Sprintf("http://%s.localhost:%d", r.Name, *proxyPort)
			fmt.Fprintf(out, "%-22s %-8d %-32s %s\n", r.Name, r.Port, u, r.Description)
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
	fmt.Fprintln(out, `devproxy - Lightweight agent-compatible local reverse proxy & port allocator

USAGE:
  devproxy alloc <name> [--desc "..."] [--health "..."] [--json]
      Allocate a unique port in 18000-18999 (idempotent) and register the route.
      Outputs just the port number for shell scripts: PORT=$(devproxy alloc myapp)

  devproxy register <name> <port> [--desc "..."] [--health "..."]
      Register an existing application port with devproxy.

  devproxy remove <name>
      Remove an application route.

  devproxy list [--json]
      List all registered routes and their ports.

  devproxy serve [--port 8000] [--bind 127.0.0.1]
      Run the devproxy reverse proxy and dashboard daemon.`)
}

func main() {
	if err := runCLI(os.Args[1:], os.Stdout); err != nil {
		log.Fatal(err)
	}
}
