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
	"github.com/BuggerWang/devgent-box/internal/engine/memory"
	"github.com/BuggerWang/devgent-box/internal/engine/runner"
	"github.com/BuggerWang/devgent-box/internal/engine/scm"
	"github.com/BuggerWang/devgent-box/internal/mcp"
	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
	"github.com/BuggerWang/devgent-box/internal/telemetry"
	"github.com/BuggerWang/devgent-box/internal/vault"
	webassets "github.com/BuggerWang/devgent-box/web"
)

var appVersion string

func main() {
	if appVersion == "" {
		appVersion = config.Version
	}
	config.Version = appVersion
	hasConsole := attachParentConsole()

	if len(os.Args) < 2 {
		runServe(nil, hasConsole)
		return
	}

	switch os.Args[1] {
	case "serve":
		runServe(os.Args[2:], hasConsole)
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
  devgent-box serve [--addr 127.0.0.1:7420] [--data-dir ~/.devgent-box] [--repo .] [--no-tray] [--no-open] [--open]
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

func formatUIURL(addr string) string {
	host, port, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return "http://" + strings.TrimSpace(addr)
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

func redirectLogsToFile(dataDir string) func() {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return func() {}
	}
	logPath := filepath.Join(dataDir, "devgent-box.log")
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if st, err := os.Stat(logPath); err == nil && st.Size() > 2*1024*1024 {
		flags = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	}
	f, err := os.OpenFile(logPath, flags, 0o600)
	if err != nil {
		return func() {}
	}
	os.Stdout = f
	os.Stderr = f
	return func() { _ = f.Close() }
}

func runServe(args []string, hasConsole bool) {
	cfg := config.Default()
	var allowNonLocal, noTray, noOpen, forceOpen bool
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	fs.StringVar(&cfg.Addr, "addr", cfg.Addr, "HTTP listen address")
	fs.StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, "Data directory for vault & SQLite")
	fs.StringVar(&cfg.DefaultRepo, "repo", cfg.DefaultRepo, "Default repository path on first launch")
	fs.BoolVar(&allowNonLocal, "allow-non-local", false, "Allow binding to non-loopback addresses (use with caution)")
	fs.BoolVar(&noTray, "no-tray", false, "Disable system tray on Windows and run as a headless CLI server")
	fs.BoolVar(&noOpen, "no-open", false, "Do not automatically open the Web console on startup")
	fs.BoolVar(&forceOpen, "open", false, "Automatically open the Web console in browser on startup")
	_ = fs.Parse(args)
	repoExplicit := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "repo" {
			repoExplicit = true
		}
	})

	useTray := defaultTrayMode() && !noTray
	uiURL := formatUIURL(cfg.Addr)

	if useTray {
		releaseInstance, acquired := acquireSingleInstance(cfg.Addr)
		if !acquired {
			if !noOpen {
				openConsoleURL(uiURL, true)
			}
			return
		}
		defer releaseInstance()
	}

	if useTray && !hasConsole {
		closeLog := redirectLogsToFile(cfg.DataDir)
		defer closeLog()
	}

	fatal := func(title, msg string) {
		fmt.Fprintln(os.Stderr, msg)
		if useTray && !hasConsole {
			showFatalAlert(title, msg)
		}
		os.Exit(1)
	}

	if !isLoopbackListenAddr(cfg.Addr) && !allowNonLocal {
		fatal("Devgent Box", fmt.Sprintf("Refusing to bind unauthenticated local gateway to non-loopback address %q.\nUse 127.0.0.1:7420 or pass --allow-non-local explicitly if you understand the risk.", cfg.Addr))
	}

	v, st, err := openRuntime(cfg)
	if err != nil {
		fatal("Devgent Box 启动失败", fmt.Sprintf("init failed: %v", err))
	}
	defer st.Close()

	// Bootstrap default workspace (only when inside a real VCS repo or --repo was explicitly passed)
	// and ensure an initial read-only MCP token exists on first run.
	workspaces, _ := st.ListWorkspaces()
	bootstrapWsID := "global"
	var bootstrapWs *store.Workspace
	if len(workspaces) == 0 && cfg.DefaultRepo != "" {
		absRepo, _ := filepath.Abs(cfg.DefaultRepo)
		vcsKind := scm.DetectVCS(absRepo)
		if repoExplicit || vcsKind != "none" {
			if ws, err := st.CreateWorkspace(store.Workspace{
				Name:    filepath.Base(absRepo),
				Path:    absRepo,
				VCSKind: vcsKind,
			}); err == nil {
				bootstrapWsID = ws.ID
				bootstrapWs = &ws
			}
		}
	} else if len(workspaces) > 0 {
		bootstrapWsID = workspaces[0].ID
	}
	existingTokens, _ := st.ListTokens("")
	if len(existingTokens) == 0 {
		_, rawTok, tErr := st.CreateToken("default-agent-readonly", bootstrapWsID, policy.Scopes{
			RepoRead:       true,
			DBAliases:      []string{"*"},
			DBReadOnly:     true,
			RedisAliases:   []string{"*"},
			SearchAliases:  []string{"*"},
			SearchReadOnly: true,
			SSHAliases:     []string{"*"},
			SSHReadOnly:    true,
			DockerRead:     true,
			EnvSchema:      true,
		})
		if tErr == nil {
			fmt.Println("----------------------------------------------------------------")
			if bootstrapWs != nil {
				fmt.Printf("First-run bootstrap workspace: %s (%s)\n", bootstrapWs.Name, bootstrapWs.Path)
			}
			fmt.Printf("Initial Read-Only MCP Token  : %s\n", rawTok)
			fmt.Println("(Save this token now; you can also issue or revoke tokens in UI)")
			fmt.Println("----------------------------------------------------------------")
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
		fatal("Devgent Box 启动失败", fmt.Sprintf("init codegraph engine failed: %v", err))
	}
	defer cgDB.Close()
	memEngine, memDB, err := memory.OpenStandalone(filepath.Join(cfg.DataDir, "memory.db"))
	if err != nil {
		fatal("Devgent Box 启动失败", fmt.Sprintf("init memory engine failed: %v", err))
	}
	defer memDB.Close()
	memEngine.SetWorkspaceMatcher(func(workDir string) string {
		cleanDir := filepath.Clean(strings.TrimSpace(workDir))
		if cleanDir == "" || cleanDir == "." {
			return ""
		}
		wss, err := st.ListWorkspaces()
		if err != nil {
			return ""
		}
		bestID := ""
		bestLen := 0
		for _, w := range wss {
			wp := filepath.Clean(strings.TrimSpace(w.Path))
			if wp == "" {
				continue
			}
			if cleanDir == wp || strings.HasPrefix(cleanDir, wp+string(os.PathSeparator)) {
				if len(wp) > bestLen {
					bestLen = len(wp)
					bestID = w.ID
				}
			}
		}
		return bestID
	})
	memSyncCtx, stopMemSync := context.WithCancel(context.Background())
	defer stopMemSync()
	memEngine.StartBackgroundSync(memSyncCtx, 45*time.Second)

	envSvc := envvault.New(st)
	mcpSrv := mcp.NewServer(st, sshMgr, dbMgr, envSvc, bus)
	defer mcpSrv.Close()
	mcpSrv.SetSearchManager(searchMgr)
	mcpSrv.SetExtManager(extMgr)
	mcpSrv.SetRunnerManager(runnerMgr)
	mcpSrv.SetCodeGraphEngine(cgEngine)
	mcpSrv.SetMemoryEngine(memEngine)
	distFS, _ := webassets.DistFS()
	apiSrv := api.NewServer(st, v, eph, sshMgr, dbMgr, envSvc, bus, mcpSrv, distFS)
	apiSrv.SetSearchManager(searchMgr)
	apiSrv.SetExtManager(extMgr)
	apiSrv.SetRunnerManager(runnerMgr)
	apiSrv.SetCodeGraphEngine(cgEngine)
	apiSrv.SetMemoryEngine(memEngine)
	apiSrv.SetAllowRemote(allowNonLocal)

	httpSrv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           apiSrv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		fatal("Devgent Box 端口占用", fmt.Sprintf("listen %s failed: %v", cfg.Addr, err))
	}

	shutdownServer := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(ctx)
	}

	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		shutdownServer()
	}()

	fmt.Printf("Devgent Box v%s listening on %s\n", appVersion, uiURL)
	fmt.Printf("MCP Streamable HTTP endpoint: %s/mcp\n", uiURL)

	serverErrCh := make(chan error, 1)
	go func() {
		err := httpSrv.Serve(ln)
		if err != nil && err != http.ErrServerClosed {
			serverErrCh <- err
			return
		}
		serverErrCh <- nil
	}()

	autoOpen := (useTray || forceOpen) && !noOpen
	if useTray {
		if err := runTrayLoop(trayOptions{
			Addr:        cfg.Addr,
			UIURL:       uiURL,
			DataDir:     cfg.DataDir,
			Version:     appVersion,
			AutoOpen:    autoOpen,
			OnQuit:      shutdownServer,
			ServerErrCh: serverErrCh,
		}); err != nil {
			fatal("Devgent Box 运行异常", fmt.Sprintf("server error: %v", err))
		}
		return
	}

	if autoOpen {
		openConsoleURL(uiURL, false)
	}
	if err := <-serverErrCh; err != nil {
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
		wsID := "global"
		if len(wss) > 0 {
			wsID = wss[0].ID
		}
		_, raw, err := st.CreateToken("cli-"+clientID, wsID, policy.Scopes{
			RepoRead:       true,
			DBAliases:      []string{"*"},
			DBReadOnly:     true,
			RedisAliases:   []string{"*"},
			SearchAliases:  []string{"*"},
			SearchReadOnly: true,
			SSHAliases:     []string{"*"},
			SSHReadOnly:    true,
			DockerRead:     true,
			EnvSchema:      true,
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
