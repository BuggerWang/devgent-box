<div align="center">

<img src="./docs/assets/logo.svg" width="80" height="80" alt="Devgent Box" />

<h1>Devgent Box</h1>

<p><strong>Give coding agents a controlled, verifiable local engineering workspace.</strong><br/>
Connect code, databases, search engines, SSH, Docker, local services, and internal tools through one local gateway. Keep credentials in the gateway, expose capabilities on demand, and return policy-checked, redacted, compact results to the agent.</p>

<p>
  <a href="https://github.com/BuggerWang/devgent-box/releases"><img src="https://img.shields.io/github/v/release/BuggerWang/devgent-box?style=flat-square&logo=github&logoColor=white&labelColor=1e232a&color=10b981" alt="Release" /></a>
  <a href="https://github.com/BuggerWang/devgent-box/stargazers"><img src="https://img.shields.io/github/stars/BuggerWang/devgent-box?style=flat-square&logo=github&logoColor=white&labelColor=1e232a&color=f59e0b" alt="Stars" /></a>
  <img src="https://img.shields.io/badge/MCP-Streamable%20HTTP-6366f1?style=flat-square&labelColor=1e232a" alt="MCP Streamable HTTP" />
  <img src="https://img.shields.io/badge/Go%20%2B%20React-single%20binary-0284c7?style=flat-square&logo=go&logoColor=white&labelColor=1e232a" alt="Go + React single binary" />
  <a href="./LICENSE"><img src="https://img.shields.io/badge/License-MIT-475569?style=flat-square&labelColor=1e232a" alt="MIT License" /></a>
</p>

<p>
  <a href="#quick-start"><strong>Quick Start</strong></a> ·
  <a href="#core-capabilities"><strong>Capabilities</strong></a> ·
  <a href="#object-model"><strong>Object Model</strong></a> ·
  <a href="#security-boundary"><strong>Security</strong></a> ·
  <a href="#architecture"><strong>Architecture</strong></a> ·
  <a href="./README.md"><strong>简体中文</strong></a>
</p>

<br />

<img src="./docs/assets/demo.gif" alt="Devgent Box console preview" width="100%" />

</div>

---

## What is Devgent Box?

Devgent Box is a **local-first engineering control plane for software agents**.

It organizes code, databases, search engines, servers, local services, internal tools, memory, and verification into one composable engineering resource layer. A single local gateway then exposes those capabilities to multiple agents on demand, with policy controls, audit trails, and compact results.

The goal is a complete engineering loop around real systems:

- Browse code, understand symbols, and inspect blast radius
- Query databases, Redis, Elasticsearch, OpenSearch, and Solr
- Inspect servers through SSH, Docker, SFTP, and PTY
- Start local services, read logs, run tests, and verify behavior
- Call internal HTTP, CLI, or upstream MCP tools
- Preserve engineering facts, verification evidence, memory, and handoffs
- Access protected development resources without copying secrets into client configuration

It runs locally and exposes a single MCP Streamable HTTP gateway at `127.0.0.1:7420/mcp` by default. Database passwords, SSH keys, API headers, and environment variables stay in the local vault. The gateway injects credentials during execution and returns policy-checked, redacted, processed results to the agent.

## Why it exists

Agent engineering capabilities are often scattered across clients, MCP servers, and scripts. Code, databases, servers, and local services lack a shared control surface, which creates predictable friction:

- Duplicate MCP and credential configuration across clients
- Schemas, logs, and query results consuming the context window
- Accidental switching between development and production resources
- Lost investigation notes and verification results when changing agents
- No shared view of code, environments, assets, and local services

Devgent Box puts these capabilities behind one local control plane. Agents discover capabilities, call only what they need, and receive results that have passed policy, redaction, and output processing.

```text
Claude Code / Codex / Cursor / Antigravity / other agents
                           │
                           │ MCP Streamable HTTP
                           ▼
                   ┌───────────────────┐
                   │    Devgent Box    │
                   │  Capability Kernel│
                   └─────────┬─────────┘
                             │
        ┌────────────────────┼────────────────────┐
        ▼                    ▼                    ▼
   Code & workspaces     Environments         Independent assets
   CodeGraph / Git       Services / logs       DB / Redis / ES / SSH
                             │
                             ▼
                  Tasks, sessions, memory, audit
```

## Core capabilities

### 1. One local capability gateway

Devgent Box exposes databases, search engines, servers, code intelligence, local services, and internal tools through one agent-facing gateway.

- MCP Streamable HTTP on `127.0.0.1:7420/mcp` by default
- Claude Code, Codex, Cursor, Antigravity, Windsurf, Pi, Gemini CLI, and other clients
- Dynamic Skill synchronization, client configuration, and upstream MCP pooling
- `compact`, `adaptive`, `router`, and `full` exposure modes
- Exposure, policy, result redaction, and audit handling for MCP requests

### 2. CodeGraph and workspace context

CodeGraph helps an agent understand a change before editing it.

- Pure-Go Tree-sitter parsing for multiple languages
- SHA-256 incremental indexing across branch switches
- Symbol search, call paths, module relationships, and multi-hop impact analysis
- Database table to code reference lookup
- `code_context_pack` with query-aware, token-budgeted context
- Three-pane source workspace with Markdown preview, symbol outline, and dependency graph
- Git / SVN changes, co-change signals, and risk information

### 3. Independent assets and composable environments

Assets remain useful on their own and can be composed into environments. A complete project is never required as a prerequisite for every operation.

- Databases, Redis, ES, Solr, SSH, Docker, SFTP, and custom tools can be called directly
- Environments combine workspaces, assets, services, runtimes, and encrypted variables
- `env_context` switches environments and routes session defaults
- Branch environments can use port offsets, cache prefixes, and dynamic references
- Environment-level read-only locks can freeze writes across mounted resources

### 4. Local services, logs, and verification

Devgent Box connects local development actions into a feedback loop.

- Start, stop, and restart local services
- Start dependency-aware services as a DAG
- Read live logs, inspect ports, and query service status
- Run health checks, test commands, and `verify` checks
- Persist runtime results, failures, and verification evidence in task or handoff records

### 5. Data, search, and operations

Built-in connectors cover common engineering infrastructure:

- PostgreSQL, MySQL, ClickHouse, SQL Server, Oracle, MongoDB, SQLite, and Redis
- Elasticsearch, OpenSearch, and Apache Solr
- SSH bastions, `~/.ssh/config` import, Docker logs, and WebSocket PTY
- Sandboxed SFTP, path controls, and server diagnostics
- Declarative HTTP / CLI tools and pooled STDIO / HTTP MCP servers

### 6. A lower-noise result pipeline

Agents do not need to receive a full schema or a full result on every turn.

- Domain-aware `compact` exposure
- `304` fingerprint short-circuit for unchanged state
- TOON v4 lossless structural encoding
- Automatic folding for large results with exact `result_slice` retrieval
- Budget-aware handling for schemas, query results, logs, and audit payloads

### 7. Cross-agent tasks, memory, and handoffs

A Devgent Box task is an **engineering work record with verification evidence** that can sit alongside your existing project management system.

- Store goals, steps, conclusions, blockers, and next actions
- Associate sessions, tool calls, file changes, command output, and verification results
- Create tasks from CodeGraph impact analysis or context packs
- Keep handoff timelines across Claude Code, Codex, Cursor, and other clients
- Search long-term engineering memory through `memory`

## Object model

The objects are independent and connected by references.

| Object | Responsibility | Requires another object |
| :--- | :--- | :---: |
| **Asset** | Database, Redis, ES, SSH, Docker, search engine, or custom tool | No |
| **Workspace** | Code directory, repository, branch, CodeGraph, and changes | No |
| **Environment** | A composition of workspaces, assets, services, runtimes, and variables | No |
| **Task** | Goals, steps, engineering facts, verification evidence, and handoff records | No |
| **Session** | Conversation and runtime context from an agent harness | No |

This model supports a server investigation without a code project, a database investigation without a full environment, or an environment that mounts several workspaces and independent assets.

## Quick start

### Option 1. Prebuilt binary (Quick start)

Prebuilt binaries are intended for quick startup on Linux and Windows. Download a build from [Releases](https://github.com/BuggerWang/devgent-box/releases/latest):

- **Linux**: make executable and run `serve`
- **Windows**: double-click `devgent-box-windows-amd64.exe` directly (launches into the system tray and opens the console), or run `serve` from a terminal
- **macOS**: prebuilt binaries are not Apple-notarized, so **building from source via Option 2 is recommended**. If you still want to try the prebuilt binary, remove the quarantine flag first with `xattr -dr com.apple.quarantine ./devgent-box-darwin-*`

```bash
# Linux quick start
chmod +x devgent-box-linux-amd64
./devgent-box-linux-amd64 serve
```

Open `http://127.0.0.1:7420`, then connect your agent from the **Access** page.

### Option 2. Build from source (Recommended for macOS)

Requires Go 1.27+ and pnpm 9+. Building locally on macOS avoids Gatekeeper unsigned-binary warnings and stays up to date with the latest fixes:

```bash
git clone https://github.com/BuggerWang/devgent-box.git
cd devgent-box
make build
./bin/devgent-box serve
```

Useful commands:

```bash
make test                 # Run backend tests
make dev-api              # Start the backend in development
make dev-web              # Start the frontend in development
./bin/devgent-box doctor  # Check the local runtime
./bin/devgent-box status  # Inspect service status
```

### Connect an agent

Devgent Box can update client configuration and synchronize Skills. You can also connect a client explicitly:

```bash
./bin/devgent-box link codex
./bin/devgent-box link claude-code
./bin/devgent-box link cursor
```

Inspect client connection state, exposure modes, and permissions from the **Access** page.

## Security boundary

Devgent Box puts the security boundary in the local gateway and execution policy.

- Binds to `127.0.0.1` by default
- Encrypts database passwords, SSH keys, API headers, and environment variables with Argon2id + AES-256-GCM
- Grants agents only the tools and resource scopes they have been given
- Keeps databases read-only by default and enables writes explicitly
- Applies SQL timeouts, automatic `LIMIT`, sensitive-column masking, and destructive-statement guards
- Applies SSH / SFTP command allowlists, path sandboxes, and symlink escape checks
- Freezes writes across a resource group with environment read-only locks
- Stores redacted request summaries and response previews for audit
- Requires no cloud relay, system root certificate, or copied secret in an agent configuration by default

## Performance design

Devgent Box prioritizes fewer repeated tokens and less irrelevant output. The repository currently records the following local measurements. Results vary with hardware, repository size, and data distribution.

| Scenario | Current implementation | Local reference |
| :--- | :--- | :---: |
| Always-on tool schema | Domain aggregation and on-demand exposure | About 85%–89% fewer schema tokens |
| Repeated state reads | `304` fingerprint short-circuit | Near-zero payload for unchanged state |
| Large structured results | TOON v4 plus precise slicing | About 60%–99% smaller query payloads |
| Symbol search across 5,000 files | Tree-sitter plus incremental index | About 7 ms P95 |

## Interface preview

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>Agent access and exposure</strong><br/>
      <sub>Manage clients, MCP servers, Skills, and exposure modes from one console.</sub><br/><br/>
      <img src="./docs/assets/agent-access.webp" alt="Agent access and exposure" width="100%" />
    </td>
    <td width="50%" valign="top">
      <strong>Databases and data assets</strong><br/>
      <sub>Connection settings, schemas, queries, masking, and guarded writes.</sub><br/><br/>
      <img src="./docs/assets/databases.webp" alt="Databases and data assets" width="100%" />
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <strong>CodeGraph workspace</strong><br/>
      <sub>Code indexing, symbol navigation, impact analysis, and context packs.</sub><br/><br/>
      <img src="./docs/assets/codegraph.webp" alt="CodeGraph workspace" width="100%" />
    </td>
    <td width="50%" valign="top">
      <strong>Environments and services</strong><br/>
      <sub>Compose assets and workspaces, manage service lifecycles, and verify behavior.</sub><br/><br/>
      <img src="./docs/assets/environments.webp" alt="Environments and services" width="100%" />
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <strong>Tasks and handoffs</strong><br/>
      <sub>Preserve engineering facts, verification evidence, and cross-agent handoffs.</sub><br/><br/>
      <img src="./docs/assets/tasks.webp" alt="Tasks and handoffs" width="100%" />
    </td>
    <td width="50%" valign="top">
      <strong>Client inventory and tool pool</strong><br/>
      <sub>Adopt existing MCP servers and Skills, then inspect usage from one place.</sub><br/><br/>
      <img src="./docs/assets/client-inventory.webp" alt="Client inventory and tool pool" width="100%" />
    </td>
  </tr>
</table>

## Architecture

```text
cmd/devgent-box/           CLI entry point for serve / run / link / doctor / status
internal/api/              REST API, SSE, WebSocket PTY, and console serving
internal/mcp/              Streamable HTTP MCP, routing, result pipeline, and sessions
internal/kernel/           Capability registration, exposure control, and lifecycle management
internal/policy/           Scopes, read-only locks, SQL / SSH / path policies
internal/vault/            Argon2id + AES-256-GCM local vault
internal/store/            SQLite WAL, workspaces, environments, tasks, memory, audit
internal/engine/codegraph/ CodeGraph, incremental index, FTS5, and impact analysis
internal/engine/runner/    Local service processes, logs, ports, and verification
internal/connectors/       Database, search, SSH, Docker, and extension connectors
web/                       React + TypeScript console embedded in the final binary
```

## Project status

Devgent Box is under active development. Issues and pull requests are welcome in [GitHub Issues](https://github.com/BuggerWang/devgent-box/issues).

## Community

Devgent Box supports the open-source sharing spirit of the [LINUX DO](https://linux.do/) community. Feedback and discussions are welcome.

## License

MIT License. See [LICENSE](./LICENSE).
