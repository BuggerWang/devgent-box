package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/BuggerWang/devgent-box/internal/agentlink"
	"github.com/BuggerWang/devgent-box/internal/api"
	"github.com/BuggerWang/devgent-box/internal/config"
	dbconn "github.com/BuggerWang/devgent-box/internal/connectors/db"
	extconn "github.com/BuggerWang/devgent-box/internal/connectors/ext"
	searchconn "github.com/BuggerWang/devgent-box/internal/connectors/search"
	sshconn "github.com/BuggerWang/devgent-box/internal/connectors/ssh"
	"github.com/BuggerWang/devgent-box/internal/engine/codegraph"
	"github.com/BuggerWang/devgent-box/internal/engine/envvault"
	"github.com/BuggerWang/devgent-box/internal/engine/runner"
	"github.com/BuggerWang/devgent-box/internal/engine/scm"
	"github.com/BuggerWang/devgent-box/internal/mcp"
	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
	"github.com/BuggerWang/devgent-box/internal/telemetry"
	"github.com/BuggerWang/devgent-box/internal/vault"
	webassets "github.com/BuggerWang/devgent-box/web"
)

const appVersion = "0.1.0"

func main() {
	if len(os.Args) < 2 {
		runServe(nil)
		return
	}

	switch os.Args[1] {
	case "serve":
		runServe(os.Args[2:])
	case "run":
		runWithEnv(os.Args[2:])
	case "link":
		runLink(os.Args[2:])
	case "status":
		runStatus()
	case "doctor":
		runDoctor()
	case "version", "-v", "--version":
		fmt.Printf("devgent-box v%s (zero-cgo)\n", appVersion)
	case "help", "-h", "--help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "Unknown subcommand %q\n\n", os.Args[1])
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`Devgent Box — Local AI Agent Tool Warehouse & MCP Gateway

Usage:
  devgent-box serve [--addr 127.0.0.1:7420] [--data-dir ~/.devgent-box] [--repo .]
  devgent-box link <antigravity|pi|grok-build|codex|claude-code|cursor|gemini-cli|...> [--unlink] [--addr 127.0.0.1:7420] [--no-skill]
  devgent-box status
  devgent-box run --env <env> [--workspace <name>] -- <command...>
  devgent-box doctor
  devgent-box version`)
}

func openRuntime(cfg config.Config) (*vault.Vault, *store.Store, error) {
	if err := cfg.EnsureDirs(); err != nil {
		return nil, nil, err
	}
	v, err := vault.Open(cfg.MasterKeyDir, cfg.MasterPass)
	if err != nil {
		return nil, nil, err
	}
	st, err := store.Open(cfg.DBPath, v)
	if err != nil {
		return nil, nil, err
	}
	return v, st, nil
}

func isLoopbackListenAddr(addr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return false
	}
	h := strings.ToLower(strings.Trim(host, "[]"))
	if h == "localhost" || h == "127.0.0.1" || h == "::1" {
		return true
	}
	if ip := net.ParseIP(h); ip != nil && ip.IsLoopback() {
		return true
	}
	return false
}

func runServe(args []string) {
	cfg := config.Default()
	var allowNonLocal bool
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	fs.StringVar(&cfg.Addr, "addr", cfg.Addr, "HTTP listen address")
	fs.StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, "Data directory for vault & SQLite")
	fs.StringVar(&cfg.DefaultRepo, "repo", cfg.DefaultRepo, "Default repository path on first launch")
	fs.BoolVar(&allowNonLocal, "allow-non-local", false, "Allow binding to non-loopback addresses (use with caution)")
	_ = fs.Parse(args)

	if !isLoopbackListenAddr(cfg.Addr) && !allowNonLocal {
		fmt.Fprintf(os.Stderr, "Refusing to bind unauthenticated local gateway to non-loopback address %q.\nUse 127.0.0.1:7420 or pass --allow-non-local explicitly if you understand the risk.\n", cfg.Addr)
		os.Exit(1)
	}

	v, st, err := openRuntime(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "init failed: %v\n", err)
		os.Exit(1)
	}
	defer st.Close()

	// Bootstrap default workspace + initial scoped token on first run
	workspaces, _ := st.ListWorkspaces()
	if len(workspaces) == 0 && cfg.DefaultRepo != "" {
		absRepo, _ := filepath.Abs(cfg.DefaultRepo)
		ws, err := st.CreateWorkspace(store.Workspace{
			Name:    filepath.Base(absRepo),
			Path:    absRepo,
			VCSKind: scm.DetectVCS(absRepo),
		})
		if err == nil {
			_, rawTok, tErr := st.CreateToken("default-agent-readonly", ws.ID, policy.Scopes{
				RepoRead:     true,
				DBAliases:    []string{"*"},
				DBReadOnly:   true,
				RedisAliases: []string{"*"},
				SSHAliases:   []string{"*"},
				SSHReadOnly:  true,
				DockerRead:   true,
				EnvSchema:    true,
			})
			if tErr == nil {
				fmt.Println("----------------------------------------------------------------")
				fmt.Printf("First-run bootstrap workspace: %s (%s)\n", ws.Name, ws.Path)
				fmt.Printf("Initial Read-Only MCP Token  : %s\n", rawTok)
				fmt.Println("(Save this token now; you can also issue or revoke tokens in UI)")
				fmt.Println("----------------------------------------------------------------")
			}
		}
	}

	bus := telemetry.NewBus()
	eph := vault.NewEphemeralStore()
	sshMgr := sshconn.NewManager(st, eph)
	defer sshMgr.Close()
	dbMgr := dbconn.NewManager(sshMgr, eph)
	defer dbMgr.Close()
	dbMgr.SetCache(st)
	searchMgr := searchconn.NewManager(sshMgr)
	defer searchMgr.Close()
	extMgr := extconn.NewManager(st)
	defer extMgr.Close()
	runnerMgr := runner.NewManager(st)
	defer runnerMgr.StopAll()
	cgEngine, cgDB, err := codegraph.OpenStandalone(filepath.Join(cfg.DataDir, "codegraph.db"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "init codegraph engine failed: %v\n", err)
		os.Exit(1)
	}
	defer cgDB.Close()
	envSvc := envvault.New(st)
	mcpSrv := mcp.NewServer(st, sshMgr, dbMgr, envSvc, bus)
	mcpSrv.SetSearchManager(searchMgr)
	mcpSrv.SetExtManager(extMgr)
	mcpSrv.SetRunnerManager(runnerMgr)
	mcpSrv.SetCodeGraphEngine(cgEngine)
	distFS, _ := webassets.DistFS()
	apiSrv := api.NewServer(st, v, eph, sshMgr, dbMgr, envSvc, bus, mcpSrv, distFS)
	apiSrv.SetSearchManager(searchMgr)
	apiSrv.SetExtManager(extMgr)
	apiSrv.SetRunnerManager(runnerMgr)
	apiSrv.SetCodeGraphEngine(cgEngine)
	apiSrv.SetAllowRemote(allowNonLocal)

	httpSrv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           apiSrv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(ctx)
	}()

	fmt.Printf("Devgent Box v%s listening on http://%s\n", appVersion, cfg.Addr)
	fmt.Printf("MCP Streamable HTTP endpoint: http://%s/mcp\n", cfg.Addr)
	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		fmt.Fprintf(os.Stderr, "server error: %v\n", err)
		os.Exit(1)
	}
}

func runWithEnv(args []string) {
	cfg := config.Default()
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	var envName, wsName string
	fs.StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, "Data directory")
	fs.StringVar(&envName, "env", "dev", "Environment name (e.g. dev, staging)")
	fs.StringVar(&wsName, "workspace", "", "Workspace name or ID (defaults to first workspace)")
	_ = fs.Parse(args)

	cmdArgs := fs.Args()
	if len(cmdArgs) > 0 && cmdArgs[0] == "--" {
		cmdArgs = cmdArgs[1:]
	}
	if len(cmdArgs) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: devgent-box run --env <env> -- <command...>")
		os.Exit(1)
	}

	_, st, err := openRuntime(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open vault/store: %v\n", err)
		os.Exit(1)
	}
	defer st.Close()

	workspaces, _ := st.ListWorkspaces()
	if len(workspaces) == 0 {
		fmt.Fprintln(os.Stderr, "no workspaces configured yet; run `devgent-box serve` first")
		os.Exit(1)
	}
	targetWS := workspaces[0]
	if wsName != "" {
		for _, w := range workspaces {
			if w.Name == wsName || w.ID == wsName {
				targetWS = w
				break
			}
		}
	}

	envSvc := envvault.New(st)
	if err := envSvc.RunWithEnv(targetWS.ID, envName, cmdArgs); err != nil {
		fmt.Fprintf(os.Stderr, "command failed: %v\n", err)
		os.Exit(1)
	}
}

func runDoctor() {
	cfg := config.Default()
	v, st, err := openRuntime(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "doctor failed: %v\n", err)
		os.Exit(1)
	}
	defer st.Close()
	wss, _ := st.ListWorkspaces()
	fmt.Printf("Devgent Box Doctor (v%s)\n", appVersion)
	fmt.Printf("  Data Dir   : %s\n", cfg.DataDir)
	fmt.Printf("  Vault Mode : %s\n", v.Mode())
	fmt.Printf("  Workspaces : %d\n", len(wss))
	fmt.Printf("  CWD VCS    : %s\n", scm.DetectVCS(cfg.DefaultRepo))
}

func runStatus() {
	cfg := config.Default()
	v, st, err := openRuntime(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "status failed: %v\n", err)
		os.Exit(1)
	}
	defer st.Close()
	wss, _ := st.ListWorkspaces()
	analytics, _ := st.GetAuditAnalytics("", "24h")
	clients := agentlink.NewDefaultLinker().DetectAll()

	fmt.Printf("Devgent Box Status (v%s · %s)\n", appVersion, v.Mode())
	fmt.Printf("  Workspaces : %d\n", len(wss))
	fmt.Printf("  24h Calls  : %d total (%d allow / %d deny / p95 %dms)\n",
		analytics.TotalCalls, analytics.AllowCalls, analytics.DenyCalls, analytics.P95LatencyMs)
	fmt.Println("  Local Agents:")
	for _, c := range clients {
		state := "not detected"
		if c.Linked {
			state = "linked -> " + c.LinkedURL
		} else if c.Detected {
			state = "detected (unlinked)"
		}
		fmt.Printf("    %-12s %s\n", c.ID, state)
	}
}

func runLink(args []string) {
	cfg := config.Default()
	fs := flag.NewFlagSet("link", flag.ExitOnError)
	var unlink, noSkill bool
	var addr, token string
	fs.BoolVar(&unlink, "unlink", false, "Remove devgent-box from the agent config")
	fs.BoolVar(&noSkill, "no-skill", false, "Skip syncing SKILL.md")
	fs.StringVar(&addr, "addr", cfg.Addr, "Devgent Box address")
	fs.StringVar(&token, "token", "", "Optional existing raw Bearer token (auto-issues one if omitted)")
	fs.StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, "Data directory")
	_ = fs.Parse(args)

	rest := fs.Args()
	if len(rest) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: devgent-box link <claude-code|cursor|codex|gemini-cli> [--unlink]")
		os.Exit(1)
	}
	clientID := rest[0]
	linker := agentlink.NewDefaultLinker()
	if unlink {
		st, err := linker.Unlink(clientID, !noSkill)
		if err != nil {
			fmt.Fprintf(os.Stderr, "unlink failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("Unlinked %s (%s)\n", st.Name, st.ConfigPath)
		return
	}

	if token == "" {
		_, st, err := openRuntime(cfg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "open store failed: %v\n", err)
			os.Exit(1)
		}
		defer st.Close()
		wss, _ := st.ListWorkspaces()
		if len(wss) == 0 {
			fmt.Fprintln(os.Stderr, "no workspaces configured yet; run `devgent-box serve` first")
			os.Exit(1)
		}
		_, raw, err := st.CreateToken("cli-"+clientID, wss[0].ID, policy.Scopes{
			RepoRead:     true,
			DBAliases:    []string{"*"},
			DBReadOnly:   true,
			RedisAliases: []string{"*"},
			SSHAliases:   []string{"*"},
			SSHReadOnly:  true,
			DockerRead:   true,
			EnvSchema:    true,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "issue token failed: %v\n", err)
			os.Exit(1)
		}
		token = raw
	}

	mcpURL := fmt.Sprintf("http://%s/mcp", addr)
	status, err := linker.Link(clientID, mcpURL, token, !noSkill)
	if err != nil {
		fmt.Fprintf(os.Stderr, "link failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Linked %s -> %s (%s)\n", status.Name, status.LinkedURL, status.ConfigPath)
}
